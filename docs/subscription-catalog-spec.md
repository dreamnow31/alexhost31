# AlexHost31 — спецификация тарифов и подписочной системы

**Статус:** проектная спецификация для ревью. Не является разрешением на production-развёртывание.  
**Базовая ветка:** `feature/alexhost31-region-agent`.  
**Модель:** подписки; без тарификации по трафику.  
**Общий предел:** до 50 активных устройств на аккаунт. Все упоминания лимита 100 устройств ниже в старом проектном тексте считаются устаревшими.

## 1. Зафиксированные продуктовые решения

1. Категории: личные, семейные, командные и корпоративные.
2. Биллинг только по подписке. Трафик не влияет на стоимость и не порождает списаний.
3. Бесплатный доступ — только пробный период (trial), а не бессрочный бесплатный тариф.
4. Стандартный trial: 7 календарных дней, 1 устройство, без списания денег. Значения должны быть изменяемыми администратором.
5. Первые 5 активных устройств аккаунта включены в базовую модель. Каждое активное устройство сверх пяти — 2 000 копеек (20 ₽) за полный месячный период, если тариф/индивидуальное предложение явно не задаёт иной размер скидки. Максимум — 50 активных устройств.
6. Тарифы, цены, лимиты и возможности хранятся на сервере. APK и веб-клиент получают read-only каталог через API и не являются источником истины.
7. Все суммы хранятся целыми копейками RUB. Денежные вычисления с float запрещены.
8. Платёжный провайдер пополняет внутренний баланс. Подписка и доп. устройства оплачиваются из баланса. Подтверждение платежа и зачисление должны оставаться идемпотентными.
9. Существующие подписки сохраняют условия, зафиксированные на момент покупки, до следующего продления. Изменение прайса не должно задним числом менять выставленный период.

## 2. Предлагаемый публичный каталог

Это стартовые коммерческие значения для обсуждения и админского редактирования, а не обязательные hard-coded константы. Все тарифы ежемесячные; базовая квота — 5 устройств, дополнительные слоты рассчитываются отдельно.

| ID | Название | Категория | Цена/мес. | Возможности |
|---|---|---|---:|---|
| `personal` | Personal | Личный | 149 ₽ | Один владелец, все опубликованные локации |
| `plus` | Plus | Личный | 229 ₽ | Повышенный приоритет поддержки |
| `pro` | Pro | Личный | 349 ₽ | Расширенная статистика и управление устройствами |
| `family` | Family | Семейный | 449 ₽ | До 5 участников, общий платёж, роли владельца/участника |
| `family_max` | Family Max | Семейный | 599 ₽ | До 10 участников, расширенное управление |
| `team` | Team | Командный | 899 ₽ | До 10 участников, приглашения и общий баланс |
| `office` | Office | Командный | 1 299 ₽ | До 25 участников, роли менеджера и отчёты |
| `business` | Business | Корпоративный | 1 799 ₽ | До 50 участников, аудит действий и приоритетная поддержка |
| `enterprise` | Enterprise | Корпоративный | По договору | Индивидуальная цена, до 50 устройств, настраиваемые роли и SLA-параметры |

**Важно о лимитах:** глобальный максимум — 100 активных устройств на один аккаунт. Тариф задаёт доступный функционал и лимит участников/организационной структуры; он не отменяет оплату дополнительных устройств. Для простых индивидуальных тарифов владелец может подключить до 100 устройств с соответствующей доплатой. Для семейных/командных тарифов устройства участников суммируются в общий лимит аккаунта. Enterprise-цена может быть индивидуальной, но верхний системный лимит остаётся 50, пока отдельное изменение архитектуры и политики не будет утверждено.

### 2.1 Trial

- По умолчанию: 7 дней, 1 устройство, один trial на подтверждённый аккаунт.
- Включение trial фиксируется событием аудита и уникальным ограничением на account_id.
- Trial не запрашивает платёжные реквизиты и не списывает баланс.
- Автоконверсия в платную подписку выключена по умолчанию. Пользователь явно выбирает тариф и подтверждает оплату/автопродление.
- По завершении trial статус становится `expired`; VPN-доступ переводится в состояние, предусмотренное политикой grace period, без удаления истории и привязки аккаунта.
- Администратор может менять длительность, число устройств и доступные категории, но не может создать повторный trial в обход ограничения без отдельного аудируемого override.

### 2.2 Дополнительные устройства

- Первые 5 активных устройств — включены.
- Слоты 6–50: 2 000 копеек за один месячный период на слот.
- Списание выполняется за аккаунт и период, а не как несвязанные случайные списания по отдельным строкам устройств.
- При отзыве устройства будущая стоимость уменьшается со следующего расчётного периода; возврат за уже начатый период не производится, если администратор не оформил отдельную корректировку.
- Повторная регистрация того же device key не создаёт вторую платную позицию.
- При попытке зарегистрировать 51-е активное устройство API возвращает `DEVICE_LIMIT_REACHED`.
- Платёж за новый слот должен быть подтверждён до предоставления дополнительному устройству доступа. Первые пять слотов не требуют отдельной оплаты.

## 3. Периоды, продление и статусы

Подписка использует календарные месяцы в UTC: дата начала плюс один календарный месяц с безопасным переносом конца месяца (например, 31 января → последний день февраля). Для trial используется точная длительность в днях. Период подписки и сумма фиксируются в snapshot.

Статусы:
- `trial` — бесплатный пробный доступ;
- `active` — оплаченный действующий период;
- `past_due` — наступил срок оплаты, баланс недостаточен;
- `grace` — временное окно на пополнение, если оно включено политикой;
- `expired` — срок закончился;
- `cancelled` — пользователь отменил последующее автопродление, текущий оплаченный период сохраняется.

Отмена автопродления не отзывает доступ немедленно. Неуспешное списание не должно создавать отрицательный баланс. Рекомендуемая начальная grace period — 3 дня (настраиваемая); после неё доступ деактивируется через безопасный provisioning workflow. Возобновление после пополнения баланса должно восстанавливать доступ идемпотентно.

## 4. Расчёт стоимости

### 4.1 Формула

Пусть:
- (P) — цена тарифа в копейках за месяц;
- (D) — число активных устройств аккаунта в момент расчёта;
- (I=5) — включённые устройства;
- (E=2,000) — цена одного дополнительного устройства за месяц;
- (N=max(0,D-I)) — число платных слотов;
- (M) — число месячных периодов;
- (r) — скидка в basis points (например, 500 = 5%).

Месячная сумма до скидки:

`monthly = P + N × E`

Итог за выбранный период:

`total_kopecks = round_half_up((monthly × M) × (10000 - r) / 10000)`

Скидка применяется к подписке и доп. слотам только если это явно указано в настройке кампании/тарифа. По умолчанию скидка на продление не распространяется на доп. устройства. API возвращает разбивку: цена тарифа, число включённых устройств, число платных слотов, цена слотов, скидка, сумма к оплате и срок действия quote.

### 4.2 Примеры при стандартной цене слота 20 ₽

| Тариф | Устройств | Тариф | Доп. слоты | Итого/мес. |
|---|---:|---:|---:|---:|
| Personal | 5 | 149 ₽ | 0 ₽ | 149 ₽ |
| Personal | 8 | 149 ₽ | 60 ₽ | 209 ₽ |
| Family | 10 | 449 ₽ | 100 ₽ | 549 ₽ |
| Team | 20 | 899 ₽ | 300 ₽ | 1 199 ₽ |
| Business | 50 | 1 799 ₽ | 900 ₽ | 2 699 ₽ |
| Enterprise | 100 | по договору | 1 900 ₽ | цена договора + 1 900 ₽ |

### 4.3 Длительная оплата

Начальные скидки как управляемые кампании: 3 месяца — 5%, 6 месяцев — 10%, 12 месяцев — 20%. Это не кодовые константы. Каждая кампания задаёт: eligible plans, start/end, max redemptions, discount basis points, применимость к доп. устройствам, stacking policy. Одновременно применяется не более одной процентной скидки и одного фиксированного кредита, если администратор явно не разрешил иное.

### 4.4 Точность и устойчивость

- Все расчёты выполняются в int64 копейках с проверкой переполнения.
- Никаких float в API, SQL или приложении для денег.
- Перед оплатой создаётся quote с UUID, версией тарифа, snapshot цены, числом устройств, сроком и expires_at.
- Подтверждение использует quote ID и idempotency key.
- Повтор того же запроса возвращает прежний результат, а повтор ключа с другим payload даёт 409.
- Изменение количества устройств между quote и оплатой приводит к пересчёту/отказу старого quote, а не к незаметному дополнительному списанию.

## 5. Модель данных PostgreSQL

Текущая схема уже содержит `plans`, `subscriptions`, `account_ledger`, `payments`, `account_devices`, `account_audit_events`. Текущие ограничения `plans.included_devices = 5`, `plans.max_devices = 50` и Go-константа 50 не поддерживают новый предел 100. Их нельзя обходить только изменением UI: нужна отдельная миграция и серверная валидация.

Предлагаемая миграция `005_subscription_catalog.sql` (проект схемы; применять только после ревью и тестов):

### 5.1 plans — версионируемый каталог

Добавить:
- `category TEXT NOT NULL DEFAULT 'personal'` с CHECK: personal/family/team/business;
- `billing_interval TEXT NOT NULL DEFAULT 'month'` (на первом этапе только month);
- `included_devices SMALLINT NOT NULL DEFAULT 5` (CHECK 5..100; стандартное значение 5);
- `max_devices SMALLINT NOT NULL DEFAULT 100` (CHECK included_devices..50);
- `extra_device_monthly_kopecks BIGINT NOT NULL DEFAULT 2000` (>= 0);
- `trial_eligible BOOLEAN NOT NULL DEFAULT FALSE`;
- `sort_order INT NOT NULL DEFAULT 100`;
- `is_public BOOLEAN NOT NULL DEFAULT TRUE`;
- `features JSONB NOT NULL DEFAULT '{}'`;
- `max_members SMALLINT NOT NULL DEFAULT 1`;
- `version INT NOT NULL DEFAULT 1`;
- `updated_at TIMESTAMPTZ NOT NULL DEFAULT now()`;
- `archived_at TIMESTAMPTZ`.

Удалить/заменить прежние жёсткие CHECK, допускающие только 50 устройств. Цена остаётся в копейках. Архивирование предпочтительнее удаления тарифа, на который ссылаются подписки.

### 5.2 plan_versions и snapshots

Для воспроизводимости финансовой истории создать `plan_versions`:
- `id UUID PRIMARY KEY`, `plan_id TEXT REFERENCES plans`, `version INT`;
- `monthly_price_kopecks BIGINT`, `included_devices SMALLINT`, `max_devices SMALLINT`, `extra_device_monthly_kopecks BIGINT`;
- `features JSONB`, `effective_from`, `effective_until`, `created_by`, `created_at`;
- UNIQUE(plan_id, version).

В `subscriptions` добавить `plan_version_id UUID`, `price_snapshot_kopecks BIGINT`, `included_devices_snapshot SMALLINT`, `extra_device_price_snapshot_kopecks BIGINT`, `billing_interval`, `trial_started_at`, `trial_ends_at`, `cancelled_at`, `grace_ends_at`, `updated_at`. При покупке/продлении фиксировать снимок, чтобы редактирование каталога не меняло текущий оплаченный период.

### 5.3 quotes, invoices и ledger

Создать:
- `billing_quotes`: id, account_id, plan_version_id, device_count, period_count, currency, subtotal_kopecks, discount_kopecks, total_kopecks, breakdown JSONB, idempotency_key, expires_at, consumed_at, created_at; UNIQUE(account_id,idempotency_key).
- `billing_invoices`: id, account_id, subscription_id, period_start, period_end, amount_kopecks, currency, status (draft/paid/past_due/void/refunded), quote_snapshot JSONB, idempotency_key, paid_at, created_at; UNIQUE(subscription_id,period_start).
- `billing_invoice_lines`: id, invoice_id, line_type (plan/addon_device/discount/credit), quantity, unit_amount_kopecks, amount_kopecks, description, metadata JSONB.
- Расширить `account_ledger.entry_type` контролируемыми значениями `invoice_charge`, `invoice_refund`, `bonus_credit` только если бонусный кошелёк будет отдельно спроектирован; не смешивать бонусы с денежным балансом.
- Уникальность списания по invoice ID: UNIQUE(reference_type, reference_id, entry_type).

### 5.4 trial, команды и промо

Создать:
- `trial_grants(account_id, subscription_id, granted_at, ends_at, policy_version, granted_by)`, UNIQUE(account_id) для одного trial;
- `subscription_members(subscription_id, account_id, role, invited_at, accepted_at, revoked_at)`, роли owner/admin/member/billing;
- `promo_campaigns(id, code, discount_type, discount_value, starts_at, ends_at, max_redemptions, per_account_limit, eligible_plan_ids, applies_to_addons, is_active, created_by)`;
- `promo_redemptions(id, campaign_id, account_id, quote_id, discount_kopecks, redeemed_at)`, уникальные ограничения на кампанию/аккаунт по политике;
- `billing_settings(key, value JSONB, updated_by, updated_at)` для trial/grace/прайса устройств и параметров расчёта; доступ только admin.

### 5.5 Инварианты БД

- Не более 100 активных устройств на аккаунт обеспечивается транзакционной блокировкой строки account и серверной проверкой; CHECK на отдельной строке не может обеспечить aggregate limit.
- Уникальный активный device key сохраняется.
- Один invoice на подписку и начало периода.
- Нельзя редактировать paid invoice или price snapshot.
- Все суммы >= 0; refund отражается отдельной компенсирующей проводкой, а не изменением старой записи.
- Все административные изменения прайса и ручные корректировки аудируются.
- Миграция не начисляет ретроактивные платежи и не отзывает текущие доступы.

## 6. Центральный API

Все account endpoints требуют Bearer session. Admin endpoints требуют отдельную авторизацию и RBAC; наличие account session недостаточно. Ответы содержат стабильный `code`, человекочитаемое `message` и `request_id`. В денежных полях используются целые копейки.

### Публичный каталог

- `GET /api/v1/plans?category=personal` — только активные публичные тарифы, цены, локализованные названия, возможности, включённые устройства, верхний лимит, период.
- `GET /api/v1/plans/{planID}` — карточка конкретного тарифа.
- Не возвращать внутренние поля, секреты, cost basis и настройки провайдера.

### Trial и подписка

- `GET /api/v1/account/subscription` — текущая подписка, snapshot цены, даты, auto_renew, grace, устройства.
- `POST /api/v1/account/trial` — запрос trial; идемпотентный, проверяет eligibility.
- `POST /api/v1/account/subscription/quote` — plan_id, period_count, promo_code; сервер сам получает device_count и вычисляет сумму.
- `POST /api/v1/account/subscription/checkout` — quote_id + Idempotency-Key; списывает баланс атомарно и создаёт/продлевает подписку.
- `PATCH /api/v1/account/subscription/auto-renew` — включить/отключить продление.
- `POST /api/v1/account/subscription/cancel` — отмена следующего продления, не немедленный отзыв.
- `POST /api/v1/account/subscription/change` — смена тарифа; по умолчанию со следующего периода. Немедленная смена требует quote и явного подтверждения.

### Устройства и команда

- Существующие `GET/POST /api/v1/account/devices`, `DELETE /api/v1/account/devices/{deviceID}` сохраняются, но лимит 50 заменяется на policy limit 100.
- `GET /api/v1/account/members`, `POST /api/v1/account/invitations`, `POST /api/v1/account/invitations/{id}/accept`, `DELETE /api/v1/account/members/{id}`.
- Количество устройств для quote вычисляется сервером, а не принимается доверенным числом от клиента.

### Платежи и администрирование

- Существующий YooMoney top-up flow остаётся отдельным: подтверждённый webhook → одна проводка пополнения.
- `GET /api/v1/account/invoices`, `GET /api/v1/account/ledger`.
- `GET /admin/api/v1/plans`, `POST /admin/api/v1/plans`, `PATCH /admin/api/v1/plans/{id}`, `POST /admin/api/v1/plans/{id}/archive`.
- `GET/PUT /admin/api/v1/billing/settings`.
- `GET/POST/PATCH /admin/api/v1/promo-campaigns`.
- `GET /admin/api/v1/billing/invoices`, `POST /admin/api/v1/accounts/{id}/billing-adjustments`.
- Любая ручная корректировка требует причины, actor ID, audit event и компенсирующей ledger entry. Секреты и raw payment payload не отображаются.

## 7. Админ-панель

Разделы:
1. **Тарифы:** список, категории, публичность, статус, сортировка, архивирование.
2. **Редактор тарифа:** имя/описание, цена в ₽ с переводом в копейки на сервере, категория, функции, max_members, included/max devices, цена слота, trial eligibility, период.
3. **Версии:** preview diff, effective date, автор; существующие subscriptions/invoices не переписываются.
4. **Trial policy:** длительность, лимит устройств, допустимые категории, one-trial-per-account.
5. **Billing policy:** цена доп. устройства, grace period, скидочные периоды, правила prorating и auto-renew.
6. **Промокоды:** тип скидки, диапазон действия, лимит активаций, тарифы, stacking.
7. **Аккаунты:** текущий тариф, состояние оплаты, участники, устройства, invoice/ledger history; не показывать VPN-пароли.
8. **Сверка:** начисления, возвраты, ошибки webhook, повторные задачи; повтор операций безопасен по idempotency key.
9. **Аудит:** кто/когда изменил цену, лимит, промокод, trial или баланс.

RBAC: `super_admin` — всё; `billing_admin` — тарифы/платежи/корректировки; `support` — read-only аккаунты и заявки без секретов; `analyst` — агрегированная статистика. Опасные операции требуют подтверждения и причины. Для прайса нужен preview, затем сохранение новой версии; нельзя редактировать задним числом.

## 8. Безопасность и целостность

- Проверять права на каждый account_id по session token; запрет IDOR.
- Admin API отделён от пользовательского API и проверяет роль на сервере.
- Rate limit для login, trial, quote, invitation и promo endpoints.
- CSRF защита для cookie-based админки; если Bearer — хранить токены безопасно.
- Не логировать access tokens, пароли, device keys, webhook secrets, региональные токены или VPN connection credentials.
- Все изменения баланса и подписки — PostgreSQL transaction; remote region calls — только через outbox после commit.
- Не держать DB transaction открытой во время вызова регионального агента.
- Provision/activate/deactivate региона должны быть идемпотентными; доступ активировать после успешной оплаты, а при сбое отправлять задачу в retry/reconciliation.
- Публичный каталог не раскрывает api_base_url регионов.
- Секреты остаются в secret manager/environment, не в Git и не в APK.

## 9. Фоновая обработка и состояния

Outbox jobs: `subscription.provision`, `subscription.renew`, `subscription.deactivate`, `device.activate`, `device.deactivate`. У каждой задачи operation UUID, idempotency key, attempts, next_attempt_at, locked_at, last_error_code, created_at. Retry с exponential backoff + jitter; terminal failures попадают в dead-letter/reconciliation. Логи содержат operation ID и код ошибки, но не credential payload.

Рекомендуемый порядок продления:
1. В транзакции заблокировать account и due subscription.
2. Посчитать один invoice на следующий период, зафиксировать snapshot.
3. Если баланса достаточно — ledger debit и invoice paid в той же транзакции; обновить даты/статус.
4. Добавить outbox event на удалённое продление/активацию.
5. Если средств недостаточно — invoice past_due, статус подписки past_due, применить grace policy; не создавать отрицательный баланс.
6. Worker применяет удалённое изменение идемпотентно и отмечает outbox.
7. Reconciliation сравнивает центральную привязку и состояние регионального агента.

## 10. Миграция от текущей схемы

Текущая реализация содержит планы с CHECK `included_devices = 5`, `max_devices = 50`; Go device API ограничивает 50; billing worker отдельно продлевает подписку и device periods. Новый предел 100 требует согласованных изменений схемы, Go validation и тестов.

План безопасной миграции:
1. Добавить новую миграцию 005 только после проверки всех потребителей колонок `plans` и `account_devices`.
2. Заменить hard-coded 50 на общую серверную policy (default 100) и покрыть границы 5/6/50/51/100/101 тестами.
3. Перейти на invoice-based расчёт без двойного списания подписки и слотов. Старые device billing fields временно поддерживать для совместимости, но не смешивать старые и новые периоды.
4. Для существующих подписок заполнить snapshots из действующего плана; не менять уже оплаченные даты и цены.
5. Backfill активных устройств не списывает деньги задним числом. Следующее списание начинается на следующем расчётном периоде с предварительным quote/invoice.
6. Обеспечить rollback миграции без удаления финансовых записей; откат приложения не должен создавать двойные списания.

## 11. Приёмочные тесты

- Каталог скрывает archived/non-public планы и не раскрывает внутренние поля.
- Trial: успешная первая выдача, повторный отказ, истечение, отсутствие автосписания.
- Устройства: 5 без доплаты; 6-е = 20 ₽/мес.; 100-е допустимо; 101-е отклоняется; revoked device не считается активным.
- Конкурентная регистрация устройств не может превысить 100.
- Quote: точная арифметика, округление, истечение, идемпотентность, смена device count.
- Billing: недостаточный баланс, повторный worker, параллельные workers, invoice uniqueness, ровно одна ledger debit.
- Plan price update не меняет snapshot действующей подписки.
- YooMoney duplicate webhook не зачисляет повторно.
- Admin RBAC, audit, promo caps, archived plans, корректировка с причиной.
- Outbox retry, региональный timeout, duplicate operation, reconciliation.
- Никакой тест не обращается к production VPS, production DB или реальным платёжным реквизитам.

## 12. Этапы реализации

**Этап A — спецификация и ревью:** согласовать каталог, бизнес-правила, схему и API.  
**Этап B — backend foundation:** migration 005, plan catalog, pricing engine, quotes, invoice/ledger, trial.  
**Этап C — recurring billing:** один invoice на период, grace, idempotent worker, outbox.  
**Этап D — account UX/API:** выбор тарифа, trial, quote, checkout, invoices.  
**Этап E — admin UI/API:** RBAC, plan editor, versions, promos, trial and billing settings, audit.  
**Этап F — teams:** invitations, roles, shared billing, member/device aggregation.  
**Этап G — staging:** отдельная БД и тестовый WDTT регион; никакого production до отдельного разрешения.

## 13. Границы этого PR

Этот документ фиксирует проектную спецификацию. Он не применяет SQL-миграции, не меняет текущие тарифы/балансы/подписки, не вызывает YooMoney и не обращается к региональным серверам. Реализация должна идти последующими небольшими PR с тестами. Все PR остаются Draft до отдельного решения пользователя.
