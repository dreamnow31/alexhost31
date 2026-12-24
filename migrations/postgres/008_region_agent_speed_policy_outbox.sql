-- Region-agent authentication and durable speed-policy delivery.
-- Tokens are stored only as SHA-256 hashes. Policy events are generated in the
-- same transaction as account/plan/device/region-binding changes.

ALTER TABLE accounts
    ADD COLUMN IF NOT EXISTS speed_policy_revision BIGINT NOT NULL DEFAULT 0
        CHECK (speed_policy_revision >= 0);

CREATE TABLE IF NOT EXISTS region_agent_credentials (
    id UUID PRIMARY KEY,
    region_id TEXT NOT NULL REFERENCES regions(id) ON DELETE CASCADE,
    token_hash BYTEA NOT NULL UNIQUE CHECK (octet_length(token_hash) = 32),
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    last_used_at TIMESTAMPTZ,
    revoked_at TIMESTAMPTZ
);
CREATE UNIQUE INDEX IF NOT EXISTS region_agent_credentials_one_active_idx
    ON region_agent_credentials(region_id)
    WHERE revoked_at IS NULL;

CREATE TABLE IF NOT EXISTS region_speed_policy_outbox (
    id UUID PRIMARY KEY,
    operation_id UUID NOT NULL UNIQUE,
    region_id TEXT NOT NULL REFERENCES regions(id) ON DELETE CASCADE,
    account_id UUID NOT NULL REFERENCES accounts(id) ON DELETE CASCADE,
    revision BIGINT NOT NULL CHECK (revision > 0),
    device_ids JSONB NOT NULL CHECK (jsonb_typeof(device_ids) = 'array'),
    speed_mbps NUMERIC(10,3) NOT NULL CHECK (speed_mbps >= 0 AND speed_mbps <= 10000),
    status TEXT NOT NULL DEFAULT 'pending'
        CHECK (status IN ('pending', 'claimed', 'applied', 'failed')),
    attempts INTEGER NOT NULL DEFAULT 0 CHECK (attempts >= 0),
    next_attempt_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    lease_token UUID,
    lease_expires_at TIMESTAMPTZ,
    last_error_code TEXT,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    applied_at TIMESTAMPTZ,
    UNIQUE (region_id, account_id, revision),
    CHECK (
        (status = 'claimed' AND lease_token IS NOT NULL AND lease_expires_at IS NOT NULL)
        OR (status <> 'claimed' AND lease_token IS NULL AND lease_expires_at IS NULL)
    ),
    CHECK (last_error_code IS NULL OR last_error_code ~ '^[a-z0-9_-]{1,64}$')
);
CREATE INDEX IF NOT EXISTS region_speed_policy_outbox_claim_idx
    ON region_speed_policy_outbox(region_id, next_attempt_at, created_at)
    WHERE status IN ('pending', 'claimed');
CREATE INDEX IF NOT EXISTS region_speed_policy_outbox_account_idx
    ON region_speed_policy_outbox(account_id, region_id, revision DESC);

CREATE OR REPLACE FUNCTION enqueue_region_speed_policy(p_account_id UUID)
RETURNS VOID
LANGUAGE plpgsql
AS $$
DECLARE
    v_speed NUMERIC(10,3);
    v_device_ids JSONB;
    v_revision BIGINT;
BEGIN
    SELECT LEAST(10000::NUMERIC, COALESCE(a.max_client_mbps_override, p.max_client_mbps, 0))::NUMERIC(10,3)
      INTO v_speed
      FROM accounts a
      LEFT JOIN LATERAL (
          SELECT s.plan_id
            FROM subscriptions s
           WHERE s.account_id = a.id
             AND s.status IN ('trial', 'active', 'past_due')
           ORDER BY s.starts_at DESC, s.id DESC
           LIMIT 1
      ) sub ON TRUE
      LEFT JOIN plans p ON p.id = sub.plan_id
     WHERE a.id = p_account_id
       AND a.is_active = TRUE
     FOR UPDATE OF a;

    IF NOT FOUND THEN
        RETURN;
    END IF;

    UPDATE accounts
       SET speed_policy_revision = speed_policy_revision + 1
     WHERE id = p_account_id
     RETURNING speed_policy_revision INTO v_revision;

    SELECT COALESCE(
        jsonb_agg(d.id::TEXT ORDER BY d.created_at, d.id),
        '[]'::JSONB
    )
      INTO v_device_ids
      FROM account_devices d
     WHERE d.account_id = p_account_id
       AND d.revoked_at IS NULL;

    IF jsonb_array_length(v_device_ids) = 0 THEN
        RETURN;
    END IF;

    INSERT INTO region_speed_policy_outbox (
        id, operation_id, region_id, account_id, revision,
        device_ids, speed_mbps
    )
    SELECT
        gen_random_uuid(), gen_random_uuid(), b.region_id, p_account_id,
        v_revision, v_device_ids, v_speed
      FROM vpn_account_bindings b
      JOIN regions r ON r.id = b.region_id AND r.is_enabled = TRUE
     WHERE b.account_id = p_account_id
       AND b.status = 'active'
    ON CONFLICT (region_id, account_id, revision) DO NOTHING;
END;
$$;

CREATE OR REPLACE FUNCTION trigger_account_speed_policy_update()
RETURNS TRIGGER
LANGUAGE plpgsql
AS $$
BEGIN
    IF NEW.max_client_mbps_override IS DISTINCT FROM OLD.max_client_mbps_override
       OR NEW.is_active IS DISTINCT FROM OLD.is_active THEN
        PERFORM enqueue_region_speed_policy(NEW.id);
    END IF;
    RETURN NEW;
END;
$$;
CREATE TRIGGER accounts_speed_policy_update
AFTER UPDATE OF max_client_mbps_override, is_active ON accounts
FOR EACH ROW EXECUTE FUNCTION trigger_account_speed_policy_update();

CREATE OR REPLACE FUNCTION trigger_subscription_speed_policy_change()
RETURNS TRIGGER
LANGUAGE plpgsql
AS $$
BEGIN
    IF TG_OP = 'DELETE' THEN
        PERFORM enqueue_region_speed_policy(OLD.account_id);
        RETURN OLD;
    END IF;
    IF TG_OP = 'UPDATE' AND OLD.account_id IS DISTINCT FROM NEW.account_id THEN
        PERFORM enqueue_region_speed_policy(OLD.account_id);
    END IF;
    PERFORM enqueue_region_speed_policy(NEW.account_id);
    RETURN NEW;
END;
$$;
CREATE TRIGGER subscriptions_speed_policy_insert
AFTER INSERT ON subscriptions
FOR EACH ROW EXECUTE FUNCTION trigger_subscription_speed_policy_change();
CREATE TRIGGER subscriptions_speed_policy_update
AFTER UPDATE OF account_id, plan_id, status, starts_at, ends_at ON subscriptions
FOR EACH ROW EXECUTE FUNCTION trigger_subscription_speed_policy_change();
CREATE TRIGGER subscriptions_speed_policy_delete
AFTER DELETE ON subscriptions
FOR EACH ROW EXECUTE FUNCTION trigger_subscription_speed_policy_change();

CREATE OR REPLACE FUNCTION trigger_plan_speed_policy_change()
RETURNS TRIGGER
LANGUAGE plpgsql
AS $$
DECLARE
    v_account_id UUID;
BEGIN
    FOR v_account_id IN
        SELECT DISTINCT s.account_id
          FROM subscriptions s
         WHERE s.plan_id = NEW.id
           AND s.status IN ('trial', 'active', 'past_due')
    LOOP
        PERFORM enqueue_region_speed_policy(v_account_id);
    END LOOP;
    RETURN NEW;
END;
$$;
CREATE TRIGGER plans_speed_policy_update
AFTER UPDATE OF max_client_mbps, is_active ON plans
FOR EACH ROW EXECUTE FUNCTION trigger_plan_speed_policy_change();

CREATE OR REPLACE FUNCTION trigger_device_speed_policy_change()
RETURNS TRIGGER
LANGUAGE plpgsql
AS $$
BEGIN
    IF TG_OP = 'DELETE' THEN
        PERFORM enqueue_region_speed_policy(OLD.account_id);
        RETURN OLD;
    END IF;
    IF TG_OP = 'INSERT' THEN
        PERFORM enqueue_region_speed_policy(NEW.account_id);
        RETURN NEW;
    END IF;
    IF OLD.revoked_at IS DISTINCT FROM NEW.revoked_at THEN
        PERFORM enqueue_region_speed_policy(NEW.account_id);
    END IF;
    RETURN NEW;
END;
$$;
CREATE TRIGGER account_devices_speed_policy_insert
AFTER INSERT ON account_devices
FOR EACH ROW EXECUTE FUNCTION trigger_device_speed_policy_change();
CREATE TRIGGER account_devices_speed_policy_update
AFTER UPDATE OF revoked_at ON account_devices
FOR EACH ROW EXECUTE FUNCTION trigger_device_speed_policy_change();
CREATE TRIGGER account_devices_speed_policy_delete
AFTER DELETE ON account_devices
FOR EACH ROW EXECUTE FUNCTION trigger_device_speed_policy_change();

CREATE OR REPLACE FUNCTION trigger_region_binding_speed_policy_change()
RETURNS TRIGGER
LANGUAGE plpgsql
AS $$
BEGIN
    IF TG_OP = 'INSERT' THEN
        IF NEW.status = 'active' THEN
            PERFORM enqueue_region_speed_policy(NEW.account_id);
        END IF;
        RETURN NEW;
    END IF;
    IF NEW.status = 'active' AND OLD.status IS DISTINCT FROM NEW.status THEN
        PERFORM enqueue_region_speed_policy(NEW.account_id);
    END IF;
    RETURN NEW;
END;
$$;
CREATE TRIGGER vpn_account_bindings_speed_policy_insert
AFTER INSERT ON vpn_account_bindings
FOR EACH ROW EXECUTE FUNCTION trigger_region_binding_speed_policy_change();
CREATE TRIGGER vpn_account_bindings_speed_policy_update
AFTER UPDATE OF status ON vpn_account_bindings
FOR EACH ROW EXECUTE FUNCTION trigger_region_binding_speed_policy_change();
