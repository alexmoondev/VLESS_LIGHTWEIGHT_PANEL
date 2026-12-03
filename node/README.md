# Установка EZ-X Panel и удалённой ноды

Для схемы нужны два VPS с Debian или Ubuntu, systemd и архитектурой amd64 или arm64. В примерах `panel.example.com` — домен основной панели, `node.example.com` — домен удалённой ноды, `site.example.com` — отдельный TLS-сайт для REALITY. Замените их своими именами.

## 1. Клонируйте репозиторий на оба VPS

Подключитесь к каждому серверу по SSH под пользователем с доступом к `sudo`. На обоих серверах установите Git и SSH-клиент.

```bash
sudo apt-get update
sudo apt-get install -y git openssh-client ca-certificates
```

### Публичный репозиторий

```bash
git clone https://github.com/alexmoondev/ez-x.git ez-x
cd ez-x
```

### Приватный репозиторий на GitHub

На каждом VPS создайте отдельный ключ. Если файл ключа уже существует, выберите свободное имя и используйте его в остальных командах.

```bash
install -d -m 700 ~/.ssh
ssh-keygen -t ed25519 -f ~/.ssh/ez-x-deploy -C "ez-x-$(hostname)"
cat ~/.ssh/ez-x-deploy.pub
```

В настройках репозитория GitHub откройте **Settings → Deploy keys → Add deploy key**. Вставьте строку из файла `.pub`, укажите имя сервера в заголовке и оставьте **Allow write access** снятым. Повторите для второго VPS с его публичным ключом. [Документация GitHub о deploy keys](https://docs.github.com/en/authentication/connecting-to-github-with-ssh/managing-deploy-keys)

Клонируйте по SSH, заменив владельца репозитория, если используете свой форк. При первом соединении сравните отпечаток хоста с опубликованным GitHub. Параметр `-c` сохраняет команду SSH в настройках клона для последующих `git pull`. [Отпечатки GitHub](https://docs.github.com/en/authentication/keeping-your-account-and-data-secure/githubs-ssh-key-fingerprints) · [Документация git clone](https://git-scm.com/docs/git-clone/)

```bash
git clone -c 'core.sshCommand=ssh -i ~/.ssh/ez-x-deploy -o IdentitiesOnly=yes' \
  git@github.com:alexmoondev/ez-x.git ez-x
cd ez-x
```

Выполняйте `git clone` и `git pull` от того же пользователя, который создал ключ. Установщики запускаются через `sudo` из каталога `ez-x`.

## 2. Установите основную панель

На VPS панели создайте публичную A-запись `panel.example.com` на IPv4 сервера. Для штатного установщика используйте одну A-запись, отключите DNS-проксирование и уберите AAAA-запись для этого имени. В firewall провайдера разрешите порт SSH, `80/tcp`, `443/tcp` и HTTPS-порт панели из диапазона `2000–2099`, который напечатает установщик. Для Hysteria2 также разрешите `4443/udp`.

На чистом VPS запустите в интерактивном SSH-сеансе из каталога `ez-x`.

```bash
sudo --preserve-env=SSH_CONNECTION bash deploy/install.sh
```

Введите email для Let's Encrypt, публичный IPv4, выберите **Свой домен** и укажите `panel.example.com`. Скрипт напечатает URL с портом, логин и начальный пароль. Откройте этот URL и убедитесь, что локальная нода в сети. Если панель уже установлена этим скриптом, обновите её через `git pull --ff-only` и `sudo bash deploy/install.sh --update`.

## 3. Подготовьте удалённую ноду

Создайте A-запись `node.example.com` на IPv4 второго VPS. При развёртывании только по IPv4 оставьте для этого имени A-запись и отключите проксирование DNS. Настройте входящие правила в firewall провайдера и на самом VPS, если там работает firewall.

| Порт | Откуда разрешить | Для чего |
| --- | --- | --- |
| Ваш порт SSH | С адреса администратора | Доступ к VPS |
| `80/tcp` | Из интернета | Получение и продление сертификата HTTP-01 |
| Выбранный `3XXX/tcp` | С исходящего IP основной панели | HTTPS API ноды |
| Выбранный `3XXX/tcp` | С адресов клиентов | VLESS |
| Выбранный `3XXX/udp` | С адресов клиентов, если нужен Hysteria2 | Hysteria2 |

Установщик новой ноды печатает три порта. Откройте в firewall конкретные порты из этого вывода. При обновлении существующей ноды HTTPS-адрес API и порты входящих сохраняются.

После обновления панели и агента ноды в карточке **Ноды** доступны **Порт HTTPS API** и **Порт XHTTP**. Для API откройте новый TCP-порт с адреса основной панели. Панель проверит подключение по новому адресу и подтвердит переключение. Для XHTTP выберите входящее VLESS, откройте новый TCP-порт для клиентов и обновите их подписки после применения.

На VPS ноды установите зависимости и получите сертификат. Вариант `--standalone` требует свободного порта `80/tcp`. Если у ноды уже есть действующий сертификат от доверенного УЦ, используйте его файлы в следующем шаге. [Руководство Certbot](https://eff-certbot.readthedocs.io/en/stable/using.html#standalone) · [Проверка HTTP-01](https://letsencrypt.org/docs/challenge-types/#http-01-challenge)

```bash
sudo apt-get install -y curl jq openssl unzip util-linux iproute2 certbot
sudo certbot certonly --standalone --cert-name node.example.com -d node.example.com
```

Для REALITY выберите отдельный сайт, доступный с VPS ноды и поддерживающий TLS 1.3 и HTTP/2. Подставьте его имя и адрес в команду ниже. [Требования XTLS к цели REALITY](https://github.com/XTLS/REALITY/blob/main/README.en.md)

## 4. Установите и проверьте агент

На VPS ноды из каталога `ez-x` запустите установщик с доменом ноды, полной цепочкой сертификата, ключом, SNI для REALITY и адресом цели.

```bash
sudo bash node/install.sh node.example.com \
  /etc/letsencrypt/live/node.example.com/fullchain.pem \
  /etc/letsencrypt/live/node.example.com/privkey.pem \
  site.example.com site.example.com:443

sudo systemctl status ez-x-node --no-pager
```

Сохраните HTTPS-адрес и токен из вывода установщика. С VPS основной панели можно проверить доступность API без токена. Код `401` подтверждает, что панель может подключиться по HTTPS и агент требует авторизацию. В примере порт API равен `3074`.

```bash
curl -sS -o /dev/null -w '%{http_code}\n' https://node.example.com:3074/v1/config
```

Если сертификатом управляет Certbot, добавьте deploy-hook, который после продления перезапустит агент и перечитает сертификат. Оставьте `80/tcp` доступным для последующих проверок HTTP-01. [Руководство Certbot по продлению](https://eff-certbot.readthedocs.io/en/stable/using.html#renewing-certificates)

```bash
sudo install -d /etc/letsencrypt/renewal-hooks/deploy
sudo tee /etc/letsencrypt/renewal-hooks/deploy/ez-x-node >/dev/null <<'EOF'
#!/bin/sh
systemctl try-restart ez-x-node.service
EOF
sudo chmod 755 /etc/letsencrypt/renewal-hooks/deploy/ez-x-node
sudo certbot renew --dry-run
```

## 5. Добавьте входящие в общую подписку

1. В основной панели откройте **Ноды → Добавить ноду**. Укажите название, HTTPS-адрес с портом и токен из вывода установщика.
2. Убедитесь, что нода появилась в списке. Кнопка **Входящие** на её карточке открывает конфигурацию Xray именно этого сервера.
3. В разделе **Клиенты** создайте клиента или откройте существующего. Выберите локальные и удалённые входящие, которые должны попасть в подписку, и сохраните.
4. Скопируйте ссылку подписки клиента из основной панели и импортируйте её в клиентское приложение. Проверьте, что в списке появились профили нужных серверов. Если используется лимит HWID, приложение должно отправлять `X-HWID` при обновлении подписки.

Панель сохраняет доступные подключения, если отдельная нода временно недоступна. Сам агент отключает управляемые подключения примерно через две минуты без успешной синхронизации. Трафик и лимиты одновременных IP действуют отдельно на каждом сервере. Статистика и списки блокировок в панели относятся к локальному Xray.

## Обновление и диагностика

### Основная панель

На VPS панели выполните из каталога `ez-x`.

```bash
git pull --ff-only
sudo bash deploy/install.sh --update
sudo journalctl -u ez-x -n 50 --no-pager
```

### Удалённая нода

На VPS ноды выполните из каталога `ez-x`.

```bash
git pull --ff-only
sudo bash node/install.sh --update
sudo journalctl -u ez-x-node -n 50 --no-pager
```

Перед удалением ноды из панели снимите её входящие с клиентов.
