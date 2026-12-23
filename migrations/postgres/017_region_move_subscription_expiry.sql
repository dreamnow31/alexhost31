-- Snapshot the subscription expiry at move-request time. NULL is a valid
-- perpetual expiry only when subscription_is_perpetual is true.
ALTER TABLE account_region_moves
    ADD COLUMN IF NOT EXISTS subscription_expires_at TIMESTAMPTZ;
ALTER TABLE account_region_moves
    ADD COLUMN IF NOT EXISTS subscription_is_perpetual BOOLEAN NOT NULL DEFAULT FALSE;

-- Backfill the subscription that was valid when the operation was created.
-- If no matching subscription can be found, leave the explicit flag false so
-- recovery fails closed rather than treating missing data as perpetual access.
UPDATE account_region_moves AS move
SET subscription_expires_at = (
        SELECT subscription.ends_at
        FROM subscriptions AS subscription
        WHERE subscription.account_id = move.account_id
          AND subscription.starts_at <= move.created_at
          AND (subscription.ends_at IS NULL OR subscription.ends_at >= move.created_at)
        ORDER BY subscription.starts_at DESC
        LIMIT 1
    ),
    subscription_is_perpetual = COALESCE((
        SELECT subscription.ends_at IS NULL
        FROM subscriptions AS subscription
        WHERE subscription.account_id = move.account_id
          AND subscription.starts_at <= move.created_at
          AND (subscription.ends_at IS NULL OR subscription.ends_at >= move.created_at)
        ORDER BY subscription.starts_at DESC
        LIMIT 1
    ), FALSE)
WHERE move.subscription_is_perpetual = FALSE
  AND move.subscription_expires_at IS NULL;
