# EZ-X Panel

Легковесная панель для одной локальной ноды Xray Core. Веб-интерфейс на TypeScript и Vite встроен в Go-бинарник. Панель запускает установленный Xray как дочерний процесс. Отдельная БД и Node.js на VPS не требуются.

## Возможности

- Конфигурация по умолчанию использует VLESS + XHTTP + REALITY на `443/tcp`, путь `/xh-7f3a9c`, режим `auto` и блокировку BitTorrent. Домен панели задаёт начальные REALITY serverNames и SNI. Панель генерирует X25519 Private Key и восьмибайтовый Short ID при первом запуске и по кнопке в форме.
- Полный JSON редактируется в [Ace](https://ace.c9.io/api/index.html), поля VLESS + XHTTP + REALITY сгруппированы в форме. SNI и Fingerprint используются в клиентских профилях. Панель проверяет изменения командой `xray run -test` и возвращает прежнюю конфигурацию, если новый процесс не стартует. Расширенные параметры можно настраивать в JSON. Xray принимает только строгий JSON в редакторе панели.
- Для пользователя доступны привязка к нескольким VLESS-входящим, срок действия, лимиты трафика, IP и HWID, ручной сброс трафика и интервалы автосброса. История учёта и настройки сохраняются локально. Ссылки подписок генерируются для VLESS + XHTTP + REALITY с `decryption: "none"`.
- Трафик учитывается по входящим и исходящим байтам. Панель опрашивает [Xray StatsService](https://xtls.github.io/en/config/stats.html) каждые пять секунд. Лимит IP действует на одновременно активные адреса. При его превышении пользователь блокируется на минуту. Короткие подключения между опросами могут не попасть в выборку, а трафик может превысить квоту на объём, прошедший до следующего опроса. При аварийном завершении Xray теряется последний несохранённый интервал. Изменения конфигурации и состава допущенных пользователей перезапускают Xray и разрывают текущие соединения.
- Для HWID-лимита клиентское приложение должно отправлять `X-HWID` при обновлении подписки. Панель хранит хеш идентификатора и выдаёт отдельный UUID каждому зарегистрированному устройству. Сброс устройств отзывает эти UUID. Импорт скопированного профиля с чужим уже выданным UUID нельзя отличить на уровне VLESS.

## Сборка и разработка

Для сборки нужны Go 1.27.3 или новее и Node.js, совместимый с Vite 7. Сборка и локальная разработка возможны без Xray, пока домен не настроен. Для рабочего standalone нужен установленный [Xray Core v26.11.9](https://github.com/XTLS/Xray-core/releases/tag/v26.11.9) или совместимая сборка с XHTTP, API `listen` и командой `statsonlineiplist -all`. Указанный выпуск использовался в интеграционном тесте.

```bash
cd frontend
npm ci
npm run build
cd ../backend
CGO_ENABLED=0 go build -trimpath -ldflags='-s -w' -o ez-x ./cmd/server
```

Для разработки запустите `go run ./cmd/server` из `backend`, а `npm run dev` из `frontend`. Vite проксирует API с `:5173` на `:8080`. Локальный вход по умолчанию `admin` / `admin123`. Для проверки с реальным Core выполните `EZ_X_TEST_XRAY=/path/to/xray go test -v ./internal/standalone` из `backend`.

## Linux VPS

1. Установите `xray` из официального выпуска в `/usr/local/bin/xray`. Освободите `443/tcp` для EZ-X. Если на этом порте уже работает служба Xray, перенесите нужные настройки до её отключения и запуска панели. Создайте пользователя для службы и установите бинарник и unit.

   ```bash
   sudo useradd --system --user-group --no-create-home ez-x
   sudo install -m 0755 backend/ez-x /usr/local/bin/ez-x
   sudo install -m 0644 deploy/ez-x.service /etc/systemd/system/ez-x.service
   sudo install -d -o ez-x -g ez-x -m 0700 /var/lib/ez-x
   sudo install -d -m 0700 /etc/ez-x
   ```

2. Укажите параметры в `/var/lib/ez-x/config.json`. Скопируйте пример с владельцем `ez-x` и установите `"secure_cookies": true`. Создайте `/etc/ez-x/panel.env` с правами `0600`: `PLP_ADMIN_PASSWORD` содержит уникальный начальный пароль, `PLP_PANEL_DOMAIN` содержит DNS-имя панели, например `panel.example.com`. Запись DNS должна указывать на VPS.

   ```bash
   sudo install -o ez-x -g ez-x -m 0600 config.example.json /var/lib/ez-x/config.json
   sudoedit /var/lib/ez-x/config.json
   sudo install -m 0600 /dev/null /etc/ez-x/panel.env
   sudoedit /etc/ez-x/panel.env
   ```

3. Поднимите локальный HTTPS-сервер для домена с действительным сертификатом, TLS 1.3 и HTTP/2. В стандартной схеме Xray слушает публичный порт 443 и передаёт обычные браузерные TLS-соединения на `127.0.0.1:9443`. Веб-сервер проксирует их в панель на `127.0.0.1:8080`. Пример для [NGINX 1.25.1+ с HTTP/2](https://nginx.org/en/docs/http/ngx_http_v2_module.html):

   ```nginx
   server {
       listen 127.0.0.1:9443 ssl;
       http2 on;
       server_name panel.example.com;
       ssl_protocols TLSv1.2 TLSv1.3;
       ssl_certificate /etc/letsencrypt/live/panel.example.com/fullchain.pem;
       ssl_certificate_key /etc/letsencrypt/live/panel.example.com/privkey.pem;

       location / {
           proxy_pass http://127.0.0.1:8080;
           proxy_set_header Host $http_host;
       }

       location /sub/ {
           access_log off;
           proxy_pass http://127.0.0.1:8080;
           proxy_set_header Host $http_host;
       }
   }
   ```

4. Запустите службу и откройте `https://panel.example.com`. В разделе **Ноды** проверьте статус Xray. В разделе **Клиенты** создайте пользователя, привяжите его к входящему и скопируйте ссылку подписки.

   ```bash
   sudo systemctl daemon-reload
   sudo systemctl enable --now ez-x
   sudo journalctl -u ez-x -n 50 --no-pager
   ```

`PLP_CONFIG` и `PLP_STATE` переопределяют пути к конфигурации панели и рабочему состоянию. По умолчанию `panel-state.json` хранится рядом с `config.json`, с правами `0600` на Linux. Он содержит ключ REALITY, ссылки подписок и пользователей. При резервном копировании нужны оба файла. Домен из окружения используется для первоначальной настройки и затем редактируется из панели. `PLP_XRAY_BINARY` позволяет задать другой путь к Xray. Локальный StatsService доступен через Unix-сокет внутри закрытого временного каталога на Linux.

## API

Административные маршруты требуют сессионную cookie.

| Метод | Путь | Назначение |
|---|---|---|
| GET | `/api/health` | Доступность HTTP-панели |
| POST | `/api/auth/login`, `/api/auth/logout`, `/api/auth/credentials` | Сессия и учётные данные |
| GET | `/api/auth/me`, `/api/settings`, `/api/stats/system`, `/api/nodes` | Профиль, настройки и статус |
| GET, PUT | `/api/inbounds` | Конфигурация Xray и клиентские SNI/Fingerprint |
| POST | `/api/inbounds/reality` | Генерация Private Key и Short ID |
| GET, POST | `/api/clients` | Список и создание пользователей |
| PUT, DELETE | `/api/clients/{id}` | Изменение и удаление пользователя |
| POST | `/api/clients/{id}/reset-traffic`, `/api/clients/{id}/reset-devices` | Сброс трафика и отвязка устройств |
| GET | `/sub/{token}` | Секретная ссылка подписки, набор VLESS-ссылок в Base64 |
