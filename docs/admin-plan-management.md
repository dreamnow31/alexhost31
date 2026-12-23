# Administrator plan management

This stage adds protected, versioned management of the server-side plan catalog and trial policy. It does not create invoices, grant trials to accounts, alter existing subscriptions, or deploy database migrations.

## Endpoints

All routes require an administrator bearer session. Permissions are checked server-side on every request.

| Method | Route | Permission | Purpose |
| --- | --- | --- | --- |
| GET | /api/v1/admin/plans | plans.read | List published, unpublished, inactive and archived plans |
| POST | /api/v1/admin/plans | plans.write | Create a plan; new plans are always unpublished |
| PUT | /api/v1/admin/plans/{planID} | plans.write | Replace editable plan fields using expected_version |
| POST | /api/v1/admin/plans/{planID}/publish | plans.publish | Publish a plan using expected_version |
| POST | /api/v1/admin/plans/{planID}/unpublish | plans.publish | Remove a plan from public catalog |
| POST | /api/v1/admin/plans/{planID}/archive | plans.publish | Archive without deleting historical references |
| GET | /api/v1/admin/billing/trial-policy | billing.read | Read policy and version |
| PUT | /api/v1/admin/billing/trial-policy | billing.write | Update policy using expected_version |

## Rules

- All prices are integer RUB kopecks; no floating-point money.
- The five included devices are fixed. Plan maximum is 5-100; global account ceiling remains 100.
- Monthly billing only. Categories are personal, family, team and business.
- New plans are active but unpublished. Publishing is an explicit action.
- Plan updates, publication changes, archival and trial-policy updates increment a version. A stale expected_version returns HTTP 409.
- Every successful mutation and its audit event commit in one PostgreSQL transaction. Audit details contain only identifiers, versions and non-secret policy fields.
- Trial duration is 1-90 days and device limit is 1-100. Default policy remains 7 days, one device, no auto-renew.
- Archiving disables public visibility and marks the plan inactive; rows are retained for existing subscription references.

## Migration

Migration 008 adds a monotonically increasing version to billing_settings. Migration 004 also receives a syntax-only correction: last_heartbeat_at is now part of the same ALTER TABLE statement. No migration is run by this PR.
