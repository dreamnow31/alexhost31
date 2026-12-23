-- Persist the selected protocol with each durable regional operation.
ALTER TABLE client_configuration_outbox ADD COLUMN IF NOT EXISTS protocol_mode TEXT;

UPDATE client_configuration_outbox o
SET protocol_mode = c.protocol_mode
FROM client_configurations c
WHERE c.id = o.configuration_id
  AND o.protocol_mode IS NULL;

ALTER TABLE client_configuration_outbox
    ALTER COLUMN protocol_mode SET NOT NULL;

ALTER TABLE client_configuration_outbox
    ADD CONSTRAINT client_config_outbox_protocol_mode_check
    CHECK (protocol_mode IN ('legacy','srtp','srtp-wrap','srtp-wrap-a','srtp-wrap-s','csqtt'));
