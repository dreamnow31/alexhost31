-- Administrator-controlled pay-as-you-go traffic policy.
-- Disabled by default; this migration does not charge existing accounts.
INSERT INTO billing_settings(key, value)
VALUES (
    'traffic_payg_policy',
    '{"enabled":false,"price_kopecks_per_gb":0}'::jsonb
)
ON CONFLICT (key) DO NOTHING;
