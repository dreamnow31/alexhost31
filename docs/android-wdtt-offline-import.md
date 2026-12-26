# Android offline TARVIS backup preview

The Android migration wizard can select an encrypted TARVIS .wdtt server-backup document through the Storage Access Framework. The content resolver stream is bounded to 24 MB even when the provider does not report a document size.

## Local processing

1. The selected file must be a wdtt-plus-transfer / server-backup envelope.
2. The backup password is entered in a masked field and is used only on-device.
3. PBKDF2-HMAC-SHA256, AES-256-GCM authentication, bounded GZip expansion, embedded SHA-256 files, required backup files, and manifest counts are validated before the database is exposed to the preview parser.
4. Only the allowlisted passwords.json client fields are read. Admin credentials, old client passwords, WireGuard keys, outbound profiles, bot tokens, IP addresses, and unknown fields are not copied into preview models.
5. Client and device identifiers are pseudonymized with HMAC-SHA256. The HMAC key is non-exportable and held in Android Keystore; the source ID is included in the MAC domain so different source namespaces do not collide.
6. The preview stays in Compose memory and the wizard window uses FLAG_SECURE. The encrypted source document and extracted database byte arrays are wiped after processing.

The current Android offline slice provides local validation and a sanitized preview only. It does not yet send records to the Account API or create accounts. The next implementation slice must add an authenticated, transactional offline-import API with server-side source identity and idempotency validation before any account creation is enabled.

## Validation limits

- Encrypted document: 24 MB.
- Decrypted database: 5 MB.
- Clients: 500.
- Device records: 2,048.
- Traffic history: 3,660 days per client.
- Source ID: 2–64 lowercase letters, digits, dots, underscores, or hyphens.

All validation is non-production. Do not use a live migration to test the flow.
