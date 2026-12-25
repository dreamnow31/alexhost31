# Traffic metering and billing rollout

## Collection

The central Account API can collect reset-proof regional traffic counters when
`ALEXHOST31_TRAFFIC_COLLECTION_ENABLED=true` is set. The default interval is
30 seconds; `ALEXHOST31_TRAFFIC_COLLECTION_INTERVAL` can override it with a
duration of at least 15 seconds. The collector uses the same per-region agent
credentials as regional account migration and queries active VPN account
bindings only.

Each sample is checkpointed by binding ID. The checkpoint update and monthly
`traffic_usage` delta are committed in one PostgreSQL transaction. Repeated
samples are idempotent, and counter regressions are rejected rather than
interpreted as negative traffic.

## Billable usage

One GB is exactly 1,000,000,000 bytes. When the global traffic billing policy is
enabled, the collector records a separate billable-usage row only when the
account has no unexpired `trial` or `active` subscription. Each row snapshots
the policy version and price that applied when the bytes were observed. A
subscription that is active at collection time is not charged for those bytes.

## Current safety boundary

Collection and billable-usage accrual are separate from charging. The collector
does not debit balances, change subscription states, or deactivate VPN access.
The admin policy defaults to disabled. The billing processor must be extended
and tested against the accrued rows before any automatic traffic charge can be
performed. Production collection remains opt-in and is not enabled by this
change.
