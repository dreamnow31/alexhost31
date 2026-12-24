# Client configuration outbox worker runtime

The worker runtime consumes the durable outbox using a lease-based store and a
separately supplied executor. It processes at most one operation per
`RunOne` call, so a process can control polling, shutdown and concurrency.

## Central lifecycle transitions

- The first claimed `prepare` operation atomically moves a `pending`
  configuration to `provisioning` and writes the `provisioning_started`
  audit event in the same PostgreSQL statement as the lease claim.
- Retries retain the same configuration state and operation UUID.
- When a provisioning operation (`prepare`, `validate`, or `activate`) exhausts
  its attempts, the outbox row becomes `dead`, the configuration becomes
  `failed`, and a metadata-only `failed` event is written atomically. This also
  applies when the final worker lease expires before the next claim. Cleanup
  and status operations remain separate so uncertain remote state can still be
  reconciled.
- A successful `prepare` acknowledgement deliberately does **not** mark a
  configuration active. Payload validation, envelope encryption, and the
  explicit activation operation are still required; no credentials are
  delivered by this worker.

## Execution contract

- Claims one due operation with a bounded lease (default 45 seconds).
- Passes the stable operation UUID and config version to the executor; the
  executor must use the operation UUID as its remote idempotency key.
- Completes only through the current lease owner.
- On remote failure, stores only a lowercase machine error code and schedules
  exponential retry (5 seconds to a 5-minute ceiling).
- Does not persist or return remote error text, response bodies or credentials.

## Deliberate safety boundary

No concrete regional HTTP client is wired yet. The capability handshake still
advertises no verified protocol adapters, so this runtime cannot provision a
real client configuration by itself. A future executor must use authenticated
TLS/mTLS or the rotated region token, validate the exact regional capability,
and implement prepare/validate/activate/revoke semantics before it is connected.
No migration is run and no live region is contacted by this change.
