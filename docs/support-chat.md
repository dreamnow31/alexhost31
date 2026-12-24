# Central support tickets and global chat

The account API owns a single central conversation store in PostgreSQL. VPN regions do not maintain separate chat histories: a customer connected through any region reads and writes the same global room and the same account-owned support tickets.

## Customer API

All customer routes require the normal account session bearer token.

- `GET /api/v1/account/support/tickets` — list the authenticated account's tickets.
- `POST /api/v1/account/support/tickets` — create a ticket with `{"subject":"...","body":"..."}`.
- `GET /api/v1/account/support/tickets/{conversationID}/messages?after_id=0&limit=50` — read ticket history.
- `POST /api/v1/account/support/tickets/{conversationID}/messages` — send a message.
- `GET /api/v1/chat/global/messages?after_id=0&limit=50` — read the shared global room.
- `POST /api/v1/chat/global/messages` — send a message to the shared global room.
- `GET /api/v1/chat/attachments/{attachmentID}` — download an attachment after ownership/room authorization.

Message POST accepts JSON `{"body":"..."}` or multipart form data with a `body` field and repeated `files` fields. Unicode and emoji are preserved as UTF-8. Clients can poll with the last received numeric `after_id`; pages are bounded to 100 messages.

## Administrator API

Administrator routes require a separate administrator session.

- `GET /api/v1/admin/support/tickets?status=waiting_support`
- `GET /api/v1/admin/support/tickets/{conversationID}/messages?after_id=0&limit=50`
- `POST /api/v1/admin/support/tickets/{conversationID}/messages`
- `PATCH /api/v1/admin/support/tickets/{conversationID}` with `{"status":"waiting_customer"}`
- `GET /api/v1/admin/chat/global/messages?after_id=0&limit=50`
- `POST /api/v1/admin/chat/global/messages`
- `GET /api/v1/admin/support/attachments/{attachmentID}`

Roles:
- `super_admin` — full support access.
- `support_admin` — read and reply to tickets, moderate ticket status, and post in global chat.
- `support_readonly` — read-only access.

Ticket status values are `open`, `waiting_customer`, `waiting_support`, `resolved`, and `closed`. Closed tickets reject further customer or support messages.

## Attachments and safety

- Up to four files per message; each file is limited to 8 MiB and the full request to 20 MiB.
- Allowed detected formats: JPEG, PNG, WebP, GIF, PDF, and plain text.
- The API detects MIME from bytes; it does not trust a browser-supplied content type or file extension.
- Filenames are reduced to safe basenames. Attachments are stored as bytes in central PostgreSQL, not on a VPN region's local disk or in a public web directory.
- Attachment reads require the owning customer session, or an administrator with `support.read`.
- Responses use `nosniff`, private no-store caching, and inline rendering only for detected raster images.
- Message writes are rate-limited through the account API's shared limiter when PostgreSQL-backed runtime configuration requires it.

## Deployment note

Migration `018_support_chat.sql` creates the shared room, ticket/message records, attachment storage, and the `support_admin` role. Applying migrations in CI does not provision administrator accounts or enable a production deployment. The customer cabinet and Android chat UI must use these central endpoints; they must not cache independent region-local histories.
