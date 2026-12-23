# Client configuration outbox worker runtime

The worker runtime consumes the durable outbox using a lease-based store and a
separately supplied executor. It processes at most one operation per
`RunOne` call, so a process can control polling, shutdown and concurrency.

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
