# Local VPN-daemon provisioning interface

Status: restricted local Unix socket transport, durable pending reservation, safe abort and read-only startup journal integrity validation are implemented in Draft branches. Commit, automatic recovery/compensation, profile grants and active WireGuard provisioning remain disabled.

This document defines the boundary required before the account API can provision a
client on a region. It deliberately does not introduce a second writer for

## Implementation progress

The repository now contains a strict, bounded JSON envelope parser in
`server_local_provisioning_protocol.go`. It accepts protocol version 1 and
only the `prepare`, `commit`, `abort`, and `status` action names; rejects
unknown fields, trailing JSON values, unsupported versions/actions, invalid
identifiers, and oversized bodies; and derives the request digest locally.
Unit tests cover these validation boundaries.

A dedicated Unix socket now listens at `/run/wdtt/provisioning.sock` for the
canonical `/etc/wdtt` installation (or `provisioning.sock` inside a custom
config directory). The socket is mode 0600; its parent directory is checked
and restricted by the existing safe socket-path helper; Linux peer credentials
must match the daemon effective UID. Requests have a five-second deadline and
the listener caps concurrent connections.

The daemon now performs a read-only provisioning journal integrity check immediately
after loading the protected database and before starting WireGuard. Every
prepared reservation must match exactly one device record, contain valid
32-byte keys and a managed-pool address, and remain unbound to active access
or owner-device records. Duplicate pending addresses/devices, invalid journal
metadata, unknown in-progress states and mismatched records fail startup closed.
This check never deletes reservations or changes WireGuard state. It is an
integrity gate, not yet an automatic resume/compensation worker.

The socket supports:
- `status`: read the durable operation and verify its account/device binding.
- `prepare`: reserve one free address from the daemon-owned pool, generate a
  device keypair, and atomically persist the pending device record plus the
  operation journal. The private key remains only in the protected
  `passwords.json` database; the response contains the reserved IP and public
  key, never the private key. No password/access record or WireGuard peer is
  activated at this stage.
- `abort`: release only a matching prepared reservation that is not referenced
  by any password or owner-device record. The device removal and journal
  transition are persisted together; retries are idempotent.
- `commit`: still returns `provisioning_action_not_enabled`. Profile-grant
  delivery, active access creation and checked peer verification are not ready.

A prepared reservation is durable but is not usable VPN access. This boundary
prevents an address/key reservation from being misrepresented as a committed
peer. The central locations API remains discovery-only.

The WireGuard backend now has a fail-closed read-back helper for peer
verification. The kernel backend reads `wg show <iface> allowed-ips` and converts
only public peer keys and allowed IPs into the non-secret subset of WireGuard
IPC. It deliberately avoids `wg show dump`, which also returns the interface
private key. Verification requires one exact
public-key match and exactly the expected single `/32` allowed IP. A backend
that does not implement read-back inspection returns an explicit unsupported
error. This helper is covered by Go unit tests but is not yet wired into
`commit`; commit and automatic recovery remain disabled until the full
persist/apply/verify/compensate sequence is implemented and tested.

`passwords.json`, a public listener on the VPN node, or a remote shell command
that edits WireGuard state.

## Repository constraints discovered

The current daemon owns the runtime client state:

- `Database.Passwords` maps client credentials to `PasswordEntry`.
- `Database.Devices` maps device IDs to `ClientDevice`, including the
  WireGuard private/public keys and assigned address.
- `dbMutex` serializes access to the in-memory database.
- `saveDB()` persists the live database through the existing protected
  persistence path.
- `getNextIP()` allocates from the daemon's current device map.
- `upsertPeerInWG()` and `removePeerFromWG()` are the daemon's existing
  WireGuard IPC operations.

The admin command path also holds `dbMutex` while it validates and mutates
client state. `adminCreatePassword` persists a credential record; it does not
by itself provision a device peer. `adminImportClientState` is an idempotent
transfer of quota and traffic history keyed by operation ID, not a peer
provisioning API. These are useful internal primitives and existing semantics,
not a reason to expose the admin command protocol to a region agent.

The installer protects its configuration directory and database with strict
ownership and mode checks, and uses flock for installer/update transactions.
The installed systemd unit and runtime identity still need to be verified
against every supported deployment mode before choosing the socket owner/group
or adding a socket activation unit.

## Trust boundary

Preferred transport: a Unix domain socket on the local region host. Do not bind
a provisioning listener to a public or VPN-facing interface.

Before enabling it, implementation must establish all of the following:

1. The socket parent directory is created with restrictive permissions and is
   not symlinked; the socket itself is recreated safely at daemon startup.
2. The daemon checks peer credentials (for Linux, SO_PEERCRED) and accepts only
   the explicitly configured local service identity. Root-only access is an
   acceptable initial deployment policy if the service model requires it.
3. Requests are bounded in size and time, decoded strictly, reject unknown
   fields where practical, and never invoke a shell.
4. The interface exposes no generic admin command, arbitrary file path,
   shell, restart, backup, database export, or main-password operation.
5. The central backend authenticates the region agent over a private,
   authenticated service channel. The mobile app never receives the socket
   path, agent URL, node credentials, private node addresses, or agent secret.
6. No credential, WireGuard private key, or full client profile is written to
   routine logs or operation status responses.

A Unix socket protects the local hop only. It does not authenticate the central
backend to a remote region by itself.

## Narrow operation contract

Use a versioned JSON request/response envelope. Each mutating request contains:

- `version`: protocol version (initially 1);
- `operation_id`: caller-generated opaque ID, 1..160 characters;
- `account_id`: stable central-account identifier, not a password;
- `device_id`: stable registered-device identifier;
- `action`: one of the explicitly supported actions;
- action-specific bounded data.

The daemon must derive all region-local state itself. A caller must not choose a
WireGuard interface, arbitrary IP address, filesystem path, peer IPC string,
daemon command, or client password.

Initial actions:

| Action | Purpose | Mutates state |
| --- | --- | --- |
| `prepare` | Validate eligibility and create a durable pending operation; reserve a device/IP without enabling a peer | Yes, pending state only |
| `commit` | Activate the already-prepared operation after the caller confirms that the grant is ready | Yes |
| `abort` | Cancel a pending operation and release only resources owned by that operation | Yes |
| `status` | Return the durable state for an operation ID | No |

The response contains only `operation_id`, protocol version, state, safe error
code, and non-secret result metadata required by the central API. Profile/key
material must be delivered through a separately designed, short-lived,
device-bound grant; it must not be included in generic status.

## Durable state machine and idempotency

Persist an operation journal using the daemon's protected persistence layer.
The operation ID is unique within the region. Repeating an identical request
returns the existing operation/result. Reusing an ID with different
account/device/action data is a conflict and must not mutate state.

Allowed states:

`prepared -> committing -> committed`
`prepared -> aborted`
`committing -> compensation_required -> aborted`

Terminal states are immutable. A committed operation cannot be aborted by a
retry; reversing a committed operation requires a separate explicit
revocation operation with its own ID and authorization.

The journal records the account/device binding, allocated resources, phase,
timestamps, and a request digest. It must not store bearer tokens or reusable
central service secrets.

## Commit and recovery rules

The JSON database and WireGuard kernel state cannot be updated in one atomic
transaction. Implement a recoverable sequence under the daemon's serialization
boundary:

1. Validate account/device eligibility and ensure the device is not already
   bound to a conflicting active operation.
2. Persist the prepared operation and reserved resources.
3. Build the device record using existing daemon-owned key, address, and
   profile-generation logic. Do not duplicate or reimplement that logic in an
   agent.
4. Persist the intended device/database change and operation phase before
   applying the WireGuard peer.
5. Apply the peer using the existing daemon WireGuard backend.
6. Verify the resulting peer state using the existing backend's supported
   inspection mechanism.
7. Persist the committed state and make the profile grant available only after
   all required checks succeed.

If any step fails, keep the old active access intact, remove only a peer created
by this operation, restore the previous database snapshot, and persist a
recoverable compensation state. Startup reconciliation must resume or safely
compensate incomplete operations before accepting new mutations.

Do not assume `upsertPeerInWG` reports success: its current helper has no
returned error and ignores the IPC result. The implementation must introduce
an error-returning path or a verified backend operation before relying on it
for provisioning success.

## Concurrency

All changes touching `db`, `PasswordEntry`, `ClientDevice`, address
allocation, and peer lifecycle must be serialized with the same daemon-owned
lock boundary as existing client binding. Do not hold `dbMutex` while waiting
on remote central API calls. Do not rely on installer flock as a substitute
for runtime database synchronization.

## Required tests before enabling the interface

- Socket permissions, symlink rejection, unauthorized peer credentials.
- Oversized, malformed, unknown-version, and unknown-action requests.
- Same operation ID + same request is idempotent.
- Same operation ID + different request is rejected.
- Concurrent prepare requests cannot allocate the same address or bind the
  same device twice.
- Prepare/commit/abort/status transitions and immutable terminal states.
- Persistence failure before and after peer application triggers compensation.
- Daemon restart at every journal phase reconciles without orphan peers or
  leaked reservations.
- WireGuard backend failure is surfaced; a nil/no-op backend cannot be
  reported as successful provisioning.
- Existing admin create/delete, normal client handshake, quota accounting, and
  device binding regression tests remain green.

## Integration order

1. Confirm service unit, daemon UID/GID, config directory, and socket lifecycle
   for all installer/deployment modes.
2. Extract testable daemon-owned provisioning operations and durable journal.
3. [x] Add the local socket server, restrictive path handling and peer-credential checks; implement durable pending prepare/reserve, safe abort and status.
4. [in progress] Daemon-owned prepare/reserve and abort are implemented; startup journal integrity validation fails closed. Commit, automatic resume/compensation, checked WireGuard activation and rollback remain disabled.
5. Add the central region-agent client and authenticated private channel.
6. Add short-lived, audience/device-bound profile grants and replay protection.
7. Connect the central account API and Android controlled-switch flow.
8. Test a real two-region migration in a non-production environment, including interrupted transfer and rollback.

Until these steps are implemented and exercised, the account locations API is
discovery-only. A visible location must not be represented as provisionable
or switchable merely because it appears in the list.
