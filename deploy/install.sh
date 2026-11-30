#!/usr/bin/env bash
set +x
set -Eeuo pipefail
umask 077

die() { printf 'Ошибка: %s\n' "$*" >&2; exit 1; }
log() { printf '\n==> %s\n' "$*"; }

[[ $# -le 1 ]] || die 'Используйте --help.'
mode=${1:-install}
case $mode in
    --help|-h)
        printf 'Установка и обновление EZ-X на Debian/Ubuntu с systemd:\n'
        printf '  sudo --preserve-env=SSH_CONNECTION bash deploy/install.sh\n'
        printf '  sudo bash deploy/install.sh --update\n'
        printf '  sudo bash deploy/install.sh --sync-certificates\n'
        printf 'По умолчанию сборка ведётся в /var/tmp. Чтобы выбрать другой каталог, задайте TMPDIR.\n'
        exit 0
        ;;
    install|--update|--sync-certificates) ;;
    *) die 'Используйте --help.' ;;
esac
[[ $EUID == 0 && $(uname -s) == Linux && -d /run/systemd/system ]] ||
    die 'Запустите скрипт с sudo на Linux с systemd.'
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
panel_binary=/usr/local/bin/ez-x
panel_unit=/etc/systemd/system/ez-x.service

exec 9>/run/lock/ez-x-install.lock
flock -n 9 || die 'Установка, обновление или удаление EZ-X уже выполняется.'
pending=$install_dir/install-domain
pending_password=$install_dir/install-password
if [[ $mode != install ]]; then
    [[ -f $install_dir/installed && -f $install_dir/panel.env &&
        -f $state_dir/config.json && -f $state_dir/panel-state.json ]] ||
        die 'Нужны данные установки EZ-X, созданные deploy/install.sh.'
    if [[ $mode == --sync-certificates && ! -f $panel_unit ]]; then
        die 'Сначала восстановите службу командой deploy/install.sh --update.'
    fi
elif [[ -f $install_dir/installed ]]; then
    rm -f -- "$pending_password"
    printf 'Для https://%s сохранена установка основной панели EZ-X.\n' "$(<"$install_dir/installed")"
    printf 'Команда обновления панели: sudo bash deploy/install.sh --update\n'
    exit 0
fi

if [[ $mode == install ]]; then
    [[ -t 0 ]] || die 'Нужен интерактивный SSH-сеанс.'
    read -r ssh_peer _ _ ssh_port <<< "${SSH_CONNECTION:-}"
    [[ ${ssh_port:-} =~ ^[1-9][0-9]{0,4}$ && $ssh_port -le 65535 &&
        $ssh_port != 80 && $ssh_port != 443 && $ssh_port != 61337 && $ssh_port != 9443 ]] ||
        die 'Запустите по SSH с sudo --preserve-env=SSH_CONNECTION. Для SSH нужен отдельный порт.'
    [[ $ssh_peer =~ ^[0-9a-fA-F:.]+$ ]] || die 'Не удалось прочитать адрес SSH-клиента.'
    if [[ ! -f $pending ]]; then
        for path in "$install_dir" /etc/ez-x-tls "$state_dir" "$site" "$access_file" "$guard_bin" \
            "$panel_binary" "$xray_dir" "$panel_unit" \
            /etc/systemd/system/ez-x.service.d /etc/fail2ban/jail.d/ez-x-sshd.local \
            /etc/letsencrypt/renewal-hooks/deploy/ez-x-nginx /etc/systemd/system/antiscan-ipset-restore.service \
            /etc/ipset.conf; do
            [[ ! -e $path && ! -L $path ]] || die "Обнаружена существующая конфигурация ($path). Для новой установки используйте чистый VPS."
        done
        for port in 80 443 61337 9443; do
            listeners=$(ss -H -ltn "sport = :$port")
            [[ -z $listeners ]] || die "TCP-порт $port уже занят."
        done
    fi
    for firewall in firewalld nftables; do
        if systemctl is-active --quiet "$firewall.service"; then
            die "Обнаружен действующий $firewall. Установщик рассчитан на VPS с UFW."
        fi
    done
fi

tmp_root=$(CDPATH= cd -- "${TMPDIR:-/var/tmp}" && pwd -P) ||
    die "Временный каталог недоступен: ${TMPDIR:-/var/tmp}"
work=$(mktemp -d -- "$tmp_root/ez-x.XXXXXXXX") ||
    die "Не удалось создать рабочий каталог в $tmp_root. Проверьте свободное место и inode."
build_dir=$work/build
list_server=
update_pending=false
cleanup() {
    local result=$?
    if [[ -n $list_server ]]; then kill "$list_server" 2>/dev/null || true; fi
    if (( result != 0 )); then
        printf '\nСвободное место и inode на файловых системах установщика:\n' >&2
        df -hP -- "$work" /etc /usr/local /var /var/cache/apt /var/lib/apt /opt >&2 || true
        df -iP -- "$work" /etc /usr/local /var /var/cache/apt /var/lib/apt /opt >&2 || true
    fi
    if $update_pending && ! rollback_update; then
        printf 'Откат не завершён. Резервная копия доступна в %s.\n' "$work/backup" >&2
        exit 1
    fi
    rm -rf -- "$work"
    return "$result"
}
trap cleanup EXIT
trap 'exit 130' INT
trap 'exit 143' TERM
trap 'printf "Операция прервана на строке %s. После устранения причины можно запустить скрипт повторно.\n" "$LINENO" >&2' ERR
export DEBIAN_FRONTEND=noninteractive LC_ALL=C

request() { curl --fail --silent --show-error --connect-timeout 10 --max-time 30 "$@"; }
download() {
    request --proto '=https' --proto-redir '=https' --location \
        --retry 2 --max-time 300 --output "$2" "$1" ||
        die "Не удалось скачать $1"
}
verify_sha() { printf '%s  %s\n' "$1" "$2" | sha256sum --check --status; }

download_countries() {
    local url=https://github.com/v2fly/geoip/releases/latest/download/geoip.dat
    download "$url" "$1"
    download "$url.sha256sum" "$work/countries.sha256"
    verify_sha "$(awk 'NR == 1 {print $1}' "$work/countries.sha256")" "$1" ||
        die 'Не совпала контрольная сумма базы стран.'
}

dns_ready() {
    local ipv4 ipv6
    ipv4=$(dig @1.1.1.1 +time=2 +tries=1 +short A "$domain." |
        awk '/^[0-9]+\.[0-9]+\.[0-9]+\.[0-9]+$/ {print}' | sort -u) || return 1
    ipv6=$(dig @1.1.1.1 +time=2 +tries=1 +short AAAA "$domain.") || return 1
    [[ $ipv4 == "$public_ip" && $ipv6 != *:* ]]
}

install_go() {
    local version archive checksum
    [[ ! -x $build_dir/go/bin/go ]] || return 0
    mkdir -p "$build_dir/go-tmp"
    version=$(awk '$1 == "go" {print $2}' "$source_dir/backend/go.mod")
    [[ $version =~ ^[0-9]+\.[0-9]+\.[0-9]+$ ]] || die 'Не удалось прочитать версию Go из go.mod.'
    archive=go${version}.linux-${arch}.tar.gz
    download 'https://go.dev/dl/?mode=json&include=all' "$build_dir/go-releases.json"
    checksum=$(jq -er --arg file "$archive" '[.[].files[] | select(.filename == $file)][0].sha256' "$build_dir/go-releases.json")
    download "https://go.dev/dl/$archive" "$build_dir/$archive"
    verify_sha "$checksum" "$build_dir/$archive" || die 'SHA256 архива Go не совпала.'
    tar -xzf "$build_dir/$archive" -C "$build_dir"
    rm -f -- "$build_dir/$archive" "$build_dir/go-releases.json"
}

run_go() {
    GOCACHE="$build_dir/go-cache" GOMODCACHE="$build_dir/go-modules" GOTMPDIR="$build_dir/go-tmp" \
        "$build_dir/go/bin/go" "$@"
}

build_panel() {
    local node_url node_sha node_archive node_release node_dir
    mkdir -p "$build_dir/src/frontend" "$build_dir/src/backend/web" "$build_dir/src/docs"
    cp "$source_dir/docs/API.md" "$build_dir/src/docs/"
    node_url=https://nodejs.org/dist/latest-v22.x
    download "$node_url/SHASUMS256.txt" "$build_dir/node-shas"
    read -r node_sha node_archive < <(awk -v arch="$node_arch" '$2 ~ ("^node-v22\\.[0-9]+\\.[0-9]+-linux-" arch "\\.tar\\.xz$") {print; exit}' "$build_dir/node-shas") ||
        die 'Архив Node.js для этой архитектуры отсутствует в списке контрольных сумм.'
    node_release=${node_archive#node-}
    node_dir=$build_dir/${node_archive%.tar.xz}
    download "https://nodejs.org/dist/${node_release%-linux-*}/$node_archive" "$build_dir/$node_archive"
    verify_sha "$node_sha" "$build_dir/$node_archive" || die 'SHA256 архива Node.js не совпала.'
    tar -xJf "$build_dir/$node_archive" -C "$build_dir"
    rm -f -- "$build_dir/$node_archive" "$build_dir/node-shas"

    cp -a "$source_dir/frontend/src" "$source_dir/frontend/"*.json "$source_dir/frontend/"*.ts \
        "$source_dir/frontend/index.html" "$build_dir/src/frontend/"
    (
        cd "$build_dir/src/frontend"
        export PATH="$node_dir/bin:$PATH" npm_config_cache="$build_dir/npm-cache"
        npm ci --no-audit --no-fund
        npm run build
    )
    rm -rf -- "$node_dir" "$build_dir/npm-cache" "$build_dir/src/frontend"

    install_go
    cp -a "$source_dir/backend/cmd" "$source_dir/backend/internal" "$source_dir/backend/"go.{mod,sum} "$build_dir/src/backend/"
    cp -a "$source_dir/backend/web/web.go" "$build_dir/src/backend/web/"
    (cd "$build_dir/src/backend" && CGO_ENABLED=0 run_go build -mod=readonly -trimpath -ldflags='-s -w' -o "$work/ez-x" ./cmd/server)
    rm -rf -- "$build_dir"
}

install_atomic() {
    local input=$1 output=$2 mode=$3 staged
    staged=$(mktemp -- "${output}.XXXXXXXX") || return 1
    if ! install -m "$mode" "$input" "$staged" || ! mv -T -- "$staged" "$output"; then
        rm -f -- "$staged"
        return 1
    fi
}

managed_tls_dir=/etc/ez-x-tls
renewal_hook=/etc/letsencrypt/renewal-hooks/deploy/ez-x-nginx

provision_certificates() {
    local lineage=$1
    log 'Подготовка сертификатов для службы EZ-X'
    bash "$source_dir/deploy/certbot-deploy.sh" --copy-only "$lineage"
    install -d -m 0755 "$(dirname "$renewal_hook")"
    install_atomic "$source_dir/deploy/certbot-deploy.sh" "$renewal_hook" 0755
}

migrate_certificate_paths() {
    local domain=$1 lineage=$2 state=$state_dir/panel-state.json staged
    if ! jq -e --arg domain "$domain" --arg cert "$lineage/fullchain.pem" --arg key "$lineage/privkey.pem" \
        --arg managed_cert "$managed_tls_dir/fullchain.pem" --arg managed_key "$managed_tls_dir/privkey.pem" '
        (.domain == $domain or (.domain // "") == "") and
        ((.certificate_path // "") | IN("", $cert, $managed_cert)) and
        ((.private_key_path // "") | IN("", $key, $managed_key))
    ' "$state" >/dev/null; then
        return
    fi
    staged=$(mktemp -- "$state_dir/.cert-state.XXXXXXXX")
    if ! jq --arg cert "$managed_tls_dir/fullchain.pem" --arg key "$managed_tls_dir/privkey.pem" \
        '.certificate_path = $cert | .private_key_path = $key' "$state" >"$staged" ||
        ! chown --reference="$state" "$staged" || ! chmod --reference="$state" "$staged" ||
        ! mv -T -- "$staged" "$state"; then
        rm -f -- "$staged"
        return 1
    fi
}

rollback_update() {
    log 'Откат обновления панели'
    if $update_state_changed; then
        if [[ -f $panel_unit ]]; then systemctl stop ez-x || return 1; fi
        cp -a -- "$work/backup/config.json" "$work/backup/panel-state.json" "$state_dir/" || return 1
    fi
    if $update_files_changed; then
        if [[ -f $work/backup/ez-x-countries.dat ]]; then
            install_atomic "$work/backup/ez-x-countries.dat" "$xray_dir/ez-x-countries.dat" 0644 || return 1
        else
            rm -f -- "$xray_dir/ez-x-countries.dat" || return 1
        fi
        if [[ -f $panel_unit ]]; then
            if systemctl is-enabled --quiet ez-x; then systemctl disable ez-x || return 1; fi
        fi
        if [[ -f $work/backup/ez-x ]]; then
            install_atomic "$work/backup/ez-x" "$panel_binary" 0755 || return 1
        else
            rm -f -- "$panel_binary" || return 1
        fi
        if [[ -f $work/backup/ez-x.service ]]; then
            install_atomic "$work/backup/ez-x.service" "$panel_unit" 0644 || return 1
        else
            rm -f -- "$panel_unit" || return 1
        fi
        systemctl daemon-reload || return 1
    fi
    if $update_was_enabled; then systemctl enable ez-x || return 1; fi
    if $update_was_active; then systemctl start ez-x || return 1; fi
}

update_panel() {
    local listen domain lineage scheme=http check_public=false managed_tls=false
    local -a local_tls=()
    listen=$(jq -er '.listen | strings | select(length > 0)' "$state_dir/config.json")
    case $listen in
        0.0.0.0:*|:*) listen=127.0.0.1:${listen##*:} ;;
        '[::]:'*) listen="[::1]:${listen##*:}" ;;
    esac
    domain=$(<"$install_dir/installed")
    local probe_domain probe_port=${listen##*:}
    probe_domain=$(jq -r '.domain // empty' "$state_dir/panel-state.json")
    probe_domain=${probe_domain:-$domain}
    lineage=/etc/letsencrypt/live/$domain
    if jq -e '.direct_https == true' "$state_dir/panel-state.json" >/dev/null; then
        scheme=https
        # The local probe uses the configured panel hostname for Host and SNI.
        local_tls=(--insecure)
    fi
    if [[ $mode == --update ]]; then
        log 'Сборка новой версии EZ-X'
        build_panel
        download_countries "$work/ez-x-countries.dat"
    fi
    if [[ -s $lineage/fullchain.pem && -s $lineage/privkey.pem ]]; then
        provision_certificates "$lineage"
        managed_tls=true
    elif [[ $mode == --sync-certificates ]]; then
        die "Не найден сертификат Certbot в $lineage."
    fi

    local -a public_check=(--noproxy '*' --max-time 3 --resolve "$domain:443:127.0.0.1"
        "https://$domain/api/health")
    if request "${public_check[@]}" 2>/dev/null | jq -e '.status == "ok"' >/dev/null; then
        check_public=true
    fi

    mkdir "$work/backup"
    if [[ $mode == --update && -f $xray_dir/ez-x-countries.dat ]]; then
        cp -a -- "$xray_dir/ez-x-countries.dat" "$work/backup/"
    fi
    if [[ -f $panel_binary ]]; then cp -a -- "$panel_binary" "$work/backup/ez-x"; fi
    if [[ -f $panel_unit ]]; then cp -a -- "$panel_unit" "$work/backup/ez-x.service"; fi
    update_was_active=false
    update_was_enabled=false
    update_files_changed=false
    update_state_changed=false
    if systemctl is-enabled --quiet ez-x; then update_was_enabled=true; fi
    if systemctl is-active --quiet ez-x; then update_was_active=true; fi
    update_pending=true
    if [[ -f $panel_unit ]] || $update_was_active; then systemctl stop ez-x; fi
    cp -a -- "$state_dir/config.json" "$state_dir/panel-state.json" "$work/backup/"

    update_state_changed=true
    if $managed_tls; then migrate_certificate_paths "$domain" "$lineage"; fi
    if [[ $mode == --update ]]; then
        update_files_changed=true
        install_atomic "$work/ez-x-countries.dat" "$xray_dir/ez-x-countries.dat" 0644
        install_atomic "$work/ez-x" "$panel_binary" 0755
        install_atomic "$source_dir/deploy/ez-x.service" "$panel_unit" 0644
        systemctl daemon-reload
        systemctl enable --now ez-x
    elif $update_was_active; then
        systemctl start ez-x
    else
        update_pending=false
        printf 'Сертификаты подготовлены в %s. Служба EZ-X остановлена.\n' "$managed_tls_dir"
        return
    fi
    log 'Проверка работы панели'
    local attempt
    for ((attempt = 0; attempt < 20; attempt++)); do
        if systemctl is-active --quiet ez-x &&
            request --noproxy '*' --max-time 3 "${local_tls[@]}" --connect-to "$probe_domain:$probe_port:$listen" \
                "$scheme://$probe_domain:$probe_port/api/health" 2>/dev/null |
                jq -e '.status == "ok"' >/dev/null &&
            { ! $check_public || request "${public_check[@]}" 2>/dev/null |
                jq -e '.status == "ok"' >/dev/null; }; then
            update_pending=false
            if [[ $mode == --update ]]; then
                printf 'EZ-X обновлён. Панель доступна по адресу https://%s/panel/\n' "$domain"
            else
                printf 'Сертификаты готовы: %s/fullchain.pem и %s/privkey.pem\n' "$managed_tls_dir" "$managed_tls_dir"
            fi
            return
        fi
        sleep 1
    done
    die 'Панель не прошла проверку. Подробности доступны в journalctl -u ez-x.'
}

if [[ $mode != install ]]; then
    update_panel
    exit 0
fi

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

if ! dns_ready; then
    case $provider in
        agentdomains)
            install_go
            GOBIN="$work" run_go install github.com/tashfeenahmed/AgentDomains/cmd/agentdomains@latest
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
build_panel

download "https://github.com/XTLS/Xray-core/releases/download/v26.11.9/$xray_asset" "$work/xray.zip"
verify_sha "$xray_sha" "$work/xray.zip" || die 'SHA256 архива Xray не совпала.'
unzip -q "$work/xray.zip" xray geoip.dat geosite.dat -d "$work/xray"
rm -f -- "$work/xray.zip"
download_countries "$work/xray/ez-x-countries.dat"
download "https://github.com/dotX12/traffic-guard/releases/download/0.0.5/traffic-guard-linux-$arch" "$work/traffic-guard"
verify_sha "$guard_sha" "$work/traffic-guard" || die 'SHA256 TrafficGuard не совпала.'

if [[ ! -f $pending ]]; then
    install -d -m 0700 "$install_dir"
    printf '%s\n' "$domain" >"$pending"
fi

log 'Настройка UFW и SSH'
apt-get install -y --no-install-recommends ufw ipset iptables nginx certbot fail2ban python3-systemd
ufw prepend allow "$ssh_port/tcp" comment 'EZ-X SSH'
ufw allow 80/tcp comment 'EZ-X ACME'
ufw allow 4443/udp comment 'EZ-X Hysteria2'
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
        proxy_pass http://127.0.0.1:61337;
        proxy_set_header Host \$host;
        proxy_set_header X-Forwarded-Proto https;
    }
}
EOF
install -m 0644 "$work/nginx.conf" "$site"
nginx -t
systemctl reload nginx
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
provision_certificates "$cert_dir"
install -d -o ez-x -g ez-x -m 0700 "$state_dir"
install -d -m 0755 "$xray_dir" /etc/systemd/system/ez-x.service.d
install -m 0755 "$work/xray/xray" "$xray_dir/xray"
install -m 0644 "$work/xray/"*.dat "$xray_dir/"
install_atomic "$work/ez-x" "$panel_binary" 0755
install_atomic "$source_dir/deploy/ez-x.service" "$panel_unit" 0644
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
        {listen: "127.0.0.1:61337", admin_username: "admin", admin_password_hash: rtrimstr("\n"),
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
jq -n --arg domain "$domain" '{domain:$domain, certificate_path:"/etc/ez-x-tls/fullchain.pem", private_key_path:"/etc/ez-x-tls/privkey.pem"}' |
    nginx_api --cookie "$work/cookies" --header 'Content-Type: application/json' --request PUT --data-binary @- "$url/api/settings" >/dev/null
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

printf 'Панель: %s/panel/\nЛогин: admin\nПароль: %s\n' "$url" "$password" >"$work/access"
install -o root -g root -m 0600 "$work/access" "$access_file"
mv -T -- "$pending" "$install_dir/installed"
rm -f -- "$pending_password"
cat "$access_file"
printf '\nСохраните данные и удалите файл: sudo rm -- %s\n' "$access_file"
