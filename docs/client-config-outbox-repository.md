# Client configuration outbox repository primitives

This change adds the first PostgreSQL repository operations for the durable queue introduced in migration 011. It does not dispatch network requests or provision credentials.

## Operations

- `EnqueueClientConfigOperation` inserts into a caller-owned SQL transaction so a future request handler can atomically commit the configuration row, event and outbox item.
- `ClaimClientConfigOperation` claims one due item with `FOR UPDATE SKIP LOCKED`, increments attempts and assigns a bounded lease. Expired leases are reclaimable with the same operation ID.
- `CompleteClientConfigOperation` acknowledges only an unexpired lease owned by the caller.
- `RetryClientConfigOperation` stores a lowercase machine-readable error code (letters, digits and underscores only), releases the lease and either schedules retry or marks the exhausted operation dead.
- A crashed worker's expired final attempt is marked dead when the next claim runs.

## Safety constraints

- Only the six allowlisted operation types are accepted.
- The payload must be a JSON object no larger than 16 KiB and is restricted to the string fields `requested_by`, `reason` and `correlation_id` (each at most 128 bytes). Unknown fields, nested values, non-string values and secret-like fields are rejected. Never put credentials, private keys, PSKs, tokens, import URIs or encrypted client payloads in it.
- Worker identifiers, lease duration, retry delay and error-code length are bounded.
- Stale workers cannot complete or retry an operation after lease loss.
- The stable operation UUID is retained across retries; remote workers must use it for idempotent reconciliation.

## Not included yet

No HTTP endpoint enqueues operations, no background worker calls the regional agent, no protocol adapter is enabled, and no migration is executed. Those require the central account/device/subscription authorization path and a verified region client. Production remains untouched.
