# Local VPN-daemon provisioning interface

Status: opt-in local speed-policy socket is implemented; remote region-agent authentication and VPN peer provisioning remain blocked.

This document defines the boundary required before the account API can provision a
client on a region. It deliberately does not introduce a second writer for

## Implementation progress

The daemon now has a narrow local Unix-domain socket for **account speed-policy
updates only**:

- `server_local_provisioning_protocol.go` strictly parses a bounded JSON-line
  envelope (version 1, account ID, device ID, operation ID, action and
  `speed_mbps`). The request digest excludes the action so prepare/commit/
  abort retries share one idempotency key, but it includes the exact speed.
- `server_local_provisioning_socket.go` serves the socket only when started
  with `--enable-local-provisioning`. For `/etc/wdtt`, the path is
  `/run/wdtt/provisioning.sock`; for another config directory it is
  `<config-dir>/provisioning.sock`. The socket is mode 0600 in a private
  parent directory and accepts only a Linux Unix-socket peer whose UID matches
  the daemon's effective UID. It never listens on TCP.
- The durable journal stores the account/device binding, request digest and
  requested Mbps. `prepare`, `commit`, `abort` and `status` are idempotent.
  A commit applies the speed policy to every VPN access entry bound to that
  central account, using the existing per-client token buckets; active
  sessions update without a daemon restart. A crash during `committing` is
  replayed at daemon startup.
- New VPN access entries can be associated with an account by the privileged
  admin create command using `--account-id` and optional `--device-id`.

This is **not** a peer-creation or account-migration socket. It does not create
WireGuard keys, allocate addresses, add/remove peers, issue profile grants or
return credentials. A matching account/device binding must already exist in
the daemon database. The central Account API still does not call this socket:
there is no authenticated region-agent service/channel yet. Keep the flag off
in production until the agent identity, service UID and authenticated central
channel are configured and tested.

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

Initial actions currently implemented for speed policy:

| Action | Purpose | Mutates state |
| --- | --- | --- |
| `prepare` | Validate and durably record a pending account speed policy | Yes, journal only |
| `commit` | Apply the prepared Mbps limit to all VPN access entries bound to the account | Yes |
| `abort` | Cancel a prepared operation before commit begins | Yes |
| `status` | Return the durable state for an operation ID | No |

The request contains `version`, `operation_id`, `account_id`, `device_id`,
`action` and `speed_mbps`. The speed is required for prepare/commit/abort.
The digest covers version, operation ID, account ID, device ID and exact
`speed_mbps`, but deliberately excludes the action so prepare/commit/abort
retries refer to the same operation. The response contains only the operation
ID, protocol version, state, safe error code/message, configured speed and
number of VPN access entries updated. It never contains passwords, private
keys, profile grants or reusable central service secrets.

## Durable state machine and idempotency

Persist an operation journal using the daemon's protected persistence layer.
The operation ID is unique within the region. Repeating an identical request
returns the existing operation/result. Reusing an ID with different
account/device/speed data is a conflict and must not mutate state.

For a speed-policy operation, the allowed states are:

`prepared -> committing -> committed`
`prepared -> aborted`

A commit that encounters a transient persistence or device-mapping error stays
in `committing` and may be retried. Startup recovery replays the idempotent
policy update and finishes the journal transition. A committed operation
cannot be aborted by a retry; reversing a committed policy requires a new
operation ID with the desired replacement speed (zero means no per-account
limit).

The journal records the account/device binding, speed value, phase, timestamps
and request digest. It must not store bearer tokens or reusable central
service secrets. The state `compensation_required` remains reserved for the
future peer-provisioning lifecycle; speed-policy updates do not alter peers.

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
3. Add the local socket server and credential checks.
4. Add the central region-agent client and authenticated private channel.
5. Add short-lived, audience/device-bound profile grants and replay protection.
6. Connect the central account API and Android controlled-switch flow.
7. Test a real two-region migration in a non-production environment, including
   interrupted transfer and rollback.

Until these steps are implemented and exercised, the account locations API is
discovery-only. A visible location must not be represented as provisionable
or switchable merely because it appears in the list.
