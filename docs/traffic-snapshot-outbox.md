# Durable traffic snapshot outbox

The server keeps pending traffic snapshots beside its protected database at
`passwords.json.traffic-outbox.json`. The outbox is a local write-ahead queue,
not a replacement for the database or the central account API.

## Persistence and recovery

- The outbox directory is private and the file must be a regular, non-symlink file.
- Every mutation is written to a temporary file, fsynced, atomically renamed,
  and followed by a directory fsync.
- Each snapshot has a random idempotency ID, credential `traffic_session_id`,
  traffic generation, per-session sequence, directional byte deltas, and a
  SHA-256 checksum over its immutable fields.
- The snapshot is appended durably before local counters are changed.
- The database stores the highest locally applied sequence for each credential
  (and for the admin counter). That watermark is committed in the same atomic
  database write as the traffic counters.
- Startup replays queued snapshots whose sequence is newer than the database
  watermark. Replaying a snapshot after a crash between database commit and
  queue acknowledgement therefore cannot double-apply local usage.
- A snapshot from an older traffic generation is retained for later central
  delivery but is not allowed to resurrect counters after a user reset.
- Snapshots for credentials that no longer exist are retained and are never
  rebound to another credential.

## Retry and acknowledgement contract

The outbox exposes ordered pending snapshots, persistent attempt metadata, and
bounded exponential backoff (1 second to 30 minutes). A successful network write
is not an acknowledgement. The caller may remove a snapshot only after the
central endpoint confirms that its idempotency ID has been accepted.

This change establishes durable local capture and the retry/acknowledgement
primitives. It does not enable a central uploader or claim that a remote server
has accepted snapshots; that requires the authenticated ingestion endpoint and
its server-side idempotency transaction.
