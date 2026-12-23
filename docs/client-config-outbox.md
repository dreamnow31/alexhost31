# Client configuration outbox and reconciliation

## Purpose

Migration `011_client_configuration_outbox.sql` adds a durable queue for dispatching regional client-configuration operations created by the central API. It closes the crash window between committing a pending configuration and sending the corresponding request to a region.

This is a persistence/contract slice only. It does not add a worker, call regional agents, enable protocol modes, or deploy a migration.

## Transaction boundary

The central API must insert the `client_configurations` row, its metadata-only `client_configuration_events` row, and the matching `client_configuration_outbox` operation in one PostgreSQL transaction. The transaction commits before any network call. If the process crashes after commit, a worker can resume from the durable outbox.

## Queue contract

- `operation_id` is a stable UUID and unique across retries.
- The composite foreign key ensures the queued operation belongs to the exact configuration/account/device tuple.
- `operation_type` is allowlisted: prepare, validate, activate, deactivate, revoke, status.
- `config_version` carries the monotonic configuration version; workers and agents must reject stale commands.
- `payload` is a small JSON object containing metadata only. It must never contain passwords, private keys, PSKs, import URIs, access tokens or encrypted client payloads. Secret-bearing material travels only through the authenticated agent response channel and is encrypted before persistence in the configuration record.
- A worker claims rows in a short transaction using `FOR UPDATE SKIP LOCKED`, sets status to processing and assigns a bounded lease. It commits the lease before calling the region.
- On confirmed success, the worker marks the operation completed and clears the lease. On retryable failure it increments the attempt count, clears the lease and schedules exponential backoff with jitter. On permanent failure or exhausted attempts it marks the row dead and records a bounded machine-readable error code.
- A worker may reclaim processing rows whose lease expired. It must reconcile by the same operation ID before repeating a remote mutation; never mint a second device identity because a response was lost.
- Revocation is monotonic. A stale prepare/activate operation must not reactivate a revoked configuration. The worker must compare current configuration status/version immediately before dispatch and the agent must enforce the same ordering.

## Operational requirements

- Bound worker concurrency, request timeouts, retry rates and per-region queues.
- Do not hold database locks while making network calls.
- Use an authenticated region client with TLS and rotated credentials.
- Logs and metrics may include operation/configuration IDs, region, operation type, attempt count, duration and outcome code only.
- Alert on old pending rows, expired leases, dead rows and region capability/health mismatches.
- Keep the previous active configuration until the replacement has been provisioned, validated and confirmed active.
- A dead operation is not equivalent to a failed remote operation: reconcile the region before cleanup or a user-visible terminal failure.

## Deployment

The migration is additive and is not run by this PR. No production database, region server, DNS or deployed client is modified.
