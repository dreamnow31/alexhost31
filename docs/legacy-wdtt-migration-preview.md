# WDTT-Plus / TARVIS: safe legacy-client preview

This stage creates a local, sanitized preview from either a backed-up WDTT-Plus/TARVIS server JSON database or an encrypted Windows TARVIS .wdtt server-backup transfer. It does not connect to a VPS, write to PostgreSQL, create accounts, or change VPN access.

## Encrypted Windows TARVIS backup

The importer recognizes wdtt-plus-transfer / server-backup version 1 wrappers and validates the documented PBKDF2-HMAC-SHA256 parameters, AES-256-GCM authentication tag, GZip payload limit, wdtt-server-backup payload version, embedded file hashes, required WireGuard-key file shape, and manifest client/device counts. It extracts only the verified passwords.json bytes for the existing allowlist preview. WireGuard keys, outbound profiles, backup policies, and other decrypted backup contents are not copied to the preview.

For .wdtt files, the CLI asks for the backup password in the terminal without echoing it. Do not put the password in command-line arguments, environment variables, chat, logs, or repository files. A password manager may pipe it through standard input using --password-stdin. The password is needed only for local decryption.

## Fields read

The importer uses an allowlist only:

- the old client key is converted into a stable HMAC-SHA256 identifier;
- expires_at is preserved as the exact end time; zero means non-expiring access in the legacy server;
- access status is evaluated at preview-generation time;
- download/upload counters, traffic limits, speed limits, and daily traffic history;
- device binding is converted into an HMAC identifier; only the device name and model are read.

Secrets are not copied to the result: main_password, bot_token, old client passwords, vk_hash, private/public WireGuard keys, IP addresses, and unknown fields. Client labels may contain personal data, so keep the preview private and do not attach it to public issues or logs.

## Run

1. If working from an old VPS, make a separate backup of its JSON database first; do not read the live file while the server is writing to it. An already-exported encrypted Windows TARVIS .wdtt server-backup file can be used directly without manually unpacking it.
2. Generate a persistent random secret of at least 32 bytes and pass it through ALEXHOST31_LEGACY_IDENTITY_KEY. Reuse the same secret when regenerating a preview for the same source so pseudonymous IDs remain stable. Never commit this secret, put it in command-line arguments, or store it in the JSON file.
3. Run from the repository root:

   ALEXHOST31_LEGACY_IDENTITY_KEY="..." go run ./cmd/legacy-import --input /secure/backup/TARVIS-backup.wdtt --source-id region-a --output /secure/reports/region-a-preview.json

   The same command also accepts a plaintext passwords.json file. For an encrypted .wdtt file, the backup password is requested locally with terminal echo disabled. If a password manager supplies standard input, add --password-stdin.

   The default output is - (stdout). A report file is created with mode 0600; an existing file is never overwritten.
4. For repeatable expiry checks, pass --as-of 2026-12-24T12:00:00Z.

Tests:

   go test ./internal/legacyimport ./cmd/legacy-import

## Not imported yet

This preview does not move payments, balance, payment history, old passwords, VPN keys, or active sessions. The legacy server JSON database alone does not prove payment history. Those values may only be imported from a verified billing source.

The next stage must link legacy_client_id to a verified AlexHost31 account using a one-time proof of control of the old access, then create a legacy entitlement with the exact expires_at. A future importer must enforce a unique key (source_id, legacy_client_id) and maintain a migration journal. Old access must remain unchanged until the new connection is verified. Existing customers should retain their already-paid device allowance until the paid term ends.

Do not perform a bulk import or disable old servers based on this preview.
