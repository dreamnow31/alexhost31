# Trial lifecycle

## Configuration

Trial policy is stored in `billing_settings.trial_policy` and is editable through the admin billing policy endpoint. It includes:

- `enabled`;
- `plan_id` — an active, non-archived plan used as the feature/region template;
- `duration_days` (1-90);
- `device_limit` (1-100, cannot exceed the selected plan maximum);
- `auto_renew` (false by default).

An enabled trial must have a configured plan ID. If auto-renew is enabled, the selected plan must have a fixed price.

## Grant

`POST /api/v1/account/trial` requires an account Bearer session.

- Only one trial grant is allowed per account; `trial_grants.account_id` is the primary key.
- Repeating the request returns the existing grant instead of creating another subscription.
- Accounts with an active, trial or past-due subscription cannot receive a new trial.
- Trial subscription price is zero during the trial period.
- Device count and maximum are set to the configured trial device limit; extra-device fee is zero during trial.
- Auto-renew is disabled by default. If explicitly enabled, the billing worker charges the selected plan price at trial end; no silent free renewal is created.
- Grant and account audit event are written in one PostgreSQL transaction.

## Expiry worker

`cmd/trial-expiry` is a one-shot command. Schedule it with an external timer/cron to expire non-renewing trials whose end time has passed. Trials configured for auto-renew remain for the billing worker to convert through a successful balance charge. No daemon or production schedule is installed by this PR.

## Scope

Migration 010 creates the unique trial registry. No trial is granted by migration. The PR does not provision VPN access or modify production systems.
