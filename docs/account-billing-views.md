# Account billing views

## Balance and current subscription

`GET /api/v1/account/billing` requires an account Bearer session and returns:

- internal balance as integer `balance_kopecks` (RUB);
- active device count;
- latest subscription status, plan and immutable plan version;
- billing mode, period, auto-renew setting and saved plan/device prices.

The response uses integer kopecks; it does not convert monetary values to floating-point rubles.

## Invoice history

`GET /api/v1/account/invoices?limit=20&offset=0`

- `limit` defaults to 20 and is capped at 50;
- `offset` defaults to 0 and is capped at 10,000;
- each invoice includes status, amount, period, paid timestamp and line items;
- `has_more` indicates that another page may be available.

The list contains invoice-managed subscription and add-on invoices. Legacy per-ledger charges are not retroactively converted into invoices.

## Privacy and safety

Both endpoints require a valid account session and scope every query to that session's account. They expose no payment notification secrets, bearer tokens, password hashes or full payment payloads. These endpoints are read-only.
