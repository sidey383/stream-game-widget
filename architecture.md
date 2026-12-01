# Архитектура сервиса Twitch Overlay Platform

## Обзор

Публичный SaaS-сервис для стримеров Twitch. Позволяет подключить интерактивные модули (гача, таро и др.), которые реагируют на события канала (channel point rewards, донаты, команды в чате) и отображают анимации в OBS через Browser Source.

**Текущая фаза:** ограниченный круг стримеров, один модуль (Gacha). Архитектура проектируется с прицелом на публичный SaaS с подписками.

**Код:** монорепозиторий `/storage/projects/stream-game-widget` (Go): `identity-service/`, `game-alerts-fetch/` (бинарь `external-trigger`), `openapi/`. Каталог `/storage/projects/game-alerts-fetch` — устаревшая копия External Trigger (без обработчика EventSub), источник истины — монорепозиторий.

---

## Статус реализации

| Компонент | Статус |
|---|---|
| Identity | Реализован: вход через Twitch, JWT (RS256), группы и права, выдача токена Twitch. Нет: Donation Alerts OAuth |
| External Trigger | Частично: биндинги (CRUD), список наград, EventSub-подписки и вебхук, публикация в Kafka. Нет: Donation Alerts, Chat Bot, интеграции с Identity (JWT, токены), биндингов донатов |
| Module Display | Не начат (есть только клиентская часть: External Trigger ждёт от него `GET /event-schema`) |
| Frontend | Не начат |
| RabbitMQ-маршрутизация до WebSocket | Проект (этот документ) |

---

## Сервисы

```
┌─────────────┐     ┌──────────────────┐  Kafka                 ┌───────────────────┐
│   Identity  │◀────│ External Trigger │  module.events.<module>│  Module Display   │
│             │     │                  │───────────────────────▶│                   │
│  Twitch OAuth     │  Twitch EventSub │                        │  Gacha логика     │
│  JWT, группы│     │  Donation Alerts │◀── GET /event-schema ──│  Event Schema API │
│  Токены     │     │  Twitch Chat Bot │                        │  Admin API        │
│  Twitch     │     └──────────────────┘                        └─────────┬─────────┘
└─────────────┘                                                           │ publish
       ▲                                                                  ▼
       │ JWT                                                   ┌─────────────────────┐
       │                                                       │      RabbitMQ       │
   Frontend                                                    │ exchange            │
                                                               │ overlay.events      │
                                                               │ (topic)             │
                                                               └─────────┬───────────┘
                                                                         │ bind по routing key
                                                                         ▼
                                                               ┌─────────────────────┐
                                                               │  WebSocket-серверы  │
                                                               │  (N инстансов)      │──▶ OBS Browser Source
                                                               └─────────────────────┘
```

Два транспорта с разными ролями:

- **Kafka** — External Trigger → логика модуля. Нужны порядок событий одного инстанса модуля и возможность перечитать поток.
- **RabbitMQ** — логика модуля → WebSocket-серверы. Нужна точная маршрутизация события до тех серверов, на которых сейчас подключён оверлей конкретного стримера.

---

## 1. Identity

**Отвечает за:** аутентификацию стримеров, хранение токенов Twitch, группы и права.

**Стек:** Go, PostgreSQL, oapi-codegen (контракт — `openapi/identity-service.yaml`).

### Ключевые решения

- **Единственный способ входа — Twitch OAuth.** Отдельной регистрации и логина по паролю нет: первый вход создаёт профиль и привязку к Twitch в одной транзакции.
- **Пользователь идентифицируется локальным UUID** (`users`); привязка к провайдеру — отдельная таблица `identities`. Второй провайдер не потребует миграции ссылок по платформе.
- **JWT с асимметричной подписью (RS256).** Публичный ключ раздаётся сервисам, они проверяют токен офлайн. Права попадают в клейм `perms`. Access-токен живёт 15 минут, refresh — 30 суток.
- **Права только через группы**, без наследования. Новый пользователь входит в группу `default`. Право — произвольная строка (`identity.admin`, `widgets.manage`).
- **Токены Twitch хранятся зашифрованно** (AES-256-GCM) и обновляются только в Identity. Другие сервисы токены не хранят, а запрашивают. Причина: Twitch инвалидирует старый refresh-токен при каждом обновлении, параллельное обновление из двух сервисов ломает привязку.

### Public API

```
# OAuth (вне версионирования: redirect URL прописан в консоли Twitch)
GET  /auth/twitch?return_to=/dashboard   → redirect на Twitch
GET  /auth/twitch/callback               → redirect на SITE_BASE_URL + return_to
                                           с токенами во фрагменте URL (#access_token=...&refresh_token=...)

# Сессия
POST /api/identity/v1/auth/refresh
POST /api/identity/v1/auth/logout
GET  /api/identity/v1/auth/me

# Администрирование (Bearer + право identity.admin)
GET|POST /api/identity/v1/admin/groups
DELETE   /api/identity/v1/admin/groups/{groupName}
PUT      /api/identity/v1/admin/groups/{groupName}/permissions
GET      /api/identity/v1/admin/users/{userId}/permissions
PUT      /api/identity/v1/admin/users/{userId}/groups

GET /health, GET /metrics
```

### Internal API (`X-Internal-Token`)

```
GET /api-internal/identity/v1/users/{userId}
GET /api-internal/identity/v1/identities/twitch/{twitchUserId}   → пользователь по id Twitch
GET /api-internal/identity/v1/users/{userId}/twitch/token        → действующий access-токен Twitch
                                                                   (409, если Twitch отозвал доступ — нужен повторный вход)
GET|POST /api-internal/identity/v1/groups, DELETE .../groups/{groupName}
PUT /api-internal/identity/v1/groups/{groupName}/permissions
GET /api-internal/identity/v1/users/{userId}/permissions
PUT /api-internal/identity/v1/users/{userId}/groups
```

Admin- и internal-пространства зеркальны (одни схемы, разная авторизация): первого администратора выдают через internal-токен.

### Фоновые задачи

- Уборка просроченных `state` OAuth и refresh-токенов.
- Отдельного «token refresher» нет: токен Twitch обновляется лениво при запросе, за минуту до истечения.

### Не реализовано

Подключение Donation Alerts (OAuth, хранение токена). Пока Identity умеет только провайдер `twitch`; добавление провайдера — правка списка в `domain.Provider` и CHECK-ограничений.

---

## 2. External Trigger

**Отвечает за:** подключение к внешним источникам событий, трансляцию внешних событий во внутренние события модулей, публикацию их в Kafka. Хранит конфигурацию привязок.

**Стек:** Go, MongoDB, huma (HTTP), kappopher (Twitch Helix/EventSub), kafka-go.

### Ключевая идея: биндинги

External Trigger не отправляет в Kafka сырые данные Twitch/DA, а транслирует их во внутренние события, понятные модулям. Стример настраивает **биндинг** — связь источника с целью:

```json
{
  "id": "…",
  "source_type": "twitch_reward",
  "source": {
    "twitch_reward": { "twitch_channel_id": "123456", "twitch_reward_id": "abc123" }
  },
  "target": {
    "module": "gacha",
    "type": "roll",
    "version": 1,
    "module_instance_id": "…",
    "params": { "count": 1 }
  }
}
```

- `source_type`: `twitch_reward` (реализован), `donation_alerts` (модель есть, обработки нет). Заполнено ровно одно поле `source`.
- **Одна награда может иметь несколько биндингов** (разные модули или инстансы). Обработка каждого независима, ошибка одного не прерывает остальные.
- `module_instance_id` — идентификатор экземпляра модуля у стримера. Он же ключ порядка в Kafka и часть маршрута в RabbitMQ. Сервис схемы событий инстансы не знает, поэтому External Trigger это поле не валидирует.

### Валидация биндинга

При создании и изменении External Trigger запрашивает схему у Module Display (`MODULE_BASE_URL` + `/event-schema`) и проверяет:

1. Модуль, тип события и версия существуют.
2. `params` содержит значение для **каждого** параметра, объявленного схемой, с нужным типом и в границах `min`/`max` (сейчас поддержан тип `integer`).

При публикации события дополнительно проверяется, что источник смог заполнить все `required` из `context_params` версии события, иначе событие не публикуется (ошибка в логе).

### Внутреннее событие (Kafka message)

```json
{
  "event_id":           "uuid",
  "module_instance_id": "…",
  "module":             "gacha",
  "type":               "roll",
  "version":            1,
  "params":             { "count": 1 },
  "context": {
    "nickname":     "coolviewer",
    "account":      { "twitch_id": "123456", "twitch_login": "coolviewer" },
    "donation_sum": null,
    "message":      null
  },
  "created_at": "2024-01-01T12:00:00Z"
}
```

**Topic:** `module.events.<module>` (по топику на модуль, создаётся автоматически) · **Key:** `module_instance_id` — порядок событий одного инстанса.

#### Контекстные параметры (`context`)

Каждый источник заполняет те поля, которые способен предоставить; остальные — пустые.

| Параметр | `twitch_reward` | `chat_command` (план) | `donation_alerts` (план) |
|---|:---:|:---:|:---:|
| `nickname` | twitch_login | twitch_login | da_username |
| `account` (верифицированный Twitch) | ✓ | ✓ | — |
| `donation_sum` | — | — | ✓ |
| `message` | если у награды включён ввод текста | аргумент команды | текст доната |

### Источники событий

**Twitch EventSub (webhook) — реализовано**
- Вебхук `POST /twitch/eventsub` (вне версионирования: адрес уходит в Twitch при создании подписки). Подпись HMAC проверяет библиотека; секрет `TWITCH_WEBHOOK_SECRET` обязателен.
- Подписка `channel.channel_points_custom_reward_redemption.add` на `broadcaster_id` (без фильтра по `reward_id`, фильтрация — по биндингам в Mongo).
- Обработка синхронная; повторить неудачное уведомление нельзя (Twitch всё равно получает 2xx), сбой = потерянное событие, логируется как ошибка.
- Другие типы уведомлений игнорируются с предупреждением.

**Donation Alerts — план.** WebSocket-подключение на каждого стримера с DA-аккаунтом. Нужен DA OAuth в Identity и привязка DA-аккаунта к стримеру: сейчас `donation_alerts` не привязан к `streamerId` в модели авторизации.

**Twitch Chat Bot — план.** IRC, парсинг команд, один бот-аккаунт с пулом подключений.

### Public API (`/api/external-trigger/v1`)

```
GET    /streamers/{streamerId}/bindings     → список биндингов стримера
POST   /streamers/{streamerId}/bindings     → создать
PUT    /bindings/{bindingId}                → обновить
DELETE /bindings/{bindingId}
GET    /streamers/{streamerId}/rewards      → награды канала из Twitch API (для UI)
```

`streamerId` — идентификатор канала Twitch (`broadcaster_id`). Авторизация (JWT от Identity, проверка, что `streamerId` принадлежит пользователю) **ещё не подключена**.

### Internal API (`/api-internal/external-trigger/v1`)

```
POST   /subscriptions/{streamerId}          → создать EventSub-подписку
DELETE /subscriptions/{streamerId}
GET    /subscriptions/{streamerId}/status   → { registered }
```

Плюс `GET /health`.

### Конфигурация

`HTTP_HOST`/`HTTP_PORT`, `DATABASE_URI`/`DATABASE_NAME`, `KAFKA_BROKERS`/`KAFKA_GROUP_ID`, `MODULE_BASE_URL`/`MODULE_EVENT_SCHEMA_PATH`, `TWITCH_CLIENT_ID`/`TWITCH_CLIENT_SECRET`/`TWITCH_WEBHOOK_URL`/`TWITCH_WEBHOOK_SECRET`, `LOG_LEVEL`/`LOG_FORMAT`.

---

## 3. Module Display

**Отвечает за:** схему принимаемых событий, бизнес-логику модулей, обработку событий из Kafka, публикацию событий отображения в RabbitMQ, WebSocket-серверы для оверлея, Admin API.

Сервис не начат; ниже — целевой дизайн, под который уже написан клиент в External Trigger.

### Схема принимаемых событий

Публикуется как `GET /event-schema` (без авторизации стримера). Потребители:
- **Фронт** — для построения UI биндинга.
- **External Trigger** — при создании биндинга и при каждой публикации события (валидация `params` и `context_params`).

Версионирование: у типа события несколько версий, биндинг фиксирует конкретную. Каждая версия объявляет `context_params` (`required`) и `params` (тип, `default`, `min`, `max`).

```json
{
  "modules": [
    {
      "id": "gacha",
      "name": "Гача с карточками",
      "events": [
        {
          "type": "roll",
          "versions": [
            {
              "version": 1,
              "display_name": "Крутка",
              "description": "Выдать зрителю случайную карточку",
              "context_params": [
                { "name": "account",      "required": true  },
                { "name": "nickname",     "required": false },
                { "name": "message",      "required": false },
                { "name": "donation_sum", "required": false }
              ],
              "params": [
                { "name": "count", "type": "integer", "default": 1, "min": 1, "max": 10,
                  "description": "Количество карточек за одну крутку" }
              ]
            }
          ]
        }
      ]
    }
  ]
}
```

Совместимость источника и события проверяет External Trigger: если источник не может дать обязательный контекстный параметр (например, `account` для доната), событие отклоняется.

### Kafka Consumer

- Читает топик `module.events.<module>` своего модуля, группа потребителей — на каждый модуль своя.
- Модуль отключён или инстанс не найден — событие пропускается с логом.
- **Retry и DLQ не используются:** потеря отображения события некритична. В будущем возможна ручная повторная отправка через Admin API.

### Модуль Gacha

**Порядок обработки `gacha.roll` (важен):**

```
1. Найти инстанс модуля по module_instance_id → проверить enabled
2. Weighted random → выбрать карточки
3. Сохранить результат в БД (UserCard)                              ← сначала данные
4. Publish в RabbitMQ: exchange overlay.events,
   routing key overlay.gacha.{moduleInstanceId}                     ← потом отображение
```

RabbitMQ используется **только для доставки отображения**. Если ни один оверлей не подключён или публикация не дошла — данные уже сохранены, анимация просто не показана.

### RabbitMQ: маршрутизация событий до WebSocket

**Зачем.** WebSocket-серверов несколько, и OBS стримера может подключиться к любому. Событие должно дойти до тех серверов, где есть подключения этого инстанса модуля, и не нагружать остальные. Redis pub/sub этого не даёт (либо канал на ключ с динамическими подписками без гарантий, либо широковещание на все серверы с фильтрацией на месте). В RabbitMQ маршрут — это binding на брокере.

**Топология:**

| Объект | Параметры |
|---|---|
| Exchange `overlay.events` | `topic`, durable |
| Routing key | `overlay.{module}.{moduleInstanceId}`, например `overlay.gacha.7f3c…` |
| Очередь WS-сервера | одна на инстанс сервера: `overlay.ws.{serverId}`, `exclusive`, `auto-delete`, не durable |
| Свойства очереди | `x-message-ttl` ≈ 30 с, ограниченный `x-max-length` — устаревшая анимация после переподключения не нужна |

**Жизненный цикл binding:**

1. Клиент подключается к WS-серверу, сервер проверяет `overlayToken` и определяет `{module, moduleInstanceId}`.
2. Если на этом сервере для ключа это первое подключение — сервер делает `queue.bind(overlay.ws.{serverId}, overlay.events, overlay.{module}.{moduleInstanceId})`.
3. Сообщения из очереди сервер раздаёт всем локальным клиентам этого ключа.
4. Когда отключился последний клиент ключа — `queue.unbind`. Если у ключа нет ни одного binding, брокер молча отбрасывает сообщение (это штатное поведение, не ошибка).
5. При падении сервера очередь удаляется автоматически вместе с binding'ами.

Несколько OBS на один инстанс (на разных серверах) получат событие все: брокер доставит копию в каждую привязанную очередь.

**Что не меняется.** Публикация без `mandatory` и без подтверждений достаточна: потеря отображения допустима. Kafka между External Trigger и модулем остаётся: порядок и перечитываемость нужны для логики и данных, а не для анимации.

### WebSocket сервер (OBS Overlay)

- URL: `wss://domain/overlay/{module}/{moduleInstanceId}?token={overlayToken}`.
- `overlayToken` — долгоживущий токен, генерируется в Admin API, не истекает; стример перевыпускает вручную.
- Серверов может быть несколько, состояния между ними нет: единственное, что связывает сервер с событиями — его binding'и в RabbitMQ.
- Кнопка «Тест» в настройках оверлея публикует тестовое сообщение в `overlay.events` тем же routing key, минуя Kafka.

### Admin API (для фронта)

```
# Схема событий (публичный endpoint)
GET  /event-schema

# Конфигурация модуля
GET  /modules/gacha/config
PUT  /modules/gacha/config              → { enabled }

# Карточки
GET|POST /modules/gacha/cards
PUT|DELETE /modules/gacha/cards/{id}

# Оверлей
GET  /modules/gacha/overlay-url         → { url, token }
POST /modules/gacha/overlay-url/refresh → перевыпустить токен
POST /modules/gacha/overlay-test        → тестовое событие в RabbitMQ

# Статистика
GET  /modules/gacha/stats
GET  /modules/gacha/inventory/{viewerLogin}

# Загрузка файлов
POST /uploads                           → загрузить изображение, получить url
```

Версионировать пути рекомендуется так же, как в остальных сервисах: `/api/<service>/v1/...`.

---

## 4. Frontend

Единое SPA, три логических раздела:

### Публичный лендинг (`/`)

Описание сервиса, список модулей, тарифы, CTA.

### Админ-панель стримера (`/dashboard`)

- **Аккаунт** — вход через Twitch (`GET /auth/twitch`), статус подписки, привязка Donation Alerts (после реализации).
- **Токены** — после редиректа из Identity забирает `access_token`/`refresh_token` из `location.hash` и сразу очищает его; обновляет через `POST /api/identity/v1/auth/refresh`.
- **Модули** — список доступных модулей, включить/выключить.
- **Настройки Gacha:**
  - Управление карточками (CRUD, загрузка изображений).
  - Настройка биндингов:
    1. Фронт запрашивает схему событий у Module Display (`GET /event-schema`).
    2. Фронт запрашивает награды канала у External Trigger (`GET /streamers/{streamerId}/rewards`).
    3. Стример выбирает: reward → тип события → параметры (все параметры схемы обязательны).
    4. Фронт сохраняет биндинг (`POST /streamers/{streamerId}/bindings`), `module_instance_id` берётся из Module Display.
  - Получение Overlay URL для вставки в OBS.

### Оверлей (`/overlay/{module}/{moduleInstanceId}?token=...`)

- Открывается в OBS как Browser Source, прозрачный фон.
- Подключается к WebSocket Module Display по токену из URL.
- При получении события воспроизводит анимацию.
- Шаблон анимации хранится на фронте; изображения карточек берутся из URL в данных события.

---

## Потоки данных

### Поток 1: Зритель крутит гачу

```
Зритель тратит Channel Point reward в Twitch
  └─► Twitch EventSub webhook → External Trigger (POST /twitch/eventsub)
        ├─ Верификация HMAC подписи
        ├─ Поиск биндингов в MongoDB: (twitch_channel_id, twitch_reward_id)
        ├─ Запрос схемы событий у Module Display, проверка обязательного контекста
        └─ Publish → Kafka (module.events.gacha, key=module_instance_id)
              └─► Module Display (Kafka consumer)
                    ├─ Weighted random → выбор карточки
                    ├─ Сохранить UserCard в БД
                    └─ Publish → RabbitMQ (overlay.events, key overlay.gacha.{moduleInstanceId})
                          └─► очереди тех WS-серверов, у которых есть binding на этот ключ
                                └─► WebSocket → OBS Browser Source
                                      └─ Анимация выдачи карточки
```

### Поток 2: Стример настраивает биндинг

```
Стример открывает настройки Gacha в Dashboard
  ├─► Фронт → Module Display: GET /event-schema
  ├─► Фронт → External Trigger: GET /streamers/{id}/rewards
  │         └─ External Trigger → Twitch API → список наград
  │
  Стример выбирает: reward "1 крутка" → gacha.roll v1 { count: 1 }
  └─► Фронт → External Trigger: POST /streamers/{id}/bindings
              ├─ Валидация target по схеме событий (модуль, версия, params)
              ├─ Сохранение в MongoDB
              └─ (если нет активной EventSub подписки) → Twitch API: создать подписку
```

### Поток 3: Регистрация нового стримера

```
Стример → GET /auth/twitch → Twitch OAuth → GET /auth/twitch/callback
  └─► Identity: создать users + identities + членство в default (одна транзакция),
      сохранить токены Twitch (зашифрованно), выдать JWT
        └─► Redirect на фронт с токенами во фрагменте URL
              └─► Стример включает модуль Gacha
                    └─► Фронт → Module Display: PUT /modules/gacha/config { enabled: true }

Первая настройка биндинга (см. Поток 2)
  └─► External Trigger создаёт EventSub подписку для broadcaster_id стримера
```

### Поток 4: Подключение OBS

```
OBS открывает /overlay/gacha/{moduleInstanceId}?token=...
  └─► WS-сервер проверяет токен
        ├─ первое подключение этого ключа на сервере → queue.bind(…, overlay.gacha.{moduleInstanceId})
        └─ клиент в списке локальных подписчиков ключа
  отключение последнего клиента ключа → queue.unbind
```

---

## Межсервисная коммуникация

| Направление | Транспорт | Тип |
|---|---|---|
| External Trigger → Module Display (события) | Kafka `module.events.<module>` | async |
| Module Display → WebSocket-серверы (отображение) | RabbitMQ `overlay.events` (topic), routing key `overlay.{module}.{instanceId}` | async |
| WebSocket-сервер → OBS | WebSocket | async |
| External Trigger → Module Display (схема событий) | REST `GET /event-schema` | sync |
| External Trigger → Identity (токен Twitch) | REST Internal API | sync (запланировано) |
| Module Display → Identity | REST Internal API | sync |
| Фронт → Identity | REST Public API (OAuth redirect, refresh, me) | sync |
| Фронт → Module Display (схема, конфиг, карточки) | REST Public API + JWT | sync |
| Фронт → External Trigger (биндинги, награды) | REST Public API + JWT | sync |

**Аутентификация:**
- Пользовательские запросы: Bearer JWT от Identity, подпись проверяется публичным ключом офлайн, права — по клейму `perms` (отстаёт до 15 минут).
- Межсервисные: статичный ключ в заголовке `X-Internal-Token`, пространство `/api-internal/*` закрывается на периметре.

---

## Открытые вопросы

1. **Откуда берётся `module_instance_id`.** В External Trigger это непрозрачная строка из биндинга. Нужно решить: создаёт ли инстанс Module Display при включении модуля, один ли инстанс на стримера и модуль, и как фронт получает его для биндинга.

2. **Авторизация External Trigger.** Нет проверки JWT и принадлежности `streamerId` пользователю; `streamerId` равен id канала Twitch, а Identity знает пользователя по UUID (есть `identities/twitch/{twitchUserId}`). Нужно решить, по какому идентификатору ходят API.

3. **Токен Twitch в External Trigger.** Сейчас подписки и список наград работают с учётными данными приложения. Для данных стримера (например, награды канала) потребуется токен пользователя через `GET /api-internal/identity/v1/users/{userId}/twitch/token`.

4. **Donation Alerts.** Нужны OAuth в Identity и привязка аккаунта DA к стримеру; без неё биндинги `donation_alerts` не создать.

5. **Масштаб EventSub.** Twitch лимитирует количество подписок; при росте числа стримеров нужна стратегия управления пулом.

6. **Параметры очередей RabbitMQ.** TTL и лимит длины очереди WS-сервера подобраны ориентировочно (≈30 с); уточнить после первых замеров с OBS.

7. **Ручная повторная отправка события.** Нужен ли UI для повтора последнего события (кроме кнопки «Тест»)?
