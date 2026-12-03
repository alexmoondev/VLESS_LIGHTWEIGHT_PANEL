# HTTP API EZ-X

Базовый адрес API включает HTTPS-порт панели из установщика, например `https://panel.example.com:2042`. В админских запросах с телом используйте `Content-Type: application/json`. Ошибки API возвращаются в виде `{"error":"сообщение"}`.

## Авторизация

Для автоматизации создайте ключ в **Настройки → Ключи API** и передавайте `Authorization: Bearer <ключ>`. Ключ открывает API управления панелью. Управление ключами и смена логина или пароля доступны через сессию администратора. Храните ключ в переменной окружения или хранилище секретов. Полное значение возвращается один раз при создании.

```bash
curl -H "Authorization: Bearer $EZ_X_API_KEY" "$EZ_X_URL/api/clients"
```

| Метод и путь | Назначение |
|---|---|
| `POST /api/auth/login` | Принимает `{"username":"...","password":"..."}`. Возвращает `{"username":"..."}` и устанавливает cookie `plp_session`. |
| `GET /api/auth/me` | Проверяет сессию и возвращает имя администратора. |
| `POST /api/auth/credentials` | Меняет логин или пароль. Передайте `current_password` и одно или оба поля `new_username`, `new_password`. |
| `POST /api/auth/logout` | Очищает cookie в HTTP-клиенте. Возвращает `{"ok":true}`. |
| `GET /api/keys` | Сессия администратора. Возвращает `{"keys":[...]}` с именами, ID и датами создания. |
| `POST /api/keys` | Сессия администратора. Принимает `{"name":"...","scope":"telegram_trial"}`. Пустой или отсутствующий `scope` выдаёт ключ управления панелью. Возвращает созданный ключ с полем `token` и кодом `201`. |
| `DELETE /api/keys/{id}` | Сессия администратора. Отзывает ключ и возвращает обновлённый список. |
| `GET /api/health` | Публичная проверка доступности панели, возвращает `{"status":"ok"}`. |

`POST /api/addons/telegram-bot/trial` принимает `{"telegram_user_id":123456789}` и Bearer-ключ с правами `telegram_trial`. Возвращает `subscription` и `expires_at` для нового или ещё активного триала. При использованном триале возвращает `410`. Срок и входящее подключение берутся из настроек аддона.

Бот использует тот же Bearer-ключ `telegram_trial` для запросов `POST /api/addons/telegram-bot/stars/{action}`. Эти маршруты предназначены для доверенной службы бота. Бот проверяет источник события через Telegram Bot API.

| Действие | Запрос и результат |
|---|---|
| `invoice` | `telegram_user_id` и `plan_id`. Возвращает `order` для `invoice_payload` и сохранённый тариф `plan`. |
| `checkout` | `telegram_user_id`, `invoice_payload`, `checkout_id`, `total_amount` и `currency: "XTR"`. Проверяет счёт и возвращает `204` при подтверждении. |
| `payment` | `telegram_user_id`, `invoice_payload`, `total_amount`, `currency: "XTR"` и `telegram_payment_charge_id` из `successful_payment`. Возвращает `subscription` и `expires_at`, либо `202`, если платёж записан и подписка ещё готовится. |
| `purchases` | `telegram_user_id`. Возвращает `subscriptions` и флаг `pending`. |

Тот же ключ аддона используется для `POST /api/addons/telegram-bot/gateways/{action}`. Действие `methods` принимает `telegram_user_id` и `plan_id`. Действие `invoice` дополнительно принимает `provider` и возвращает `order` и HTTPS-ссылку на форму. Действие `check` принимает `telegram_user_id` и `order`, возвращает подписку после подтверждения шлюзом, `204` до оплаты или `202` после записи ещё не выданного платежа.

При входе с логином и паролем используйте HTTP-клиент с хранилищем cookie, например `httpx.Client` или `requests.Session`. При истечении сессии войдите снова. Храните соответствие между Telegram ID и ID клиента на стороне бота.

## Пользователи и подписки

| Метод и путь | Назначение |
|---|---|
| `GET /api/inbounds?summary` | Возвращает `domain`, список локальных `inbounds` и `choices` для назначения. Используйте `choices[].key`. |
| `GET /api/clients` | Возвращает `{"clients":[...],"blocked_ips":[...]}`. |
| `POST /api/clients` | Создаёт клиента и возвращает снимок списка. Повтор с теми же полями возвращает существующего клиента в списке. Совпадающее имя с другими параметрами возвращает `409`. |
| `PUT /api/clients/{id}` | Заменяет настройки клиента, сохраняя ID и URL подписки. Принимает тот же JSON, возвращает снимок списка. |
| `DELETE /api/clients/{id}` | Удаляет клиента и отзывает его подписку. Повторное удаление также возвращает текущий снимок списка. |
| `POST /api/clients/{id}/reset-traffic` | Сбрасывает учёт трафика клиента и возвращает снимок списка. |
| `POST /api/clients/{id}/reset-devices` | Сбрасывает регистрации устройств и возвращает снимок списка. |
| `GET /sub/{token}` | Публичный URL по секретному токену. Браузер получает страницу, VPN-клиент получает Base64. |

| Поле клиента | Формат |
|---|---|
| `name` | Уникальное имя, от 1 до 128 байт. |
| `subscription_title` | Необязательное название подписки, до 80 символов. Пустое значение использует общее название подписки или панели. |
| `inbounds` | Массив из одного или нескольких уникальных `choices[].key`. Локальный ключ совпадает с тегом, удалённый имеет вид `node:<id>:<tag>`, внешний имеет вид `external:<id>`. |
| `traffic_limit` | Квота в байтах. `0` снимает лимит. |
| `ip_limit` | Лимит одновременно активных IP. `0` снимает лимит. |
| `hwid_limit` | От `0` до `1000` зарегистрированных устройств. `0` снимает требование `X-HWID`. |
| `reset_days` | Интервал автосброса трафика в днях, от `0` до `3650`. `0` отключает автосброс. |
| `expires_at` | Дата RFC 3339, например `"2027-01-31T12:00:00Z"`, или `null` для доступа без срока. |

Клиент в ответе также содержит `id`, `subscription` (относительный путь), `status`, `traffic` в байтах, `device_count`, `online_ips`, `ip_count` и, при автосбросе, `reset_at`. Возможные статусы: `active`, `expired`, `traffic_limit`, `ip_limit`.

### Пример вызова из Telegram-бота

Пример использует `requests` и функции, которые можно вызывать из синхронного обработчика бота. Для продления получите текущий объект клиента, перенесите поля из таблицы в новый JSON и отправьте новый `expires_at` через `PUT`.

```python
import os
from urllib.parse import urljoin

import requests

BASE = os.environ["EZ_X_URL"].rstrip("/") + "/"
session = requests.Session()
session.headers["Authorization"] = "Bearer " + os.environ["EZ_X_API_KEY"]


def api(method, path, **kwargs):
    response = session.request(method, urljoin(BASE, path), timeout=15, **kwargs)
    response.raise_for_status()
    return response.json()


def create_subscription(telegram_id, inbound_key, expires_at):
    name = f"tg-{telegram_id}"
    snapshot = api(
        "POST",
        "/api/clients",
        json={
            "name": name,
            "inbounds": [inbound_key],
            "traffic_limit": 50 * 1024**3,
            "ip_limit": 0,
            "hwid_limit": 0,
            "reset_days": 0,
            "expires_at": expires_at,
        },
    )
    client = next(item for item in snapshot["clients"] if item["name"] == name)
    return client["id"], urljoin(BASE, client["subscription"])
```

Для запроса профилей используйте `Accept: text/plain` или добавьте `?format=raw`. Тело ответа — Base64 от URI профилей, разделённых переводом строки. `Profile-Title` содержит префикс `base64:` и закодированное в UTF-8 название. `Subscription-Userinfo` передаёт расход и лимит в байтах и, при наличии срока, `expire` в секундах Unix. Общий учтённый расход передаётся в `download`, `upload` равен нулю. При включённой ежедневной ротации сервер отправляет `Profile-Update-Interval: 1`.

`Accept: text/html` открывает браузерную страницу с информацией об аккаунте без регистрации устройства. Для выдачи профилей при включённом HWID используйте заголовок `X-HWID`. `403` означает, что выдача запрещена или требуется идентификатор устройства, `404` означает неизвестный токен или отсутствие доступных входящих, `503` означает временную недоступность источника профилей. Для админских операций `400` означает недопустимые параметры, `401` — недействительные или отсутствующие учётные данные, `404` — отсутствующую запись. URL подписки даёт доступ к профилям, поэтому отправляйте его только владельцу и исключите из журналов бота.

## Оформление и внешние профили

| Метод и путь | Тело запроса и результат |
|---|---|
| `GET /api/branding` | Публичное название панели `{"name":"EZ-X"}`. |
| `PUT /api/branding` | `{"name":"My VPN"}`. Пустое название восстанавливает `EZ-X`. |
| `GET /api/settings/self-sni` | Возвращает `{"html":"...","custom":true}`. |
| `PUT /api/settings/self-sni` | `{"html":"<main>...</main>"}`, до 256 КиБ HTML. Пустая строка восстанавливает встроенную страницу. |
| `GET /api/settings/subscription` | Возвращает `title`, `description`, `accent`, `support_url`. |
| `PUT /api/settings/subscription` | Заменяет эти поля. Акцент задаётся цветом вида `#6366f1`, ссылка поддержки — HTTPS. |
| `GET /api/inbounds/external` | Возвращает `{"entries":[{"id":"...","name":"...","links":[...]}]}`. |
| `PUT /api/inbounds/external` | Заменяет список `entries`. Для новой записи пропустите `id`, при редактировании передайте текущий ID. Чтобы удалить запись, сначала снимите её с клиентов. |
| `POST /api/inbounds/external/import` | Принимает `{"source":"https://provider.example/sub/..."}`, Base64 или текстовый список ссылок в `source`. Возвращает `{"links":[...]}` для последующего сохранения. |

Импорт принимает списки URI VLESS, VMess, Trojan, Shadowsocks, ShadowsocksR, Hysteria, Hysteria2 и TUIC в текстовом или Base64-формате. HTTPS-импорт разрешён на публичный порт 443. Внешние URI содержат ключи провайдера и сохраняются в панели. EZ-X контролирует их выдачу через свою подписку. Учёт трафика и отзыв ключей уже выданных внешних профилей выполняет провайдер.

## Ноды и конфигурация

| Метод и путь | Назначение |
|---|---|
| `GET /api/nodes` | Возвращает `nodes`. У локальной ноды `id: "local"` и сохранён прежний тип `standalone`. У удалённых нод тип `remote`. |
| `POST /api/nodes` | Подключает ноду по `{"name":"...","origin":"https://node.example.com:8443","token":"..."}`. |
| `DELETE /api/nodes/{id}` | Удаляет ноду после снятия её входящих с клиентов. |
| `GET /api/inbounds`, `GET /api/nodes/{id}/inbounds` | Читает конфигурацию Xray, профили и состояние Core. |
| `PUT /api/inbounds`, `PUT /api/nodes/{id}/inbounds` | Сохраняет конфигурацию Xray (`config` и `profiles`). |
| `POST /api/inbounds/reality` | Генерирует `private_key` и `short_id`. |
| `GET /api/settings`, `GET /api/stats/system` | Возвращает параметры панели и системную статистику. |
| `PUT /api/settings` | Сохраняет сетевые настройки. Передайте поля `domain`, `certificate_path`, `private_key_path`, `rotate_uid`, `domain_only`, `direct_https` из объекта `panel`, изменив нужные значения. |
| `POST /api/settings/restart` | Перезапускает панель для применения настроек подключения. |

## IP-адреса и ограничения

| Метод и путь | Назначение |
|---|---|
| `GET /api/dashboard/ips?client={id}` | Возвращает адреса и группы IP для выбранного клиента. |
| `PUT /api/clients/blocked-ip` | Устанавливает или снимает блокировку адреса. Тело запроса имеет вид `{"ip":"203.0.113.1","blocked":true}`. |
| `PUT /api/dashboard/ips/{id}/block` | Блокирует группу адресов клиента. Передайте объект из `groups` с полями `prefix` и `addresses`. |
| `POST /api/dashboard/ips/{id}/geo` | Возвращает соответствия между адресами клиента и странами в поле `countries`. |
| `PUT /api/dashboard/country-blocks?client={id}` | Обновляет список заблокированных стран и возвращает данные для выбранного клиента. Тело запроса имеет вид `{"countries":["US"],"blocked":true}`. |
