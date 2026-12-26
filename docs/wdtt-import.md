# WDTT v1.5.76 import foundation

AlexHost31 reads WDTT using the documented panel API over HTTPS: authenticate
with POST /login, then GET /panel/api/users. No WDTT mutation, restart, or
service-control endpoint is called.

WDTT masks the API's password field and exposes the canonical account identifier separately as password_key. The importer fingerprints password_key only; it never uses the masked password field. The system main account row (is_main=true) is excluded. A keyed HMAC-SHA256
fingerprint supports duplicate detection and a stable generated AlexHost31
username; the legacy value is never returned in previews or errors. The
fingerprint key must be at least 32 random bytes and must be kept server-side.
The source namespace scopes identifiers to one WDTT panel. Never use a
user-supplied key or log the fingerprint key.

Imported users must set a new AlexHost31 password. WDTT credentials, share
links, and WireGuard keys are not copied. Device IDs are preview metadata only;
new AlexHost31 devices and VPN keypairs must be provisioned independently.

total_gb is converted with decimal GB (1 GB = 1,000,000,000 bytes). Explicit
byte counters take precedence. expires_at is authoritative; human-readable
expiry labels require operator review and block import. Missing active status
also blocks import. Expired and inactive source users are marked inactive.
Duplicate source identifiers are not importable. The preview estimates the additional-device charge at 20 RUB per bound device above the first five, without charging anything during preview.

The URL must use HTTPS and may include a path prefix such as /wdtt. Redirects
must remain on the same HTTPS host, responses are capped at 4 MiB, and requests
have a 12-second timeout. Credentials are held only in the in-memory client.

## Administrator preview API

When the administrator API is enabled on its loopback listener, a super
administrator can request POST /api/v1/admin/import/wdtt/preview with JSON
fields panel_url, username, and password. The endpoint authenticates to WDTT,
reads users, checks generated usernames against PostgreSQL, and returns a
preview. Billing/support/read-only roles cannot use this endpoint.

Configure ALEXHOST31_WDTT_IMPORT_FINGERPRINT_KEY as base64-encoded random data
of at least 32 bytes. Keep it in the server secret store; never put it in a
request, source control, or logs. The fingerprint namespace includes the WDTT
panel origin and path. If the key is absent, the preview endpoint remains
unavailable.

Current scope: authenticated read-only retrieval, administrator preview, and transactional central account/subscription import. Regional VPN provisioning remains a separate follow-up requiring verified adapter capabilities and safe device re-enrollment.

## Transactional import

A super administrator can commit a refreshed selection with
POST /api/v1/admin/import/wdtt/commit. The request supplies the WDTT panel
connection, a selected AlexHost31 plan, a caller-generated idempotency key
(16-128 characters), and 1-20 selected source fingerprints from the latest
preview. The endpoint fetches WDTT again and rejects records whose status,
expiry, device count, or duplicate state changed after preview.

The commit is one PostgreSQL transaction: it creates disabled AlexHost31
accounts, subscriptions, source mapping records, one-time password setup
tokens, and both account/admin audit events. The transaction is all-or-nothing.
A source namespace advisory lock, unique source fingerprint, username
uniqueness, and batch idempotency prevent concurrent/repeated imports.

Each created account remains unable to log in until the user calls
POST /api/v1/auth/password-setup with the returned one-time setup token and a
new 12-72 byte password. The token is returned once in the commit response,
stored only as a SHA-256 hash, expires after seven days, and is invalidated
after use. The administrator must deliver it to the correct user over a
separate secure channel; do not put it in tickets or public chat. If the response is lost, the batch is still committed and cannot be replayed.
A super administrator can issue a replacement token with
POST /api/v1/admin/import/wdtt/setup-token/reissue using source_namespace and
source_fingerprint. Reissue is audited, invalidates older unused tokens, and
is refused after password setup has been completed.

The selected active AlexHost31 plan is applied to each imported subscription,
but automatic renewal is disabled to avoid unexpected charges. The imported
WDTT expiry is retained; expired/deactivated subscriptions are imported as
expired/cancelled. The subscription device-limit snapshot preserves the
WDTT limit (up to 20) and must fit within the selected plan. The AlexHost31
tariff remains five included devices and 20 RUB/month per additional registered
device.

WDTT device IDs are retained as non-secret migration metadata only. Device
records and WireGuard keys are not copied: each user must re-register devices
in AlexHost31 and receive new VPN configurations. Historical traffic counters
and source speed-limit values are retained as metadata for later reconciliation;
the speed field units must be verified before applying them to a live adapter; historical usage is not incorrectly booked into the current
monthly traffic ledger. WDTT has no AlexHost31 wallet balance, so no balance
or payment history is fabricated.

No WDTT API mutation is called. The old panel and VPN server remain unchanged.

## Administrator and user pages

With the administrator API enabled on its loopback listener, open
/admin/import/wdtt to use the built-in wizard. It authenticates through the
separate administrator session API, loads eligible active plans, previews
source records, allows selection, commits an atomic batch, and displays the
one-time setup tokens and setup links. The browser keeps the administrator
session token in memory only; it does not write credentials or tokens to
localStorage. The page and its assets are served locally with a restrictive
Content-Security-Policy and no third-party scripts.

Users open /setup-password#token=... from the secure link delivered by the
administrator, set a new password, and then sign in to the AlexHost31 app.
The setup page removes the token from the browser address bar after successful
use. Treat the link as a password-reset credential and send it only through a
trusted private channel.


### Первоначальная регистрация импортированного клиента

После перехода по одноразовой ссылке пользователь задаёт новый пароль (пароль WDTT не переносится). После успешной активации браузер формирует локальный файл `AlexHost31-login.txt` с логином и введённым паролем и инициирует его загрузку; если браузер блокирует автоматическую загрузку, на странице остаётся явная ссылка для ручного скачивания. Сам пароль в API-ответ не возвращается: API передаёт только логин, а файл собирается в браузере из введённого пользователем значения. Парольное поле очищается после формирования файла; сервер хранит только bcrypt-хеш. Пользователю следует сохранить файл в защищённом месте. Повторно скачать пароль с сервера нельзя — при утрате используется сброс пароля.


### Значки приложения AlexHost31

Единый исходный арт аниме-стиля хранится в `docs/icon-sources/alexhost31_anime_icon.jpg`; копия для сборки Windows находится в `windows/src/Tarvis.App/Assets/Brand/Anime.jpg`. Windows генерирует многоразмерный ICO из этого изображения через `windows/installer/create-icon.ps1`. Android запускает `generate_icon_assets.py` автоматически перед `preBuild` и обновляет launcher, round/adaptive foreground, monochrome, notification/tile и Android TV assets. Для локальной Android-сборки требуется Python 3 и Pillow (`python -m pip install Pillow`). Исходное изображение — 192×192; генератор масштабирует его для целевых плотностей.


## Offline encrypted-backup API

The Android offline path does not connect to the legacy WDTT panel and never uploads the backup file, its password, old client passwords, or VPN keys. After a super administrator signs in to the new Account API, the Android client requests a per-source HMAC identity key with:

`POST /api/v1/admin/import/wdtt/offline/identity-key`

The request contains only a source namespace in the form `offline-<32 lowercase hex characters>`. For encrypted `.wdtt` backups, Android derives it from the source host inside the authenticated encrypted payload so successive backup generations from the same host share an identity. For plaintext JSON, which is editable and unauthenticated, any `source_host` field is ignored and the namespace is derived from the exact document digest. The response is `Cache-Control: no-store` and contains a server-derived HMAC-SHA256 key. The Android app keeps it in memory only. The key is derived from ALEXHOST31_WDTT_IMPORT_FINGERPRINT_KEY and the source namespace; it is not stored in PostgreSQL or written to logs.

The client uses this key to create stable source fingerprints and a record signature over the normalized allowlisted import fields. The signature is length-prefixed and includes the source namespace, fingerprint, generated username, active/expiry state, device IDs and limits, quota/traffic values, speed limits, and reset requirement. The API recomputes the signature before accepting a commit; changing a normalized record after preview invalidates its signature.

A super administrator commits selected normalized records with:

`POST /api/v1/admin/import/wdtt/offline/commit`

The request contains source namespace, plan ID, idempotency key, and signed normalized records. It contains no panel URL, panel username/password, source backup, or raw source client key. The API validates the source namespace, generated username/fingerprint relationship, record signatures, device/traffic/expiry bounds, and reset requirement. The existing PostgreSQL transaction then rechecks plan compatibility, account usernames, source duplicates, and batch idempotency before creating disabled accounts and one-time setup tokens. Offline imports are recorded with source version `server-backup`.

The server-issued identity key is a scoped import credential. Keep it in memory only, clear it after the operation, and never include it in telemetry or crash reports. The Account API is not enabled for production offline migrations until the Android client integration and non-production end-to-end tests are complete.
