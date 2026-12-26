# Android offline TARVIS backup preview

The Android migration wizard selects encrypted TARVIS .wdtt server-backup documents or supported plaintext passwords.json exports through the Storage Access Framework. Document reads are bounded to 24 MB even when a provider omits or misreports its declared length; plaintext JSON is additionally capped at 5 MB.

## Local processing

1. Encrypted .wdtt files must be a wdtt-plus-transfer / server-backup envelope. Plaintext JSON is accepted only with a .json extension and must contain the expected main_password, passwords and devices objects.
2. The backup password is entered in a masked field and used only on-device for encrypted .wdtt files; plaintext JSON does not require a password.
3. PBKDF2-HMAC-SHA256, AES-256-GCM authentication, bounded GZip expansion, embedded SHA-256 files, required backup files and manifest counts are validated before an encrypted database is passed to the preview builder.
4. Only allowlisted passwords.json client fields are read. Admin credentials, old client passwords, WireGuard keys, outbound profiles, bot tokens, IP addresses and unknown fields are excluded.
5. Client and device identifiers are pseudonymized with HMAC-SHA256. The HMAC key is non-exportable and stored in Android Keystore. It remains stable across app restarts and updates on the same installation.
6. The source namespace is derived from the SHA-256 digest of the selected document. Re-selecting the same file on the same installation therefore produces the same HMAC fingerprints; a different export produces a different namespace.
7. The preview stays in Compose memory and the wizard window uses FLAG_SECURE. The encrypted source document and extracted database byte arrays are wiped after processing.

The HMAC identity is local to the Android installation. Reinstalling the app or clearing its Keystore data creates a new identity key and therefore new preview fingerprints. Unexpected Keystore access errors fail the preview instead of silently rotating a healthy identity; only a key reported as permanently invalidated or unrecoverable is replaced. The current slice provides local validation and a sanitized preview only; it does not send records to the Account API or create accounts.

## Validation limits

- Selected document: 24 MB.
- Plaintext JSON or decrypted database: 5 MB.
- Clients: 500.
- Device records: 2,048.
- Traffic history: 3,660 days per client.
- Source ID: derived locally from the encrypted document digest.

All validation is non-production. Do not use a live migration to test the flow.
