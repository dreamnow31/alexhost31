# Trial grants and subscription device limits

## Account endpoint

`POST /api/v1/account/trial`

Requires an account bearer session and JSON body:

```json
{"plan_id":"personal"}
```

The plan must be active, published and not archived. The server reads the current trial policy and its version; clients cannot choose duration, device limit, price, or end date.

Successful response is HTTP 201 and includes the created subscription, exact start/end timestamps and effective device limit. The trial is free, does not create a payment or ledger charge, and does not auto-convert to a paid subscription.

## One-time grant rules

- A unique constraint on `trial_grants.account_id` enforces one trial per account for its lifetime.
- The account row is locked while checking and creating the grant, so concurrent requests serialize.
- Accounts with an existing active, trial or past-due subscription cannot start a trial.
- Trial duration is copied from the versioned admin policy; the policy version and device limit are recorded with the grant.
- A transaction creates the subscription, the trial grant and an account audit event together. Any failure rolls all three back.
- No payment details or balance are required.

## Device limits

The subscription stores a `device_limit_snapshot`. Device registration checks this snapshot first and falls back to the plan's configured maximum. Accounts without a subscription retain the global ceiling of 100. The account device-list API returns the effective maximum. The global hard ceiling remains 100.

For a trial, the effective limit is the lower of the admin trial policy limit and the selected plan maximum. The five-device included allowance is capped at the trial maximum in the device-list response.

## Migration and remaining work

Migration `009_trial_grants_device_policy.sql` creates the one-time grant table and adds the subscription snapshot column. It is included in the repository only; it has not been run against any database.

This stage does not yet include the scheduled expiry worker that transitions elapsed trials to `expired`, VPN access revocation/provisioning, trial override by an administrator, paid invoice billing, or auto-renewal. Those are separate implementation stages.