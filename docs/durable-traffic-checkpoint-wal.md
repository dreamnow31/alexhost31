# Durable WDTT traffic checkpoint journal

## Status

Design proposal only. The current implementation remains the periodic database checkpoint plus the regional agent's durable outbox. This document does not claim that the current data path is crash-lossless.

## Current durability boundary

The WDTT data path accumulates accepted tunnel datagram bytes in each `accessRuntime.pendingDown` / `pendingUp` atomic counter. `flushAccessTraffic` drains those counters and applies them to the in-memory `Database`. The server statistics loop currently performs this flush and writes the database on its periodic checkpoint. An abrupt process or host failure before the flush/checkpoint can lose traffic that has not reached the persisted database.

The regional agent outbox protects snapshots only after it has read the local counters and durably recorded them. The central receiver cannot recover bytes that never reached the local database.

## Required invariants for a future WAL

1. **Durable-before-visible:** a traffic delta must be durably journaled before it is considered applied to the checkpoint sequence.
2. **Monotonic checkpoint sequence:** the database stores the highest WAL sequence included in its atomic checkpoint.
3. **Replay is idempotent:** on startup, apply only WAL state newer than the database checkpoint sequence. If the database checkpoint succeeded but WAL cleanup did not, replay must not double-count.
4. **Credential lifecycle identity:** every record identifies a stable `traffic_session_id` and counter generation, never a reusable plaintext password.
5. **Direction and units:** preserve raw byte integers; `UpBytes` is client-to-VPN upload and `DownBytes` is VPN-to-client download. Do not convert to decimal GB until billing/settlement.
6. **Reset and deletion safety:** reset/deletion must first account for accepted-but-not-yet-flushed runtime deltas, or the runtime must retain the generation identity from the moment those bytes were accepted. Finalized generations and deleted-credential tombstones must remain replay targets until acknowledged.
7. **Bounded failure behavior:** if the journal cannot be written, do not silently discard the pending delta. Retain/back-pressure it and expose a clear operational error. If replay finds an unknown session/generation, fail closed rather than attributing bytes to another credential.
8. **Private storage:** WAL files live in the private WDTT config directory, are regular files with mode `0600`, use atomic replacement/append semantics, and are fsynced together with the containing directory where required.

## Candidate checkpoint protocol

A batched snapshot WAL is preferable to fsync-per-packet:

- Collect pending per-runtime byte deltas on a short bounded interval (initial target: one second).
- Resolve each delta to `traffic_session_id`, generation, direction and observation day while holding the database synchronization boundary.
- Atomically write and fsync a single pending WAL snapshot containing all deltas accumulated since the last durable database checkpoint. Rewrites of an uncheckpointed snapshot retain the same WAL sequence and merge only newly collected deltas.
- Only after the WAL snapshot is durable, apply the newly collected deltas to in-memory counters and advance the in-memory WAL sequence.
- At the normal database checkpoint, atomically persist counters and the WAL sequence together. Only after that succeeds, remove/truncate the WAL and fsync its directory.
- On startup, validate the WAL, compare its sequence with the database sequence, replay only a newer snapshot, save the recovered database checkpoint, then clean up the WAL.
- If the WAL sequence equals the database sequence, the database checkpoint already contains it; cleanup is safe without replay.

This protocol still needs an explicit policy for a failed or partially durable WAL replacement. A single atomic snapshot file plus a deterministic checksum is easier to recover than appending ambiguous partial JSON lines.

## Reset/deletion ordering requirement

A reset can occur while bytes are still in `accessRuntime.pendingDown` / `pendingUp`. Merely journaling the already-flushed database counters is insufficient: a later flush could otherwise attribute pre-reset bytes to the new generation or fail to find the old generation after deletion.

Before implementing the WAL, choose and test one synchronization strategy:

- drain and durably journal all runtime deltas for the affected credential before reset/deletion mutates the database; or
- attach session/generation identity to the runtime accumulator and atomically rotate its accumulator at reset, leaving the old accumulator addressable until journaled.

Credential deletion must similarly keep the final runtime accumulator addressable until all accepted bytes have been journaled. Do not delete the last identity mapping merely because the active password entry was removed.

## Required fault-injection tests

- crash before WAL replacement;
- crash after WAL fsync but before in-memory apply;
- crash after in-memory apply but before database checkpoint;
- crash after database checkpoint but before WAL cleanup;
- WAL cleanup failure followed by restart;
- partial/corrupt WAL and symlink/non-regular file rejection;
- database checkpoint failure with continued traffic;
- reset while runtime deltas are pending;
- credential deletion/automatic purge while runtime deltas are pending;
- credential recreation with a different session ID;
- multiple regions and delayed older generations;
- verify exact byte conservation across restart and replay, with no duplicate application.

## Scope boundary

The WAL is a local durability layer only. It must not enable pay-as-you-go, change `past_due` access gates, write `traffic_usage`, debit balances, settle subscriptions or infer per-device attribution from the shared legacy account credential. Those require a separate central aggregation and billing design after the local source is proven durable.
