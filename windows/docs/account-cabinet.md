# Windows account cabinet

## Scope

Add a first-class **Кабинет** destination to the Windows application, separate from local connection profiles and owner/server administration. The cabinet must use the same account API and field semantics as Android.

## Shared API contract

The Windows client now has an isolated HTTP client for:

- `POST /api/v1/auth/login` — username/password, returns `access_token`.
- `GET /api/v1/account/summary` — Bearer token; optional fields: `balance_rub`, `subscription_status`, `remaining_days`, `traffic_used_bytes`, `traffic_quota_bytes`, `ping_ms`, `device_count`, `plan_name`.
- `POST /api/v1/auth/logout` — Bearer token.

The base URL must be supplied as `ALEXHOST31_API_BASE_URL` (HTTPS only). No production endpoint is hardcoded or changed by this feature.

Missing summary fields remain null and must be displayed as unavailable, never as fabricated zero values.

## UI and security follow-up

- Add a dedicated navigation destination named **Кабинет** without removing existing connection, profile, or server-owner workflows.
- Implement login, loading, refresh, expired-session and logout states.
- Persist only the access token using Windows DPAPI with user scope; never persist the password. Clear unusable encrypted state on decrypt failure.
- Show account balance, plan, subscription status/expiry, traffic, ping and device count.
- Add device management, payment history and top-up only when their corresponding backend endpoints are present and verified. Do not simulate payment completion.
- Keep the first five devices included, additional devices at 20 RUB/month each, and account maximum at 50 devices.
- Add tests for API parsing, null fields, HTTP failures, session protection and navigation.
- Match Android account terminology and data semantics while using native Windows layout.

## Safety

This work is isolated in a Draft PR based on the current Windows update-feed branch. Do not merge to `main`, publish installers/releases, configure DNS, or deploy services as part of this task.


## Предоплаченные тарифы в очереди

- Клиент сортирует ожидающие активации покупки по времени покупки от самой ранней к самой поздней; при одинаковом времени используется стабильная сортировка по ID.
- Активировать можно только следующий тариф в очереди. Сервер дополнительно проверяет FIFO-порядок и остаётся источником истины.
- Для ещё не активированного тарифа доступно действие «Отменить и вернуть деньги». Перед запросом показывается подтверждение с суммой возврата.
- Отмена отправляется на `POST /api/v1/account/tariff-purchases/{purchaseID}/cancel`. Сервер атомарно помечает покупку отменённой и возвращает точную сохранённую сумму на баланс через ledger. Повторный запрос безопасен; уже активированный тариф сервер отклоняет.
- После отмены клиент обновляет баланс, очередь и историю покупок. Если сервер отвечает конфликтом (например, тариф успел активироваться), UI сообщает об изменении состояния и обновляет кабинет.


**Интеграционная зависимость:** endpoint отмены реализован в backend-ветке `feature/alexhost31-multiple-tariff-subscriptions` (PR #67). В базовой ветке Windows PR `feature/alexhost31-windows-update-feed` этот маршрут пока отсутствует. Поэтому UI-клиентская часть и тесты готовы, но действие станет доступно на сервере только после включения backend-изменений в общий релизный контур. До этого сервер может вернуть 404; клиент не должен считать возврат выполненным.
