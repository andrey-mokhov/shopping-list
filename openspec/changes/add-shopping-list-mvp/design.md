# Design

## Context

Проект `shopping-list` создаётся с нуля как монорепозиторий, содержащий OpenAPI-контракт, бэкенд на Go (API-сервер + консольные утилиты управления пользователями) и фронтенд-приложение на React + TypeScript с поддержкой PWA и QR-кодов.

Ключевые ограничения и вводные:
- Регистрация пользователей на текущем этапе выполняется только через консольную команду сервера, которая генерирует одноразовую ссылку для входа.
- Переход по одноразовой ссылке обменивает её на пару JWT (`access` — 30 минут, `refresh` — 6 месяцев / 180 суток). Все остальные запросы к API авторизуются только по JWT `access` токену.
- СУБД на первом этапе — SQLite, но слой хранения должен позволять перейти на PostgreSQL без переписывания бизнес-логики.
- Совместный доступ работает через секрет / QR-код: генерировать, перевыпускать и отзывать QR-приглашение может **только автор** списка; при сканировании QR-кода клиент с действующим JWT `access` токеном передаёт секрет на API и добавляет список в свою область видимости; все участники имеют равные права на просмотр, переименование и работу с товарами (название обязательно; количество, единица измерения и комментарий опциональны), но удалять список, приглашать и исключать участников может только автор.
- Клиент работает в модели online + кэш последнего состояния + real-time обновления через SSE + установка в режиме PWA.

## Goals / Non-Goals

**Goals:**
- Единый источник правды для HTTP-протокола — спецификация `api/openapi.yaml` (OpenAPI 3.0.3), из которой генерируются Go-интерфейсы/модели и TypeScript-типы клиента.
- Чистое разделение слоёв на бэкенде (HTTP/API, Auth, Service, Realtime Hub, Store/Repository) с диалектно-совместимыми SQL-миграциями для SQLite и PostgreSQL.
- Безопасная схема аутентификации: хранение только хэшей одноразовых ссылок, QR-секретов и refresh-сессий; ротация refresh-токенов с обнаружением повторного использования; строгая изоляция `typ: "access"` от `typ: "refresh"`.
- Надёжная SSE-синхронизация с передачей JWT `access` в заголовке `Authorization: Bearer` (без утечки токена в query string и access-логи).
- Удобный mobile-first PWA-интерфейс с быстрым добавлением товаров (достаточно ввести только название), опциональными полями (количество, единица измерения, комментарий), встроенным QR-сканером и генератором QR-кодов.

**Non-Goals:**
- Публичная регистрация, пароли, сброс паролей, отправка email/SMS и внешние OAuth-провайдеры.
- Полноценный offline-first с очередью мутаций и CRDT/разрешением конфликтов редактирования без сети.
- Кластерная горизонтальная балансировка SSE на этапе MVP (интерфейс шины событий будет готов к выносу в Redis Pub/Sub или PostgreSQL `LISTEN/NOTIFY`, но стартовая реализация — in-memory).
- Сложные роли внутри списка (read-only/guest), категории, цены, бюджеты, импорт/экспорт.

## Decisions

### 1. Структура репозитория

```
.
├── api/
│   └── openapi.yaml              # OpenAPI 3.0.3 контракт (REST + схемы SSE-событий)
├── cmd/
│   └── server/
│       └── main.go               # CLI: serve | migrate | user create | user list | user disable
├── deploy/
│   └── nginx.conf                # Раздача web/dist (PWA + SPA fallback + CSP) и proxy /api/ + SSE
├── internal/
│   ├── api/                      # Сгенерированный код (oapi-codegen echo-server + strict-server) & middleware
│   ├── auth/                     # JWT (access 30m / refresh 180d), ротация, хэширование секретов
│   ├── cli/                      # Реализация консольных команд (user create/list/disable, migrate)
│   ├── config/                   # Конфигурация из env/флагов
│   ├── domain/                   # Доменные модели и типизированные ошибки
│   ├── realtime/                 # SSE Hub (интерфейс EventBus + in-memory реализация)
│   ├── service/                  # Бизнес-логика: списки, товары, права доступа, sharing
│   └── store/                    # Репозиторий (database/sql + SQLite + миграции)
├── migrations/                   # SQL-миграции (встроены через embed.FS)
├── web/                          # React + TypeScript + Vite + Tailwind + PWA
│   ├── public/                   # Иконки PWA, manifest-ресурсы
│   └── src/
│       ├── api/                  # Сгенерированные OpenAPI-типы + fetch-клиент с auto-refresh + SSE-клиент
│       ├── components/           # UI-компоненты (QR-генератор, QR-сканер, карточки товаров, диалоги)
│       ├── pages/                # Экраны (Обмен ссылки входа, Списки, Детали списка, Присоединение по QR)
│       ├── store/                # Состояние, кэш (IndexedDB/localStorage), auth-менеджер
│       └── pwa/                  # Регистрация Service Worker, индикатор сети
├── openspec/                     # Спецификации OpenSpec
├── Makefile
├── Dockerfile                    # Go API-сервер: этап dev (reflex + Delve) и продакшен-этап
├── compose.dev.yaml              # Локальный запуск и отладка API (Postman, IDE)
├── reflex.conf                   # Автопересборка и перезапуск API в локальном контейнере
├── web/Dockerfile                # Multi-stage сборка web/dist + nginx с deploy/nginx.conf
└── docker-compose.yml            # Совместный запуск api (Go) + web (nginx)
```

**Обоснование:** компактный, идиоматичный Go-layout (`cmd/` + `internal/`) и изолированный фронтенд в `web/` позволяют вести единый OpenAPI-контракт в `api/openapi.yaml`. Статика фронтенда и обратное проксирование API/SSE полностью вынесены в `nginx` (`deploy/nginx.conf`), оставляя Go-серверу чистую ответственность за API.

### 2. OpenAPI-first (`api/openapi.yaml`) и HTTP-роутер Echo

- **Выбор:** OpenAPI **3.0.3** (вместо 3.1) для максимальной совместимости с `oapi-codegen/v2` (Go), `openapi-typescript` (TS) и инструментами валидации.
- **HTTP-роутер Go:** `github.com/labstack/echo/v4` (вместо `chi`) с кодогенерацией `oapi-codegen/v2` в режиме `echo-server` + `strict-server` (`StrictServerInterface`). Это даёт строгую типизацию запросов/ответов на этапе компиляции, автоматическую регистрацию маршрутов в Echo и удобные middleware (`RequestID`, `Recover`, `CORS`, структурированное логирование `log/slog`, JWT-аутентификация).
- **Генерация TypeScript:** `openapi-typescript` генерирует `web/src/api/schema.d.ts` напрямую из `api/openapi.yaml`.
- **Альтернатива:** писать типы и маршруты вручную — отклонена из-за риска рассинхронизации контракта.

### 3. Хранилище данных: SQLite сейчас с готовностью к PostgreSQL

- **Драйвер:** `modernc.org/sqlite` (pure Go, не требует CGO, упрощает сборку на macOS/Linux и в Docker) через стандартный `database/sql`.
- **Настройки SQLite при открытии:** `PRAGMA foreign_keys = ON; PRAGMA journal_mode = WAL; PRAGMA busy_timeout = 5000;`.
- **Совместимость с PostgreSQL:**
  - Первичные ключи — UUIDv7 (`github.com/google/uuid`), хранятся как `TEXT` в SQLite и совместимы с `UUID`/`TEXT` в PostgreSQL.
  - Временные метки — строго в UTC (`TIMESTAMP`), сериализация в API — RFC 3339.
  - Монотонная ревизия списка (`revision BIGINT NOT NULL DEFAULT 1`) инкрементируется атомарно внутри транзакции при каждом изменении списка, товаров или участников.
  - Используется стандартный SQL без SQLite-специфичных расширений (в частности, `INSERT ... RETURNING` и `ON CONFLICT (...) DO ...`, поддерживаемые и SQLite >= 3.35, и PostgreSQL).
  - Весь доступ к данным инкапсулирован за интерфейсами `internal/store`. В SQL-запросах для SQLite используется плейсхолдер-адаптер (`?` ↔ `$1`), либо драйвер-специфичный диалект в одном месте.
- **Миграции:** встроенные SQL-файлы в `migrations/` (`embed.FS`) с таблицей `schema_migrations`, применяются автоматически при старте `serve` и явно командой `migrate`.

### 4. Консольный онбординг и JWT-аутентификация

- **Консольные команды (`cmd/server`):**
  - `serve` — запуск HTTP API (и опциональной раздачи статики `web/dist`).
  - `migrate` — применение миграций БД.
  - `user create --name "<имя>" [--invite-ttl 24h]` — создание пользователя в БД, генерация 32-байтного криптостойкого токена (`crypto/rand`, base64url), сохранение `SHA-256(token)` в `login_links` с `expires_at`, вывод ссылки вида `<PUBLIC_BASE_URL>/auth/exchange#token=<raw_token>`.
    - Использование URL fragment (`#token=...`) гарантирует, что одноразовый токен не попадёт в HTTP-логи прокси/сервера и заголовок `Referer`. После обмена клиент немедленно очищает URL через `history.replaceState`.
  - `user list` — вывод списка пользователей (ID, имя, статус, дата создания).
  - `user disable <user-id>` — пометка `disabled_at`, отзыв всех неиспользованных `login_links` и `refresh_sessions` пользователя, закрытие его активных SSE-соединений.
- **JWT-токены:**
  - Подпись: `HS256` (из секрета `JWT_SECRET`, минимум 32 байта; или опционально Ed25519).
  - `access_token`: TTL = **30 минут** (`30m`), claims: `sub` (user UUID), `typ: "access"`, `jti`, `iat`, `exp`, `iss: "shopping-list"`.
  - `refresh_token`: TTL = **180 суток** (`180 * 24h`, 6 месяцев), claims: `sub`, `typ: "refresh"`, `jti`, `fam` (family ID), `iat`, `exp`, `iss`.
  - В `refresh_sessions` хранится `jti`, `user_id`, `family_id`, `token_hash` (`SHA-256`), `expires_at`, `used_at`, `revoked_at`.
  - При `POST /api/v1/auth/refresh`:
    1. Проверяется подпись JWT, `typ == "refresh"`, срок действия и активность пользователя (`disabled_at IS NULL`).
    2. В транзакции ищется `refresh_sessions` по `jti`.
    3. Если запись уже помечена `used_at IS NOT NULL` (повторное использование ротированного токена) — вся `family_id` немедленно отзывается (`revoked_at = now`), возвращается `401 Unauthorized`.
    4. Иначе старая запись помечается `used_at = now`, создаётся новая запись в той же `family_id`, возвращается новая пара `access` (30m) + `refresh` (180d).
  - Middleware авторизации проверяет заголовок `Authorization: Bearer <token>`, подпись, `typ == "access"`, `exp` и существование/активность пользователя (для мгновенной блокировки деактивированных пользователей).
- **Альтернатива:** stateless JWT без хранения refresh-сессий — отклонена, так как лишает возможности отзывать сессии при `logout`, `user disable` и обнаруживать кражу refresh-токена.

### 5. Модель прав доступа и совместный доступ по QR-коду

- **Матрица прав:**
  | Действие | Автор (`owner`) | Участник (`member`) | Чужой пользователь |
  |---|---|---|---|
  | Просмотр списка и товаров | Да | Да | Нет (`403`/`404`) |
  | Переименование списка | Да | Да | Нет |
  | Добавление / правка / пометка «куплено» / удаление товара | Да | Да | Нет |
  | Генерация / перевыпуск / отзыв QR-приглашения | **Да** | **Нет (`403`)** | Нет |
  | Исключение участника из списка | **Да** | **Нет (`403`)** | Нет |
  | Удаление списка | **Да** | **Нет (`403`)** | Нет |
  | Самостоятельный выход из списка | Нет (`400`/`409`) | Да | Нет |

- **QR-приглашения:**
  - Для одного списка одновременно действует не более одного активного секрета приглашения (`list_invites`).
  - Автор вызывает `POST /api/v1/lists/{listId}/invite` (создаёт или перевыпускает секрет, немедленно отзывая предыдущий) или `DELETE /api/v1/lists/{listId}/invite` (отзывает текущий).
  - Генерируется 32-байтный случайный секрет (base64url); в БД хранится `SHA-256(secret)`, `created_by`, `created_at`, `expires_at` (по умолчанию `now + QR_INVITE_TTL`, где `QR_INVITE_TTL=1h`), `revoked_at`.
  - Формируется ссылка `<PUBLIC_BASE_URL>/join#secret=<raw_secret>`, которая кодируется в QR-код на клиенте.
  - При открытии ссылки `/join#secret=...` или сканировании QR-кода камерой клиент (убедившись в наличии валидного `access_token`) отправляет `POST /api/v1/sharing/join` с `{ "secret": "<raw_secret>" }`.
  - Сервер проверяет хэш, срок действия и `revoked_at IS NULL`, и в транзакции идемпотентно добавляет пользователя в `list_members` (если он уже автор или участник — просто возвращает список со статусом `200 OK`).

### 5.1. Конфигурация `nginx` (статика PWA + обратный прокси для API и SSE)

- `deploy/nginx.conf` обслуживает единую точку входа (same-origin для фронтенда и API, что устраняет сложности CORS в production и важно для камеры/QR и PWA Service Worker):
  - `location /api/` → `proxy_pass http://api:8080;` с `proxy_http_version 1.1`, `proxy_set_header Connection ""`, `proxy_set_header Authorization $http_authorization`.
  - Для SSE-эндпоинтов (`location ~ ^/api/v1/lists/[^/]+/events$`): дополнительно задаются `proxy_buffering off`, `proxy_cache off`, `chunked_transfer_encoding off`, `proxy_read_timeout 1h`, чтобы события доставлялись мгновенно без буферизации.
  - `location = /sw.js` и `location = /manifest.webmanifest`: `Cache-Control: no-cache` для своевременного обновления Service Worker и манифеста.
  - `location /assets/`: долгосрочное кэширование `Cache-Control: public, max-age=31536000, immutable`.
  - `location /`: раздача `web/dist` с SPA-fallback `try_files $uri $uri/ /index.html` и заголовками безопасности (`X-Content-Type-Options`, `Referrer-Policy`, `Permissions-Policy: camera=(self)` для работы QR-сканера).

### 5.2. Локальный запуск и отладка API в Docker

- `Dockerfile` для Go API — многоэтапный: продакшен-этап собирает статический бинарник для `docker-compose.yml`; этап `dev` содержит только инструментарий (Go, `reflex`, Delve). Исходники в образ не копируются, а подключаются томом — только нужные серверу `go.mod`, `go.sum`, `cmd/`, `internal/` и `migrations/`, чтобы `reflex` не следил за остальным деревом (в частности, за `web/`).
- `compose.dev.yaml` поднимает только сервис `api` из этапа `dev`: порт `8080` публикуется для запросов из Postman или браузера (`http://localhost:8080/api/v1/...`), порт `2345` — для Delve; база SQLite и кэши Go (`GOMODCACHE`, `GOCACHE`) лежат в именованных томах, чтобы пересборка оставалась быстрой; конфигурация (`JWT_SECRET`, `PUBLIC_BASE_URL` и др.) — в `.env`, шаблон `.env.example` коммитится.
- Изменения в исходниках отслеживает `reflex` (`reflex.conf`, режим `-s`): он пересобирает сервер без оптимизаций (`-gcflags="all=-N -l"`) и перезапускает его под Delve в headless-режиме (`--headless=:2345 --accept-multiclient --continue`). Приложение работает и без подключённого отладчика; после каждой автопересборки сессия отладчика завершается, и IDE нужно подключиться заново.
- Изменение `api/openapi.yaml` само по себе пересборку не вызывает: сначала выполняется `make generate-go` — сервер пересоберётся после обновления `internal/api/api.gen.go`.
- Консольные команды выполняются в том же образе: `docker compose -f compose.dev.yaml run --rm api user create --name "<имя>"`. Пока фронтенда нет, ссылка входа не открывается в браузере: токен из её фрагмента (`#token=`) передаётся в `POST /api/v1/auth/exchange` из Postman.
- `nginx` и HTTPS в локальной конфигурации пока не нужны. Они понадобятся на этапе проверки фронтенда на устройстве: камера и Service Worker требуют защищённого контекста, поэтому для QR-сканера и установки PWA на телефоне потребуется `nginx` с локальным сертификатом (например, `mkcert`).
- **Риск — события файловой системы через том.** `reflex` узнаёт об изменениях от inotify и не умеет опрашивать файлы, а на Docker Desktop для macOS правки, сделанные на хосте, могут не доходить до контейнера. При реализации задачи 3.7 это проверяется на реальном изменении файла; если события не приходят, `reflex` запускается на хосте и перезапускает контейнер (`docker compose -f compose.dev.yaml restart api`).

### 6. Real-time синхронизация (SSE) и PWA-кэширование

- **Транспорт SSE с JWT-авторизацией:**
  - Нативный браузерный `EventSource` не позволяет задавать заголовок `Authorization`. Чтобы строго соблюсти требование «взаимодействие только по JWT access-токену» и не передавать токен в query string, клиент использует `fetch()` с заголовками `Authorization: Bearer <access_token>` и `Accept: text/event-stream`, читая поток через `ReadableStream` и SSE-парсер (с поддержкой `id`, `event`, `data`, heartbeat-комментариев `: ping` каждые 20 секунд и автоматическим переподключением с exponential backoff + авто-refresh при `401`).
  - На сервере эндпоинт `GET /api/v1/lists/{listId}/events` проверяет участие пользователя в списке, регистрирует подписчика в `realtime.Hub` (индексируемого по `listID` и `userID`), отправляет начальное событие синхронизации/ревизии и вещает последующие события из того же `listID`. При удалении списка или исключении/деактивации участника соответствующие SSE-соединения получают финальное событие или немедленно закрываются.
- **Консистентность кэша и ревизий:**
  - Каждое SSE-событие содержит `revision` списка. Клиент применяет событие только если `event.revision > local.revision`, а при обнаружении пропуска ревизий (`event.revision > local.revision + 1`) или при каждом переподключении выполняет `GET /api/v1/lists/{listId}` и обновляет локальный кэш.
- **Клиентский кэш и PWA:**
  - `vite-plugin-pwa` (Workbox `generateSW`) прекэширует app shell и статику; API-запросы не кэшируются Service Worker'ом (всегда идут в сеть при наличии связи).
  - Снимки списков и товаров сохраняются в `IndexedDB` (через лёгкую обёртку поверх `idb` или нативный IndexedDB). При старте без сети UI показывает баннер «Офлайн — режим просмотра» и отображает последний кэш, временно блокируя кнопки мутаций.

### 7. Фронтенд (React + TS + Vite + Tailwind) и работа с QR

- **Стек:** React 19, TypeScript, Vite, Tailwind CSS v4, `vite-plugin-pwa`.
- **Генерация QR:** `qrcode` (отрисовка в `<canvas>` с высоким контрастом и уровнем коррекции ошибок `M` для надёжного сканирования с экрана телефона).
- **Сканирование QR:**
  - В компоненте сканера проверяется наличие нативного `window.BarcodeDetector` (поддерживается в Chrome/Android/macOS); при его отсутствии (например, iOS Safari, Firefox) автоматически используется `jsQR` поверх кадров `<video>` в `<canvas>`.
  - Камера запускается через `navigator.mediaDevices.getUserMedia({ video: { facingMode: 'environment' } })` (основная камера на смартфонах).
  - Предусмотрен fallback: кнопка переключения камеры, вставка ссылки приглашения из буфера обмена и ручной ввод секрета/ссылки (на случай отсутствия камеры или отказа в разрешении).

## Data Model

```sql
-- Пользователи (создаются через CLI)
users (
  id          TEXT PRIMARY KEY,          -- UUIDv7
  name        TEXT NOT NULL,
  created_at  TIMESTAMP NOT NULL,
  disabled_at TIMESTAMP NULL
)

-- Одноразовые ссылки входа (создаются через CLI)
login_links (
  id          TEXT PRIMARY KEY,          -- UUIDv7
  user_id     TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  token_hash  TEXT NOT NULL UNIQUE,      -- hex(SHA-256(raw_token))
  expires_at  TIMESTAMP NOT NULL,
  used_at     TIMESTAMP NULL,
  created_at  TIMESTAMP NOT NULL
)

-- Активные и отозванные refresh-сессии
refresh_sessions (
  jti         TEXT PRIMARY KEY,          -- UUIDv7 (совпадает с claim jti)
  family_id   TEXT NOT NULL,             -- UUIDv7 (цепочка ротации)
  user_id     TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  token_hash  TEXT NOT NULL,             -- hex(SHA-256(refresh_jwt))
  expires_at  TIMESTAMP NOT NULL,
  used_at     TIMESTAMP NULL,
  revoked_at  TIMESTAMP NULL,
  created_at  TIMESTAMP NOT NULL
)

-- Списки покупок
shopping_lists (
  id          TEXT PRIMARY KEY,          -- UUIDv7
  owner_id    TEXT NOT NULL REFERENCES users(id) ON DELETE RESTRICT,
  name        TEXT NOT NULL,
  revision    BIGINT NOT NULL DEFAULT 1,
  created_at  TIMESTAMP NOT NULL,
  updated_at  TIMESTAMP NOT NULL
)

-- Участники списка (автор также присутствует с role = 'owner')
list_members (
  list_id     TEXT NOT NULL REFERENCES shopping_lists(id) ON DELETE CASCADE,
  user_id     TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  role        TEXT NOT NULL,             -- 'owner' | 'member'
  joined_at   TIMESTAMP NOT NULL,
  PRIMARY KEY (list_id, user_id)
)

-- Секреты QR-приглашений (не более одного активного на список)
list_invites (
  id          TEXT PRIMARY KEY,          -- UUIDv7
  list_id     TEXT NOT NULL REFERENCES shopping_lists(id) ON DELETE CASCADE,
  secret_hash TEXT NOT NULL UNIQUE,      -- hex(SHA-256(raw_secret))
  created_by  TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  expires_at  TIMESTAMP NOT NULL,
  revoked_at  TIMESTAMP NULL,
  created_at  TIMESTAMP NOT NULL
)

-- Товары в списке покупок
items (
  id          TEXT PRIMARY KEY,          -- UUIDv7
  list_id     TEXT NOT NULL REFERENCES shopping_lists(id) ON DELETE CASCADE,
  name        TEXT NOT NULL,             -- 1..200 символов (обязательно)
  quantity    REAL NULL,                 -- > 0 (опционально)
  unit        TEXT NULL,                 -- 1..20 символов (опционально)
  note        TEXT NULL,                 -- до 500 символов (опционально, комментарий)
  purchased   BOOLEAN NOT NULL DEFAULT FALSE,
  created_at  TIMESTAMP NOT NULL,
  updated_at  TIMESTAMP NOT NULL
)
```

## API Contract Overview

`GET /healthz` обслуживается в корне сервера и наружу через `nginx` не проксируется — он нужен для healthcheck контейнера `api`. Остальные маршруты находятся под префиксом `/api/v1`, который объявлен в `servers` каждого path item спецификации. `oapi-codegen` не учитывает `servers`, поэтому при старте маршруты монтирует `api.Mount` (`internal/api/mount.go`): префикс каждой операции берётся из встроенной спецификации по правилам OpenAPI (servers операции → path item → корень). Все маршруты, кроме `/healthz`, `/api/v1/auth/exchange` и `/api/v1/auth/refresh`, требуют `Authorization: Bearer <access_token>`.

| Метод и путь | Назначение | Доступ |
|---|---|---|
| `GET /healthz` | Проверка живости сервера | Публичный |
| `POST /api/v1/auth/exchange` | Обмен одноразового CLI-токена на `access` (30m) + `refresh` (180d) | Публичный (по одноразовому токену) |
| `POST /api/v1/auth/refresh` | Ротация `refresh` и выдача новой пары JWT | Публичный (по `refresh` JWT) |
| `POST /api/v1/auth/logout` | Отзыв текущего `refresh` токена | По `access` (или валидному `refresh`) |
| `GET /api/v1/auth/me` | Профиль текущего пользователя | `access` |
| `GET /api/v1/lists` | Перечень списков в области видимости пользователя | `access` |
| `POST /api/v1/lists` | Создать новый список покупок | `access` |
| `GET /api/v1/lists/{listId}` | Получить список, его товары, участников и `revision` | Участник |
| `PATCH /api/v1/lists/{listId}` | Переименовать список | Участник |
| `DELETE /api/v1/lists/{listId}` | Удалить список | **Только автор** |
| `POST /api/v1/lists/{listId}/leave` | Покинуть список | Участник (не автор) |
| `GET /api/v1/lists/{listId}/members` | Перечень участников списка | Участник |
| `DELETE /api/v1/lists/{listId}/members/{userId}` | Исключить участника из списка | **Только автор** |
| `POST /api/v1/lists/{listId}/invite` | Сгенерировать или перевыпустить секрет и ссылку для QR | **Только автор** |
| `DELETE /api/v1/lists/{listId}/invite` | Отозвать активный секрет приглашения | **Только автор** |
| `POST /api/v1/sharing/join` | Добавить список в область видимости по секрету из QR | `access` |
| `POST /api/v1/lists/{listId}/items` | Добавить товар (`name` обяз., `quantity`/`unit`/`note` опц.) | Участник |
| `PATCH /api/v1/lists/{listId}/items/{itemId}` | Обновить поля товара и/или флаг `purchased` | Участник |
| `DELETE /api/v1/lists/{listId}/items/{itemId}` | Удалить товар | Участник |
| `GET /api/v1/lists/{listId}/events` | SSE-поток событий списка (`text/event-stream`) | Участник (`access`) |

## Risks / Trade-offs

- **Хранение JWT в браузере (PWA):** Для сохранения сессии в установленном PWA токены хранятся в клиентском хранилище origin (`localStorage`), что требует строгой защиты от XSS (без `dangerouslySetInnerHTML`, строгий Content-Security-Policy, экранирование пользовательского текста и комментариев). *Компромисс:* принято для простоты MVP и совместимости с cross-origin dev-средой; при переходе на единый production-домен refresh-токен можно перенести в `HttpOnly; Secure; SameSite=Lax` cookie.
- **In-memory SSE Hub:** Работает в одном экземпляре Go-процесса. При масштабировании на несколько реплик потребуется реализация интерфейса `EventBus` поверх PostgreSQL `LISTEN/NOTIFY` или Redis Pub/Sub. *Компромисс:* для MVP и малых команд достаточно одного инстанса; интерфейс изолирован в `internal/realtime`.
- **Потеря `access`/`refresh` при очистке данных браузера:** Пользователю понадобится новая одноразовая ссылка от администратора (CLI). *Компромисс:* осознанное следствие закрытой модели без паролей на текущем этапе.
- **SQLite при конкурентной записи:** Включение `WAL` и `busy_timeout = 5000`, а также короткие транзакции исключают ошибки `SQLITE_BUSY` для целевой нагрузки.
- **Совместимость `BarcodeDetector` на iOS Safari:** Покрывается автоматическим фоллбэком на `jsQR` + ручным вводом ссылки/секрета.

## Migration Plan

Для перехода с SQLite на PostgreSQL в будущем:
1. Добавить драйвер `pgx/stdlib` и конфигурацию `DATABASE_DRIVER=postgres|sqlite` + `DATABASE_DSN`.
2. Разделить (при необходимости) диалектные миграции в `migrations/sqlite/` и `migrations/postgres/` (исходная схема уже использует стандартные типы `TEXT`, `BIGINT`, `REAL`, `BOOLEAN`, `TIMESTAMP` и стандартные `INSERT ... RETURNING` / `ON CONFLICT`).
3. Реализовать преобразование плейсхолдеров (`?` → `$1..$N`) в обёртке `store.DB` или перейти на `sqlc` с двумя целями генерации.
4. Существующие доменные модели, `service` и `api` останутся без изменений.

## Open Questions

<!-- Все ключевые развилки зафиксированы:
- Срок действия QR-приглашения по умолчанию: 1 час (конфигурируется через QR_INVITE_TTL).
- Раздача фронтенда и проксирование API/SSE: через nginx (deploy/nginx.conf + docker-compose.yml).
- Go HTTP-роутер: Echo v4 (github.com/labstack/echo/v4).
-->

