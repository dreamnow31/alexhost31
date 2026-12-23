-- Snapshot the subscription expiry at move-request time. NULL represents
-- an active non-expiring subscription; it is not an absent subscription.
ALTER TABLE account_region_moves
    ADD COLUMN IF NOT EXISTS subscription_expires_at TIMESTAMPTZ;

UPDATE account_region_moves AS move
SET subscription_expires_at = (
    SELECT subscription.ends_at
    FROM subscriptions AS subscription
    WHERE subscription.account_id = move.account_id
      AND subscription.status IN ('trial', 'active')
    ORDER BY subscription.starts_at DESC
    LIMIT 1
)
WHERE move.subscription_expires_at IS NULL;
