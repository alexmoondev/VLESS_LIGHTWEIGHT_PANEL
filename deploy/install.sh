#!/usr/bin/env bash
set +x
set -Eeuo pipefail
umask 077

die() { printf 'Ошибка: %s\n' "$*" >&2; exit 1; }
log() { printf '\n==> %s\n' "$*"; }

if [[ ${1:-} == --help || ${1:-} == -h ]]; then
    printf 'Установка EZ-X на Debian/Ubuntu с systemd из корня репозитория:\n'
    printf '  sudo --preserve-env=SSH_CONNECTION bash deploy/install.sh\n'
    exit 0
fi
[[ $# == 0 ]] || die 'Допустим только аргумент --help.'
[[ $EUID == 0 && $(uname -s) == Linux && -d /run/systemd/system ]] ||
    die 'Запустите скрипт с sudo на Linux с systemd.'
[[ -t 0 ]] || die 'Нужен интерактивный SSH-сеанс.'
. /etc/os-release
[[ $ID == debian || $ID == ubuntu ]] || die 'Поддерживаются Debian и Ubuntu.'

case $(uname -m) in
    x86_64)
        arch=amd64 node_arch=x64 xray_asset=Xray-linux-64.zip
        xray_sha=b651f7e1d9966ee2c1b1ee1bf8b52c72771824d3065dce96bbc8bcc19ed95f82
        guard_sha=1bd3ab5dd07bba19301e7b2c88630da3ddc7ce6e66deb24c4f1f11d756eb152e
        ;;
    aarch64)
        arch=arm64 node_arch=arm64 xray_asset=Xray-linux-arm64-v8a.zip
        xray_sha=64ed6858982a7f5eb85d88b811089063bd4f17561f4c8f44e0f1dc8e6f6430be
        guard_sha=6eb16250a3fe354ec222107fb17d14ac98c9c5199649c13f67953971995b270e
        ;;
    *) die 'Поддерживаются amd64 и arm64.' ;;
esac

source_dir=$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")/.." && pwd)
[[ -f $source_dir/backend/go.mod && -f $source_dir/frontend/package-lock.json ]] ||
    die 'Скопируйте на VPS весь репозиторий.'

install_dir=/etc/ez-x
state_dir=/var/lib/ez-x
site=/etc/nginx/conf.d/ez-x.conf
acme_dir=/var/www/ez-x-acme
access_file=/opt/dash-acess.txt
guard_bin=/usr/local/bin/traffic-guard
xray_dir=/usr/local/lib/ez-x/xray
read -r ssh_peer _ _ ssh_port <<< "${SSH_CONNECTION:-}"
[[ ${ssh_port:-} =~ ^[1-9][0-9]{0,4}$ && $ssh_port -le 65535 &&
    $ssh_port != 80 && $ssh_port != 443 && $ssh_port != 8080 && $ssh_port != 9443 ]] ||
    die 'Запустите по SSH с sudo --preserve-env=SSH_CONNECTION. Для SSH нужен отдельный порт.'
[[ $ssh_peer =~ ^[0-9a-fA-F:.]+$ ]] || die 'Не удалось прочитать адрес SSH-клиента.'

exec 9>/run/lock/ez-x-install.lock
flock -n 9 || die 'Установщик уже запущен.'
pending=$install_dir/install-domain
pending_password=$install_dir/install-password
if [[ -f $install_dir/installed ]]; then
    rm -f -- "$pending_password"
    printf 'EZ-X уже установлен для https://%s\n' "$(<"$install_dir/installed")"
    exit 0
fi

if [[ ! -f $pending ]]; then
    for path in "$install_dir" "$state_dir" "$site" "$access_file" "$guard_bin" \
        /usr/local/bin/ez-x "$xray_dir" /etc/systemd/system/ez-x.service \
        /etc/systemd/system/ez-x.service.d /etc/fail2ban/jail.d/ez-x-sshd.local \
        /etc/letsencrypt/renewal-hooks/deploy/ez-x-nginx /etc/systemd/system/antiscan-ipset-restore.service \
        /etc/ipset.conf; do
        [[ ! -e $path && ! -L $path ]] || die "Обнаружена существующая конфигурация ($path). Для новой установки используйте чистый VPS."
    done
    for port in 80 443 8080 9443; do
        listeners=$(ss -H -ltn "sport = :$port")
        [[ -z $listeners ]] || die "TCP-порт $port уже занят."
    done
fi
for firewall in firewalld nftables; do
    if systemctl is-active --quiet "$firewall.service"; then
        die "Обнаружен действующий $firewall. Установщик рассчитан на VPS с UFW."
    fi
done

work=$(mktemp -d)
list_server=
cleanup() {
    if [[ -n $list_server ]]; then kill "$list_server" 2>/dev/null || true; fi
    rm -rf -- "$work"
}
trap cleanup EXIT
trap 'printf "Установка прервана на строке %s. После устранения причины можно запустить скрипт повторно.\n" "$LINENO" >&2' ERR
export DEBIAN_FRONTEND=noninteractive LC_ALL=C

request() { curl --fail --silent --show-error --connect-timeout 10 --max-time 30 "$@"; }
download() {
    request --proto '=https' --proto-redir '=https' --location \
        --retry 2 --max-time 300 --output "$2" "$1" ||
        die "Не удалось скачать $1"
}
verify_sha() { printf '%s  %s\n' "$1" "$2" | sha256sum --check --status; }

log 'Установка системных зависимостей'
apt-get update
apt-get install -y --no-install-recommends ca-certificates curl dnsutils git iproute2 jq \
    openssl python3 unzip xz-utils apache2-utils

read -rp 'Email для Let’s Encrypt: ' email
[[ $email =~ ^[^[:space:]@]+@[^[:space:]@]+\.[^[:space:]@]+$ ]] || die 'Проверьте email.'
read -rp 'Публичный IPv4 VPS: ' public_ip
python3 -c 'import ipaddress, sys; ip = ipaddress.IPv4Address(sys.argv[1]); sys.exit(not ip.is_global or ip.is_multicast)' "$public_ip" ||
    die 'Укажите публичный IPv4.'

label='[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?'
provider=own
if [[ -f $pending ]]; then
    domain=$(<"$pending")
    printf 'Продолжение установки для %s.\n' "$domain"
else
    printf '1. Свой домен\n2. agentdomains.co\n3. Dynu (dynu.com)\n'
    read -rp 'Способ настройки домена [1]: ' choice
    case ${choice:-1} in
        1) read -rp 'Полное DNS-имя панели: ' domain ;;
        2|3)
            read -rp 'Имя поддомена: ' name
            name=${name,,}
            [[ $name =~ ^$label$ ]] || die 'Проверьте имя поддомена.'
            if [[ $choice == 2 ]]; then
                provider=agentdomains
                domain=$name.agentdomains.co
            else
                provider=dynu
                domain=$name.dynu.com
            fi
            ;;
        *) die 'Выберите 1, 2 или 3.' ;;
    esac
fi
domain=${domain,,}
[[ ${#domain} -le 253 && $domain =~ ^($label\.)+$label$ && ! $domain =~ ^[0-9.]+$ ]] ||
    die 'Укажите DNS-имя без схемы и порта.'

dns_ready() {
    local ipv4 ipv6
    ipv4=$(dig @1.1.1.1 +time=2 +tries=1 +short A "$domain." |
        awk '/^[0-9]+\.[0-9]+\.[0-9]+\.[0-9]+$/ {print}' | sort -u) || return 1
    ipv6=$(dig @1.1.1.1 +time=2 +tries=1 +short AAAA "$domain.") || return 1
    [[ $ipv4 == "$public_ip" && $ipv6 != *:* ]]
}

install_go() {
    local version archive checksum
    [[ ! -x $work/go/bin/go ]] || return 0
    version=$(awk '$1 == "go" {print $2}' "$source_dir/backend/go.mod")
    [[ $version =~ ^[0-9]+\.[0-9]+\.[0-9]+$ ]] || die 'Не удалось прочитать версию Go из go.mod.'
    archive=go${version}.linux-${arch}.tar.gz
    download 'https://go.dev/dl/?mode=json&include=all' "$work/go-releases.json"
    checksum=$(jq -er --arg file "$archive" '[.[].files[] | select(.filename == $file)][0].sha256' "$work/go-releases.json")
    download "https://go.dev/dl/$archive" "$work/$archive"
    verify_sha "$checksum" "$work/$archive" || die 'SHA256 архива Go не совпала.'
    tar -xzf "$work/$archive" -C "$work"
    export PATH="$work/go/bin:$PATH"
}

dynu_request() {
    local key=$1 endpoint=$2
    shift 2
    printf 'API-Key: %s\n' "$key" |
        curl --disable --fail --silent --show-error --connect-timeout 10 --max-time 30 \
            --header @- --header 'Accept: application/json' --header 'Content-Type: application/json' \
            "$@" "https://api.dynu.com/v2$endpoint"
}

configure_dynu() {
    local key services existing endpoint payload result
    read -rsp 'API-ключ Dynu (Enter, чтобы настроить DNS в кабинете): ' key
    printf '\n'
    if [[ -z $key ]]; then
        printf 'В кабинете Dynu настройте %s с A-записью %s и без AAAA.\n' "$domain" "$public_ip"
        read -rp 'После настройки DNS нажмите Enter. '
        return
    fi
    [[ $key =~ ^[A-Za-z0-9._~-]+$ ]] || die 'Проверьте формат API-ключа Dynu.'

    services=$(dynu_request "$key" /dns) || die 'Не удалось получить список имён Dynu. Проверьте ключ и доступ к API.'
    existing=$(jq -ce --arg name "$domain" '
        select(.statusCode == 200 and (.domains | type == "array"))
        | [.domains[] | select((.name | ascii_downcase) == $name)]
        | if length == 0 then {} elif length == 1 then .[0] else error("duplicate DNS name") end
    ' <<<"$services") || die 'Dynu вернул некорректный список имён.'
    if jq -e --arg ip "$public_ip" '.ipv4 == true and .ipv4Address == $ip' <<<"$existing" >/dev/null; then
        return
    fi

    endpoint=/dns
    if [[ $existing == '{}' ]]; then
        payload=$(jq -cn --arg name "$domain" --arg ip "$public_ip" \
            '{name: $name, ipv4Address: $ip, ipv4: true, ipv6: false}')
    else
        endpoint+=/$(jq -er '.id | select(type == "number" and . > 0 and floor == .)' <<<"$existing") ||
            die 'Не удалось прочитать ID имени Dynu.'
        payload=$(jq -c --arg ip "$public_ip" '
            with_entries(select(.key | IN("name", "group", "ttl", "ipv6Address", "ipv6",
                "ipv4WildcardAlias", "ipv6WildcardAlias", "allowZoneTransfer", "dnssec")))
            | .ipv4Address = $ip | .ipv4 = true
        ' <<<"$existing")
    fi

    result=$(dynu_request "$key" "$endpoint" --data-binary "$payload") ||
        die 'Dynu отклонил запрос. Проверьте доступность имени и квоту аккаунта.'
    jq -e '.statusCode == 200' <<<"$result" >/dev/null ||
        die 'Dynu не подтвердил настройку имени.'
}

if ! dns_ready; then
    case $provider in
        agentdomains)
            install_go
            GOBIN="$work" go install github.com/tashfeenahmed/AgentDomains/cmd/agentdomains@latest
            # CLI may need email verification or an existing claim may need an edit.
            if ! "$work/agentdomains" claim "$name" --email "$email" --domain agentdomains.co \
                --type A --content "$public_ip" >"$work/agentdomains.log" 2>&1; then
                printf 'Если имя уже зарегистрировано, проверьте A-запись в AgentDomains. Для нового имени проверьте почту и настройки аккаунта.\n'
            fi
            ;;
        dynu) configure_dynu ;;
    esac
    if [[ $provider != dynu ]]; then
        printf 'Для %s нужна публичная A-запись %s без проксирования, без AAAA.\n' "$domain" "$public_ip"
        read -rp 'После настройки DNS нажмите Enter. '
    fi
    log 'Ожидание публичного DNS'
    for ((attempt = 0; attempt < 24; attempt++)); do
        if dns_ready; then break; fi
        sleep 5
    done
    dns_ready || die "Публичный DNS $domain должен содержать только A-запись $public_ip и не содержать AAAA. Проверьте записи и повторите запуск."
fi

log 'Сборка панели и скачивание Xray и TrafficGuard'
install_go
node_url=https://nodejs.org/dist/latest-v22.x
download "$node_url/SHASUMS256.txt" "$work/node-shas"
read -r node_sha node_archive < <(awk -v arch="$node_arch" '$2 ~ ("^node-v22\\.[0-9]+\\.[0-9]+-linux-" arch "\\.tar\\.xz$") {print; exit}' "$work/node-shas") ||
    die 'Архив Node.js для этой архитектуры отсутствует в списке контрольных сумм.'
node_release=${node_archive#node-}
download "https://nodejs.org/dist/${node_release%-linux-*}/$node_archive" "$work/$node_archive"
verify_sha "$node_sha" "$work/$node_archive" || die 'SHA256 архива Node.js не совпала.'
tar -xJf "$work/$node_archive" -C "$work"
export PATH="$work/${node_archive%.tar.xz}/bin:$PATH"

mkdir -p "$work/src/frontend" "$work/src/backend/web"
cp -a "$source_dir/frontend/src" "$source_dir/frontend/"*.json "$source_dir/frontend/"*.ts \
    "$source_dir/frontend/index.html" "$work/src/frontend/"
cp -a "$source_dir/backend/cmd" "$source_dir/backend/internal" "$source_dir/backend/"go.{mod,sum} "$work/src/backend/"
cp -a "$source_dir/backend/web/web.go" "$work/src/backend/web/"
(cd "$work/src/frontend" && npm ci --no-audit --no-fund && npm run build)
(cd "$work/src/backend" && CGO_ENABLED=0 go build -mod=readonly -trimpath -ldflags='-s -w' -o "$work/ez-x" ./cmd/server)

download "https://github.com/XTLS/Xray-core/releases/download/v26.11.9/$xray_asset" "$work/xray.zip"
verify_sha "$xray_sha" "$work/xray.zip" || die 'SHA256 архива Xray не совпала.'
unzip -q "$work/xray.zip" xray geoip.dat geosite.dat -d "$work/xray"
download "https://github.com/dotX12/traffic-guard/releases/download/0.0.5/traffic-guard-linux-$arch" "$work/traffic-guard"
verify_sha "$guard_sha" "$work/traffic-guard" || die 'SHA256 TrafficGuard не совпала.'

if [[ ! -f $pending ]]; then
    install -d -m 0700 "$install_dir"
    printf '%s\n' "$domain" >"$pending"
fi

log 'Настройка UFW и SSH'
apt-get install -y --no-install-recommends ufw ipset iptables nginx certbot fail2ban python3-systemd
ufw insert 1 allow "$ssh_port/tcp" comment 'EZ-X SSH'
ufw allow 80/tcp comment 'EZ-X ACME'
ufw allow 443/tcp comment 'EZ-X HTTPS and Xray'
if [[ $(ufw status) == 'Status: inactive' ]]; then
    ufw --force enable
fi

log 'Выпуск сертификата Let’s Encrypt'
install -d -m 0755 "$acme_dir"
cat >"$work/http.conf" <<EOF
server {
    listen 80;
    server_name $domain;
    location ^~ /.well-known/acme-challenge/ {
        root $acme_dir;
        try_files \$uri =404;
    }
    location / {
        return 301 https://$domain\$request_uri;
    }
}
EOF
install -m 0644 "$work/http.conf" "$site"
nginx -t
systemctl enable --now nginx
systemctl reload nginx
certbot certonly --non-interactive --agree-tos --email "$email" --webroot \
    --webroot-path "$acme_dir" --cert-name "$domain" --keep-until-expiring -d "$domain"

cert_dir=/etc/letsencrypt/live/$domain
nginx_version=$(nginx -v 2>&1)
nginx_version=${nginx_version##*/}
if dpkg --compare-versions "$nginx_version" ge 1.25.1; then
    tls_listener=$'listen 127.0.0.1:9443 ssl;\n    http2 on;'
else
    tls_listener='listen 127.0.0.1:9443 ssl http2;'
fi
cat "$work/http.conf" >"$work/nginx.conf"
cat >>"$work/nginx.conf" <<EOF

server {
    $tls_listener
    server_name $domain;
    ssl_protocols TLSv1.2 TLSv1.3;
    ssl_certificate $cert_dir/fullchain.pem;
    ssl_certificate_key $cert_dir/privkey.pem;
    access_log off;
    location / {
        proxy_pass http://127.0.0.1:8080;
        proxy_set_header Host \$host;
        proxy_set_header X-Forwarded-Proto https;
    }
}
EOF
install -m 0644 "$work/nginx.conf" "$site"
nginx -t
systemctl reload nginx
install -d -m 0755 /etc/letsencrypt/renewal-hooks/deploy
cat >"$work/reload-nginx" <<EOF
#!/bin/sh
set -eu
[ "\${RENEWED_LINEAGE:-}" = "$cert_dir" ] || exit 0
nginx -t
systemctl reload nginx
EOF
install -m 0755 "$work/reload-nginx" /etc/letsencrypt/renewal-hooks/deploy/ez-x-nginx
systemctl enable --now certbot.timer

log 'Настройка TrafficGuard и Fail2ban'
install -m 0755 "$work/traffic-guard" "$guard_bin"
download https://raw.githubusercontent.com/shadow-netlab/traffic-guard-lists/main/public/antiscanner.list "$work/scanners"
mkdir "$work/blocklist"
# Keep the SSH peer reachable even if its network appears on the upstream list.
python3 - "$ssh_peer" "$work/scanners" >"$work/blocklist/antiscanner.list" <<'PY'
import ipaddress
import sys

peer = ipaddress.ip_address(sys.argv[1])
peers = [peer]
if isinstance(peer, ipaddress.IPv6Address) and peer.ipv4_mapped:
    peers.append(peer.ipv4_mapped)
with open(sys.argv[2], encoding="utf-8-sig") as blocklist:
    for line in blocklist:
        entry = line.partition("#")[0].strip()
        if not entry:
            continue
        network = ipaddress.ip_network(entry, strict=False)
        if not any(address in network for address in peers):
            print(network)
PY
[[ -s $work/blocklist/antiscanner.list ]] || die 'Список TrafficGuard пуст.'
# TrafficGuard 0.0.5 fetches lists over HTTP. Serve only the filtered list on loopback.
python3 - "$work/blocklist" "$work/blocklist-port" <<'PY' &
from functools import partial
from http.server import HTTPServer, SimpleHTTPRequestHandler
from pathlib import Path
import sys

handler = partial(SimpleHTTPRequestHandler, directory=sys.argv[1])
with HTTPServer(("127.0.0.1", 0), handler) as server:
    Path(sys.argv[2]).write_text(str(server.server_port) + "\n", encoding="ascii")
    server.serve_forever()
PY
list_server=$!
for ((attempt = 0; attempt < 20; attempt++)); do
    if [[ -s $work/blocklist-port ]]; then break; fi
    sleep 0.1
done
[[ -s $work/blocklist-port ]] || die 'Локальная раздача списка TrafficGuard не запустилась.'
"$guard_bin" full -u "http://127.0.0.1:$(<"$work/blocklist-port")/antiscanner.list"
kill "$list_server"
wait "$list_server" 2>/dev/null || true
list_server=
ipv4_count=$(ipset list SCANNERS-BLOCK-V4 -terse | awk '/^Number of entries:/ {print $4}')
[[ $ipv4_count =~ ^[1-9][0-9]*$ ]] || die 'TrafficGuard не загрузил список IPv4.'
iptables -w -C INPUT -j SCANNERS-BLOCK 2>/dev/null ||
    iptables -w -C ufw-before-input -j SCANNERS-BLOCK
systemctl is-enabled --quiet antiscan-ipset-restore.service ||
    die 'Восстановление списка TrafficGuard при загрузке не настроено.'

cat >"$work/sshd.local" <<EOF
[sshd]
enabled = true
backend = systemd
port = $ssh_port
banaction = iptables-multiport
EOF
install -m 0644 "$work/sshd.local" /etc/fail2ban/jail.d/ez-x-sshd.local
systemctl enable --now fail2ban
systemctl restart fail2ban
for ((attempt = 0; attempt < 15; attempt++)); do
    if fail2ban-client status sshd >/dev/null 2>&1; then break; fi
    sleep 1
done
fail2ban-client status sshd >/dev/null || die 'Jail sshd не запустился.'

log 'Запуск EZ-X через systemd'
if ! id ez-x >/dev/null 2>&1; then
    useradd --system --user-group --no-create-home --shell /usr/sbin/nologin ez-x
fi
install -d -o ez-x -g ez-x -m 0700 "$state_dir"
install -d -m 0755 "$xray_dir" /etc/systemd/system/ez-x.service.d
install -m 0755 "$work/xray/xray" "$xray_dir/xray"
install -m 0644 "$work/xray/"*.dat "$xray_dir/"
install -m 0755 "$work/ez-x" /usr/local/bin/ez-x
install -m 0644 "$source_dir/deploy/ez-x.service" /etc/systemd/system/ez-x.service
printf '[Unit]\nWants=nginx.service\nAfter=nginx.service\n' >"$work/nginx-order.conf"
install -m 0644 "$work/nginx-order.conf" /etc/systemd/system/ez-x.service.d/nginx.conf
printf 'XRAY_LOCATION_ASSET=%s\n' "$xray_dir" >"$work/panel.env"
install -m 0600 "$work/panel.env" "$install_dir/panel.env"

if [[ ! -s $pending_password ]]; then
    openssl rand -hex 24 >"$work/password"
    install -m 0600 "$work/password" "$pending_password"
fi
password=$(<"$pending_password")
[[ $password =~ ^[a-f0-9]{48}$ ]] || die 'Не удалось прочитать начальный пароль.'
if [[ ! -e $state_dir/config.json ]]; then
    password_hash=$(printf '%s\n' "$password" | htpasswd -niBC 12 admin | cut -d: -f2)
    [[ $password_hash == '$2y$'* ]] || die 'Не удалось получить bcrypt-хеш.'
    printf '%s\n' "$password_hash" | jq --raw-input --slurp \
        --arg domain "$domain" --arg xray "$xray_dir/xray" '
        {listen: "127.0.0.1:8080", admin_username: "admin", admin_password_hash: rtrimstr("\n"),
         default_admin_password: "", secure_cookies: true, panel_domain: $domain, xray_binary: $xray}
    ' >"$work/config.json"
    install -o ez-x -g ez-x -m 0600 "$work/config.json" "$state_dir/config.json"
fi
systemctl daemon-reload
systemctl enable ez-x
systemctl restart ez-x

nginx_api() { request --noproxy '*' --connect-to "$domain:443:127.0.0.1:9443" "$@"; }
public_api() { request --noproxy '*' --resolve "$domain:443:127.0.0.1" "$@"; }
url=https://$domain
for ((attempt = 0; attempt < 15; attempt++)); do
    if nginx_api "$url/api/health" >/dev/null 2>&1; then break; fi
    sleep 1
done
printf '{"username":"admin","password":"%s"}\n' "$password" |
    nginx_api --cookie-jar "$work/cookies" --header 'Content-Type: application/json' \
        --data-binary @- "$url/api/auth/login" >/dev/null
nginx_api --cookie "$work/cookies" "$url/api/inbounds" >"$work/inbounds.json"
tag=VLESS_XHTTP_REALITY
jq -e --arg tag "$tag" '
    any(.config.inbounds[]; .tag == $tag and .port == 443 and
        .streamSettings.realitySettings.target == "127.0.0.1:9443")
' "$work/inbounds.json" >/dev/null || die 'Конфигурация входящего Xray отличается от ожидаемой.'
if ! jq -e --arg domain "$domain" --arg tag "$tag" '.profiles[$tag].sni == $domain' "$work/inbounds.json" >/dev/null; then
    jq --arg domain "$domain" --arg tag "$tag" '
        {config, profiles}
        | .profiles[$tag].sni = $domain
        | (.config.inbounds[] | select(.tag == $tag) | .streamSettings.realitySettings.serverNames) = [$domain]
    ' "$work/inbounds.json" >"$work/inbounds-patch.json"
    nginx_api --cookie "$work/cookies" --header 'Content-Type: application/json' \
        --request PUT --data-binary "@$work/inbounds-patch.json" "$url/api/inbounds" >/dev/null
fi

log 'Проверка HTTPS через Xray и статуса ноды'
for ((attempt = 0; attempt < 15; attempt++)); do
    if public_api "$url/api/health" >/dev/null 2>&1; then break; fi
    sleep 1
done
public_api "$url/api/health" >/dev/null
public_api --cookie "$work/cookies" "$url/api/nodes" |
    jq -e 'any(.nodes[]; .id == "local" and .status == "online")' >/dev/null ||
    die 'Xray не вышел в online. Проверьте journalctl -u ez-x.'

printf 'Панель: %s\nЛогин: admin\nПароль: %s\n' "$url" "$password" >"$work/access"
install -o root -g root -m 0600 "$work/access" "$access_file"
mv -T -- "$pending" "$install_dir/installed"
rm -f -- "$pending_password"
cat "$access_file"
printf '\nСохраните данные и удалите файл: sudo rm -- %s\n' "$access_file"
