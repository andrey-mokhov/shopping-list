# Tasks

## 1. Инициализация репозитория и OpenAPI-контракт

- [ ] 1.1 Инициализировать Go-модуль (`go.mod`), базовую структуру директорий (`api/`, `cmd/server/`, `internal/`, `migrations/`, `web/`), `Makefile` и `.gitignore`.
- [ ] 1.2 Описать полный контракт `api/openapi.yaml` (OpenAPI 3.0.3): healthcheck, auth (`exchange`, `refresh`, `logout`, `me`), lists, members, invites, sharing (`join`), items (с обязательным `name` и опциональными `quantity`, `unit`, `note`) и схемы SSE-событий.
- [ ] 1.3 Настроить генерацию Go-интерфейсов и моделей из `api/openapi.yaml` с помощью `oapi-codegen` (v2, `echo-server` + `strict-server` для `github.com/labstack/echo/v4`) и убедиться, что сгенерированный пакет `internal/api` компилируется.

## 2. Конфигурация, БД (SQLite + PostgreSQL-ready) и миграции

- [ ] 2.1 Реализовать загрузку конфигурации (`internal/config`): `ADDR`, `DATABASE_DRIVER`, `DATABASE_DSN`, `PUBLIC_BASE_URL`, `JWT_SECRET`, `ACCESS_TOKEN_TTL` (`30m`), `REFRESH_TOKEN_TTL` (`4320h` / 180 дней), `QR_INVITE_TTL` (`1h`).
- [ ] 2.2 Подготовить SQL-миграции (`migrations/`) для таблиц `users`, `login_links`, `refresh_sessions`, `shopping_lists`, `list_members`, `list_invites`, `items` с индексами и внешними ключами (`ON DELETE CASCADE` / `RESTRICT`).
- [ ] 2.3 Реализовать подключение к SQLite (`modernc.org/sqlite` с `WAL`, `foreign_keys=ON`, `busy_timeout=5000`), раннер встроенных миграций (`embed.FS`) и слой репозитория (`internal/store`) с интерфейсами и плейсхолдер-адаптером для будущей миграции на PostgreSQL.
- [ ] 2.4 Написать unit/integration тесты для миграций и базовых CRUD-операций репозитория на временной SQLite БД.

## 3. Аутентификация (JWT) и консольный онбординг пользователей

- [ ] 3.1 Реализовать пакет `internal/auth`: генерацию криптостойких токенов и SHA-256 хэшей, выпуск и валидацию JWT `access` (30 минут) и `refresh` (180 суток) с проверкой `typ`, `exp`, `iss`, `sub`, `jti`.
- [ ] 3.2 Реализовать консольные команды (`internal/cli`): `migrate`, `user create --name "<name>" [--invite-ttl 24h]`, `user list`, `user disable <user-id>` с валидацией аргументов и выводом одноразовой ссылки `<PUBLIC_BASE_URL>/auth/exchange#token=<raw_token>`.
- [ ] 3.3 Реализовать HTTP-эндпоинты `/api/v1/auth/exchange`, `/api/v1/auth/refresh` (с атомарной ротацией и отзывом всей `family_id` при повторном использовании), `/api/v1/auth/logout` и `/api/v1/auth/me`.
- [ ] 3.4 Реализовать middleware JWT-аутентификации (`Authorization: Bearer <access_token>`), отклоняющий запросы без токена, с истёкшим access, с refresh-токеном вместо access и для деактивированных пользователей.
- [ ] 3.5 Написать тесты для CLI-онбординга (создание, пустое имя, деактивация, просмотр списка) и JWT-аутентификации (одноразовость ссылки, истечение ссылки, TTL 30m/180d, запрет передачи refresh вместо access, ротация и отзыв семьи, logout).

## 4. Бизнес-логика списков, товаров, совместного доступа по QR и SSE

- [ ] 4.1 Реализовать сервис и HTTP-обработчики списков покупок (`internal/service`, `internal/api`): `GET /lists`, `POST /lists`, `GET /lists/{listId}`, `PATCH /lists/{listId}` (любой участник), `DELETE /lists/{listId}` (только автор), `POST /lists/{listId}/leave` (не автор), `GET /lists/{listId}/members`, `DELETE /lists/{listId}/members/{userId}` (только автор).
- [ ] 4.2 Реализовать сервис и HTTP-обработчики товаров: `POST /lists/{listId}/items` (обязательный `name`, опциональные `quantity`/`unit`/`note` без подстановки значений по умолчанию), `PATCH /lists/{listId}/items/{itemId}` (редактирование полей и переключение `purchased`), `DELETE /lists/{listId}/items/{itemId}` с валидацией и проверкой участия.
- [ ] 4.3 Реализовать QR-приглашения и совместный доступ: `POST /lists/{listId}/invite` (создание/перевыпуск — только автор), `DELETE /lists/{listId}/invite` (отзыв — только автор), `POST /sharing/join` (приём секрета под действующим access-токеном, идемпотентное добавление списка в область видимости).
- [ ] 4.4 Реализовать `internal/realtime` (in-memory SSE Hub с интерфейсом `EventBus`), инкремент `revision` на каждую мутацию, публикацию событий изменений/удаления списка и эндпоинт `GET /lists/{listId}/events` (SSE с heartbeat и закрытием соединений при удалении списка, исключении или деактивации пользователя).
- [ ] 4.5 Написать интеграционные HTTP-тесты на все сценарии прав доступа (равные права участников на переименование и товары, запрет удаления списка, генерации/отзыва QR и исключения участников не-автором, опциональные поля и комментарий товара, идемпотентный `join`, доставка SSE-событий между двумя клиентами).

## 5. Фронтенд (React + TypeScript + Vite + Tailwind) и PWA

- [ ] 5.1 Инициализировать проект в `web/` (Vite + React + TypeScript + Tailwind CSS) и настроить генерацию OpenAPI-типов (`openapi-typescript`) из `api/openapi.yaml`.
- [ ] 5.2 Настроить PWA (`vite-plugin-pwa`): Web App Manifest, иконки приложения, Service Worker с прекэшированием статики и корректной обработкой обновлений.
- [ ] 5.3 Реализовать API-клиент, менеджер аутентификации (экран `/auth/exchange` для чтения `#token=...`, очистка URL, хранение сессии, прозрачный auto-refresh по `401` с очередью запросов и `logout`) и клиентский кэш снимков списков/товаров в `IndexedDB`.
- [ ] 5.4 Реализовать SSE-клиент на базе `fetch` + `ReadableStream` с заголовком `Authorization: Bearer <access_token>`, переподключением с backoff, авто-refresh токена и ресинхронизацией по `revision` (включая обработку события `list.deleted`).
- [ ] 5.5 Реализовать основные экраны и UX (mobile-first + desktop): список всех доступных списков (создание, индикатор «автор/участник», счётчики товаров), экран списка покупок (быстрое добавление только по названию + раскрываемые опциональные поля количества, единицы измерения и комментария; чекбоксы «куплено»; редактирование и удаление товара; переименование списка; удаление для автора; выход для участника), а также баннер статуса сети и офлайн-просмотр из кэша.
- [ ] 5.6 Реализовать компонент генерации QR-кода (`qrcode`) в диалоге приглашения (доступен только автору, с копированием ссылки, перевыпуском и отзывом) и экран/компонент сканирования QR-кодов (`BarcodeDetector` + fallback на `jsQR` + ручной ввод ссылки/секрета), а также обработку перехода по ссылке `/join#secret=...`.

## 6. Интеграция, деплой и сквозная приёмка

- [ ] 6.1 Подготовить конфигурацию `nginx` (`deploy/nginx.conf` — раздача `web/dist` с SPA-fallback, заголовками PWA/`Permissions-Policy: camera=(self)` и проксированием `/api/` с отключённой буферизацией для SSE), `Dockerfile` для Go API, `web/Dockerfile` (сборка Vite + nginx), `docker-compose.yml` и `README.md` с инструкциями запуска (`user create`, `serve`, тесты).
- [ ] 6.2 Добавить unit/component тесты фронтенда (Vitest + Testing Library) на auth auto-refresh, добавление/отметку товаров (включая опциональные поля и комментарий), видимость QR-кнопки только для автора и кэш/SSE-обновление.
- [ ] 6.3 Пройти сквозную проверку (E2E smoke): создать 2 пользователей через CLI, войти по ссылке, создать список, добавить товары с разными наборами опциональных полей и комментариев, открыть доступ по QR, проверить real-time SSE-синхронизацию между двумя сессиями, проверить запреты для не-автора (удаление списка и генерация QR), проверить сборку PWA.
- [ ] 6.4 Провести финальную сверку реализации со всеми требованиями OpenSpec (`openspec validate --strict` и проверка критериев приёмки) перед архивацией change.
