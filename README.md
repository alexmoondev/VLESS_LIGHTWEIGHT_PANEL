# VLESS Lightweight Panel

Легковесная панель управления **Xray**-сервером с фокусом на **Standalone**-режим:
нода разворачивается на том же сервере, где работает панель. Поддержка
multi-node (как в Marzban / Remnawave) закладывается на будущее.

## Стек

| Слой     | Технология                                              |
|----------|----------------------------------------------------------|
| Бэкенд   | Go 1.27, `gopsutil` (метрики), bcrypt (пароли), HMAC-сессии |
| Фронтенд | TypeScript + Vite, без UI-фреймворков, рукописный CSS    |
| UI       | Тёмная тема, оранжевый градиент, шрифт Montserrat (встроен в бандл), i18n **RU/EN** |
| Доставка | Фронтенд встраивается в Go-бинарник (`go:embed`) — в итоге один исполняемый файл |

## Возможности (сейчас — основа front-end + бэкенд)

- Форма авторизации администратора (cookie-сессии, HttpOnly).
- Дашборд: CPU, ОЗУ, swap, сетевой ввод/вывод — карточки с прогресс-барами
  и графиками (canvas), обновление каждые 2 секунды.
- Разделы: **Ноды** (пока только локальная Standalone-нода), **Входящие**,
  **Клиенты**, **Настройки** — включая смену логина/пароля администратора
  прямо из панели (с проверкой текущего пароля, сохранением в config.json
  и перевыпуском сессии).

## Структура проекта

```text
VLESS_LIGHTWEIGHT_PANEL/
├── backend/                 Go-бэкенд
│   ├── cmd/server/          точка входа
│   ├── internal/
│   │   ├── config/          config.json + переменные PLP_*
│   │   ├── auth/            логин, HMAC-сессии, middleware
│   │   ├── stats/           сборщик CPU/RAM/swap/network
│   │   └── server/          маршруты API + SPA
│   └── web/dist/            сюда Vite кладёт собранный фронтенд (embed)
├── frontend/                TypeScript (Vite)
│   └── src/                 роутер, i18n, страницы, стили
├── config.example.json      пример конфигурации
└── README.md
```

## API

| Метод | Путь                | Описание                          |
|-------|---------------------|-----------------------------------|
| POST  | `/api/auth/login`   | Вход (устанавливает сессионную cookie) |
| POST  | `/api/auth/logout`  | Выход                             |
| GET   | `/api/auth/me`      | Текущий пользователь              |
| POST  | `/api/auth/credentials` | Смена логина/пароля админа    |
| GET   | `/api/stats/system` | CPU/RAM/swap/сеть + история точек |
| GET   | `/api/nodes`        | Ноды (Standalone: локальная)      |
| GET   | `/api/inbounds`     | Inbound'ы (заглушка)              |
| GET   | `/api/clients`      | Клиенты (заглушка)                |
| GET   | `/api/settings`     | Настройки панели (просмотр)       |
| GET   | `/api/health`       | Healthcheck (без авторизации)     |

## Запуск

Требования: Go 1.21+, Node.js LTS.

### Разработка (два терминала)

```bash
# терминал 1 — бэкенд (API на :8080)
cd backend && go run ./cmd/server

# терминал 2 — фронтенд (Vite dev server на :5173, проксирует /api на :8080)
cd frontend && npm install && npm run dev
```

Открыть `http://localhost:5173`.

### Продакшн (один бинарник)

```bash
cd frontend && npm run build          # соберёт dist в backend/web/dist
cd ../backend && go build -o panel.exe ./cmd/server
./panel.exe                           # панель на http://localhost:8080
```

## Конфигурация

`backend/config.json` создаётся автоматически при первом запуске
(см. `config.example.json`). Переопределение через окружение:

| Переменная           | Назначение                    |
|----------------------|-------------------------------|
| `PLP_ADMIN_USERNAME` | логин администратора          |
| `PLP_ADMIN_PASSWORD` | пароль администратора         |
| `PLP_SESSION_SECRET` | секрет подписи сессий         |
| `PLP_CONFIG`         | путь к файлу конфигурации     |

> **Важно:** по умолчанию логин `admin` / пароль `admin123`. Смените его —
> удобнее всего прямо в панели: *Настройки → Учётная запись администратора*.
> Пароль, изменённый из панели (bcrypt-хеш в config.json), получает приоритет
> над `PLP_ADMIN_PASSWORD`.

## Диаграмма развития

Следующие этапы: генерация/хранение UUID-клиентов → управление inbound'ами
Xray (config.json через API) → установка и контроль Xray Core → подписки
(subscription links) → multi-node.
