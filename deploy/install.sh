#!/usr/bin/env bash
set +x
set -Eeuo pipefail
umask 077

use_color() { [[ -t 1 && ${TERM:-} != dumb && ! -v NO_COLOR ]]; }
message() {
    local color=$1 ending=$2
    shift 2
    if use_color; then
        printf '\033[%sm%s\033[0m' "$color" "ezx-install :: $*"
    else
        printf '%s' "ezx-install :: $*"
    fi
    printf '%b' "$ending"
}
log() { message 96 '\n' "$@"; }
success() { message 92 '\n' "$@"; }
error() { message 91 '\n' "$@" >&2; }
die() { error "$@"; exit 1; }
prompt() {
    message 96 ' » ' "$1"
    shift
    read -r "$@" || die 'Ввод прерван.'
}

banner() {
    local art
    art=$(cat <<'ART'
\e[0;37m \e[0;97m▄▀▀\e[0;37m▀\e[0;96m▀▀▄\e[0;37m   \e[0;97m▄▀\e[0;96m▀▀▀▀▄\e[0;37m  \e[0;97m█▀\e[0;97;46m▓\e[0;37m   \e[0;97;46m▒\e[0;96m▄\e[0;37m \e[0m
\e[0;97;46m▓\e[0;37m \e[0;90m▄\e[0;36m▀▀▀▄\e[0;37m \e[0;96;46m▒\e[0;37m \e[0;97;47m▓\e[0;37m \e[0;90m▄▀\e[0;36m▀▀▄\e[0;37m \e[0;96;46m▓\e[0;37m \e[0;97;46m▓\e[0;37m \e[0;97;46m░\e[0;37m   \e[0;97;46m░\e[0;37m \e[0;96;46m▒\e[0m
\e[0;97;47m▒\e[0;37m \e[0;36m▓▄\e[0;96m▄\e[0;37m \e[0;96;46m░\e[0;36m▄\e[0;96;46m░\e[0;37m \e[0;36m▀▀▀\e[0;37m ▄\e[0;96m▀\e[0;37m \e[0;36m▄▀\e[0;37m \e[0;97;47m▒\e[0;37m \e[0;36;46m▒\e[0;37m  \e[0;96m▄▀\e[0;37m \e[0;96;46m░\e[0m
\e[0;97;46m▒\e[0;37m \e[0;37;46m░▒▒\e[0;90m▌\e[0;37m      \e[0;97m▄▀\e[0;37m \e[0;90m▄\e[0;36m▀\e[0;37m   \e[0;36m▀▄\e[0;37m ▀\e[0;96m▀\e[0;37m \e[0;36m▄▀\e[0;37m \e[0m
\e[0;96m█\e[0;37m \e[0;36;46m▓\e[0;37m   \e[0;97;46m▓\e[0;37m▀\e[0;36;46m▓\e[0;37m \e[0;96m▄\e[0;37m▀ \e[0;36m▄\e[0;90m▀\e[0;37m \e[0;97m▄\e[0;37m▄\e[0;96m▄\e[0;37m \e[0;96;46m▒\e[0;37m \e[0;36m▄▀▀▄\e[0;37m \e[0;36m▀▄\e[0m
\e[0;96m█\e[0;37m \e[0;36m▀▄▄\e[0;96m▄\e[0;37m▀ \e[0;36;46m░\e[0;37m \e[0;96m█\e[0;37m \e[0;36m▀▄\e[0;96m▄\e[0;37m▄▀ \e[0;36;46m░\e[0;37m \e[0;96m█\e[0;37m \e[0;36m█\e[0;37m   \e[0;96;46m▒\e[0;37m \e[0;36;46m▒\e[0m
\e[0;37m \e[0;96m▀▄▄▄\e[0;36m▄▄▀\e[0;37m   \e[0;36m▀▄▄▄▄▄▀\e[0;37m  \e[0;96m█\e[0;36m▀\e[0;37m    \e[0;36m▀▄\e[0;36;46m░\e[0m
ART
)
    if use_color; then
        printf '%b\n\n' "$art"
    else
        printf '%s\n\n' "$art" | sed -E 's/\\e\[[0-9;]+m//g'
    fi
}

[[ $# -le 1 ]] || die 'Используйте --help.'
mode=${1:-install}
case $mode in
    --help|-h)
        log 'Установка и обновление EZ-X на Debian/Ubuntu с systemd'
        log 'sudo --preserve-env=SSH_CONNECTION bash deploy/install.sh'
        log 'sudo bash deploy/install.sh --update'
        log 'sudo bash deploy/install.sh --sync-certificates'
        log 'По умолчанию сборка ведётся в /var/tmp. Чтобы выбрать другой каталог, задайте TMPDIR.'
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
port_file=$install_dir/panel-port
freemyip_config=$install_dir/freemyip.curl
freemyip_updater=$install_dir/freemyip-update.sh

panel_port() {
    local port=443
    if [[ -f $port_file ]]; then
        port=$(<"$port_file")
        [[ $port =~ ^[1-9][0-9]{3,4}$ && $port -ge 1024 && $port -le 65535 ]] ||
            die "Некорректный порт панели в $port_file."
    fi
    printf '%s\n' "$port"
}

panel_url() {
    local port=$2
    if [[ $port == 443 ]]; then
        printf 'https://%s' "$1"
    else
        printf 'https://%s:%s' "$1" "$port"
    fi
}

if [[ $mode != install ]]; then
    [[ -f $install_dir/installed && -f $install_dir/panel.env &&
        -f $state_dir/config.json && -f $state_dir/panel-state.json ]] ||
        die 'Нужны данные установки EZ-X, созданные deploy/install.sh.'
    if [[ $mode == --sync-certificates && ! -f $panel_unit ]]; then
        die 'Сначала восстановите службу командой deploy/install.sh --update.'
    fi
elif [[ -f $install_dir/installed ]]; then
    rm -f -- "$pending" "$pending_password"
    port=$(panel_port) || exit 1
    log "Панель EZ-X уже установлена. Адрес $(panel_url "$(<"$install_dir/installed")" "$port")/panel/"
    log 'Команда обновления панели — sudo bash deploy/install.sh --update'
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
        banner
        for path in "$install_dir" /etc/ez-x-tls "$state_dir" "$site" "$access_file" "$guard_bin" \
            "$panel_binary" "$xray_dir" "$panel_unit" \
            /etc/systemd/system/ez-x.service.d /etc/fail2ban/jail.d/ez-x-sshd.local \
            /etc/letsencrypt/renewal-hooks/deploy/ez-x-nginx /etc/systemd/system/antiscan-ipset-restore.service \
            /etc/ipset.conf /etc/systemd/system/ez-x-freemyip.service /etc/systemd/system/ez-x-freemyip.timer; do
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
staged_install=
update_pending=false
cleanup() {
    local result=$?
    if [[ -n $list_server ]]; then kill "$list_server" 2>/dev/null || true; fi
    if [[ -n $staged_install ]]; then
        rm -f -- "$staged_install/install-domain"
        rmdir -- "$staged_install" 2>/dev/null || true
    fi
    if (( result != 0 )); then
        error 'Свободное место и inode на файловых системах установщика'
        df -hP -- "$work" /etc /usr/local /var /var/cache/apt /var/lib/apt /opt >&2 || true
        df -iP -- "$work" /etc /usr/local /var /var/cache/apt /var/lib/apt /opt >&2 || true
    fi
    if $update_pending && ! rollback_update; then
        error "Откат не завершён. Резервная копия доступна в $work/backup."
        exit 1
    fi
    rm -rf -- "$work"
    return "$result"
}
trap cleanup EXIT
trap 'exit 130' INT
trap 'exit 143' TERM
trap 'error "Операция прервана на строке $LINENO. После устранения причины запустите скрипт повторно."' ERR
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

install_port_control() {
    install -d -m 0755 /usr/local/lib/ez-x
    install_atomic "$source_dir/deploy/panel-port.py" /usr/local/lib/ez-x/panel-port.py 0644
    for extension in service path; do
        install_atomic "$source_dir/deploy/ez-x-port.$extension" "/etc/systemd/system/ez-x-port.$extension" 0644
    done
    python3 /usr/local/lib/ez-x/panel-port.py --initialize
    systemctl daemon-reload
    systemctl enable --now ez-x-port.path
}

write_self_sni_location() {
    cat <<'NGINX'
    location = / {
        proxy_pass http://127.0.0.1:61337;
        proxy_set_header Host $host;
        proxy_set_header X-Forwarded-Proto http;
    }
NGINX
}

enable_http_self_sni() {
    local domain=$1
    [[ -f $site && ! -L $site ]] || return 0
    if ! awk -v redirect="        return 301 https://$domain\$request_uri;" '
        /^    listen 80;$/ { in_http=1 }
        in_http && /^    location = \/ \{/ { root=1 }
        in_http && /^        root \/var\/www\/ez-x-acme;$/ { acme=1 }
        in_http && $0 == redirect { default_redirect=1 }
        in_http && /^}/ { in_http=0 }
        /^        proxy_pass http:\/\/127\.0\.0\.1:61337;$/ { backend=1 }
        END { exit !(acme && backend && default_redirect && !root) }
    ' "$site"; then
        return 0
    fi

    log 'Включение страницы Self-SNI на порту 80'
    cp -p -- "$site" "$work/backup/nginx.conf" || return 1
    write_self_sni_location >"$work/self-sni-location" || return 1
    sed "/^    listen 80;$/r $work/self-sni-location" "$site" >"$work/self-sni-nginx" || return 1
    install_atomic "$work/self-sni-nginx" "$site" 0644 || return 1
    update_nginx_changed=true
    local headers attempt
    if nginx -t && systemctl reload nginx; then
        for ((attempt = 0; attempt < 10; attempt++)); do
            if headers=$(request --noproxy '*' --max-time 3 --resolve "$domain:80:127.0.0.1" \
                --dump-header - --output /dev/null "http://$domain/" 2>/dev/null) &&
                grep -qi '^Content-Security-Policy: sandbox;' <<<"$headers"; then
                return 0
            fi
            sleep 1
        done
    fi
    return 1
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
    if $update_nginx_changed; then
        install_atomic "$work/backup/nginx.conf" "$site" 0644 && systemctl reload nginx || return 1
    fi
}

update_panel() {
    local listen domain port url lineage scheme=http check_public=false managed_tls=false
    local -a local_tls=()
    listen=$(jq -er '.listen | strings | select(length > 0)' "$state_dir/config.json")
    case $listen in
        0.0.0.0:*|:*) listen=127.0.0.1:${listen##*:} ;;
        '[::]:'*) listen="[::1]:${listen##*:}" ;;
    esac
    domain=$(<"$install_dir/installed")
    port=$(panel_port) || exit 1
    url=$(panel_url "$domain" "$port")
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

    local -a public_check=(--noproxy '*' --max-time 3 --resolve "$domain:$port:127.0.0.1"
        "$url/api/health")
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
    update_nginx_changed=false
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
        success "Сертификаты подготовлены в $managed_tls_dir. Служба EZ-X остановлена."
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
            if [[ $mode == --update ]]; then
                enable_http_self_sni "$domain" || die 'Не удалось настроить Self-SNI по HTTP.'
                if [[ -f $site ]]; then install_port_control; fi
            fi
            update_pending=false
            if [[ $mode == --update ]]; then
                success "EZ-X обновлён. Панель доступна по адресу $url/panel/"
            else
                success "Сертификаты готовы — $managed_tls_dir/fullchain.pem и $managed_tls_dir/privkey.pem"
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

choose_port() {
    local candidate listeners candidates
    candidates=$(shuf -i 2000-2099) || die 'Не удалось выбрать случайный порт.'
    while IFS= read -r candidate; do
        # Browsers block port 2049 for HTTP(S) under the Fetch standard.
        [[ $candidate != 2049 && $candidate != "$ssh_port" ]] || continue
        listeners=$(ss -H -ltn "sport = :$candidate") || die 'Не удалось проверить занятые TCP-порты.'
        if [[ -z $listeners ]]; then
            printf '%s\n' "$candidate"
            return
        fi
    done <<<"$candidates"
    die 'В диапазоне 2000–2099 нет свободного TCP-порта для панели.'
}

configure_freemyip() {
    local token config=$freemyip_config updater=$source_dir/deploy/freemyip-update.sh
    if [[ ! -f $config ]] || ! bash "$updater" "$config" "myip=$public_ip" 2>/dev/null; then
        log "Откройте https://freemyip.com/ и получите токен для $domain."
        prompt 'Токен FreeMyIP' -s token
        printf '\n'
        [[ $token =~ ^[A-Za-z0-9._~-]+$ ]] || die 'Проверьте формат токена FreeMyIP.'
        config=$work/freemyip.curl
        printf 'url = "https://freemyip.com/update"\ndata-urlencode = "domain=%s"\ndata-urlencode = "token=%s"\n' \
            "$domain" "$token" >"$config"
        bash "$updater" "$config" "myip=$public_ip" 2>/dev/null ||
            die 'FreeMyIP не подтвердил обновление. Проверьте домен, токен и доступ к сервису.'
        install_atomic "$config" "$freemyip_config" 0600
    fi
    bash "$updater" "$freemyip_config" a_record=on 2>/dev/null &&
        bash "$updater" "$freemyip_config" aaaa_record=off 2>/dev/null ||
        die 'FreeMyIP не подтвердил настройку DNS-записей A и AAAA.'
}

enable_freemyip_timer() {
    install_atomic "$source_dir/deploy/freemyip-update.sh" "$freemyip_updater" 0700
    cat >"$work/ez-x-freemyip.service" <<EOF
[Unit]
Description=Refresh EZ-X FreeMyIP DNS
Wants=network-online.target
After=network-online.target

[Service]
Type=oneshot
ExecStart=/bin/bash $freemyip_updater $freemyip_config myip=$public_ip
EOF
    cat >"$work/ez-x-freemyip.timer" <<'EOF'
[Unit]
Description=Refresh EZ-X FreeMyIP DNS daily

[Timer]
OnCalendar=daily
Persistent=true

[Install]
WantedBy=timers.target
EOF
    install_atomic "$work/ez-x-freemyip.service" /etc/systemd/system/ez-x-freemyip.service 0644
    install_atomic "$work/ez-x-freemyip.timer" /etc/systemd/system/ez-x-freemyip.timer 0644
    systemctl daemon-reload
    systemctl enable --now ez-x-freemyip.timer
}

log 'Установка системных зависимостей'
apt-get update
apt-get install -y --no-install-recommends ca-certificates curl dnsutils git iproute2 jq \
    openssl python3 unzip xz-utils apache2-utils

prompt 'Email для Let’s Encrypt' email
[[ $email =~ ^[^[:space:]@]+@[^[:space:]@]+\.[^[:space:]@]+$ ]] || die 'Проверьте email.'
prompt 'Публичный IPv4 VPS' public_ip
python3 -c 'import ipaddress, sys; ip = ipaddress.IPv4Address(sys.argv[1]); sys.exit(not ip.is_global or ip.is_multicast)' "$public_ip" ||
    die 'Укажите публичный IPv4.'

label='[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?'
provider=own
port=
if [[ -f $pending ]]; then
    read -r domain provider port <"$pending"
    provider=${provider:-own}
    log "Продолжение установки для $domain."
else
    log '1. Свой домен'
    log '2. AgentDomains (agentdomains.co)'
    log '3. FreeMyIP (freemyip.com)'
    prompt 'Способ настройки домена [1]' choice
    case ${choice:-1} in
        1) prompt 'Полное DNS-имя панели' domain ;;
        2|3)
            prompt 'Имя поддомена' name
            name=${name,,}
            [[ $name =~ ^$label$ ]] || die 'Проверьте имя поддомена.'
            if [[ $choice == 2 ]]; then
                provider=agentdomains
                domain=$name.agentdomains.co
            else
                provider=freemyip
                domain=$name.freemyip.com
            fi
            ;;
        *) die 'Выберите 1, 2 или 3.' ;;
    esac
fi
domain=${domain,,}
[[ ${#domain} -le 253 && $domain =~ ^($label\.)+$label$ && ! $domain =~ ^[0-9.]+$ ]] ||
    die 'Укажите DNS-имя без схемы и порта.'
if [[ -z $port ]]; then
    port=$(choose_port) || exit 1
fi
[[ $port =~ ^20[0-9]{2}$ && $port != "$ssh_port" ]] || die 'Сохранённый порт панели некорректен или совпадает с текущим портом SSH.'
url=$(panel_url "$domain" "$port")
log "HTTPS-порт панели — $port/tcp. Разрешите его во внешнем firewall VPS."
printf '%s %s %s\n' "$domain" "$provider" "$port" >"$work/install-domain"
if [[ -f $pending ]]; then
    install_atomic "$work/install-domain" "$pending" 0600
else
    staged_install=$(mktemp -d -- "${install_dir}.XXXXXXXX")
    install -m 0600 "$work/install-domain" "$staged_install/install-domain"
    mv -T -- "$staged_install" "$install_dir"
    staged_install=
fi

if [[ $provider == freemyip ]]; then
    log 'Настройка DNS FreeMyIP'
    configure_freemyip
fi

if ! dns_ready; then
    if [[ $provider == agentdomains ]]; then
        install_go
        GOBIN="$work" run_go install github.com/tashfeenahmed/AgentDomains/cmd/agentdomains@latest
        # CLI may need email verification or an existing claim may need an edit.
        if ! "$work/agentdomains" claim "${domain%.agentdomains.co}" --email "$email" --domain agentdomains.co \
            --type A --content "$public_ip" >"$work/agentdomains.log" 2>&1; then
            log 'Проверьте письмо AgentDomains для нового имени или A-запись существующего имени.'
        fi
    fi
    if [[ $provider != freemyip ]]; then
        log "Для $domain настройте публичную A-запись $public_ip без проксирования и уберите AAAA."
        prompt 'После настройки DNS нажмите Enter' _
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

log 'Настройка UFW и SSH'
apt-get install -y --no-install-recommends ufw ipset iptables nginx certbot fail2ban python3-systemd
ufw prepend allow "$ssh_port/tcp" comment 'EZ-X SSH'
ufw allow 80/tcp comment 'EZ-X ACME'
ufw allow 4443/udp comment 'EZ-X Hysteria2'
ufw allow 443/tcp comment 'EZ-X HTTPS and Xray'
ufw allow "$port/tcp" comment 'EZ-X panel HTTPS'
if [[ $(ufw status) == 'Status: inactive' ]]; then
    ufw --force enable
fi

log 'Выпуск сертификата Let’s Encrypt'
install -d -m 0755 "$acme_dir"
cat >"$work/http.conf" <<EOF
server {
    listen 80;
    server_name $domain;
$(write_self_sni_location)
    location ^~ /.well-known/acme-challenge/ {
        root $acme_dir;
        try_files \$uri =404;
    }
    location = /panel {
        return 301 $url/panel/\$is_args\$args;
    }
    location /panel/ {
        return 301 $url\$request_uri;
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
write_tls_server() {
    local address=$1
    printf '\nserver {\n'
    if dpkg --compare-versions "$nginx_version" ge 1.25.1; then
        printf '    listen %s ssl;\n    http2 on;\n' "$address"
    else
        printf '    listen %s ssl http2;\n' "$address"
    fi
    cat <<EOF
    server_name $domain;
    ssl_protocols TLSv1.2 TLSv1.3;
    ssl_certificate $cert_dir/fullchain.pem;
    ssl_certificate_key $cert_dir/privkey.pem;
    access_log off;
    proxy_set_header Host \$http_host;
    proxy_set_header X-Forwarded-Proto https;
EOF
    cat
    printf '}\n'
}
{
    cat "$work/http.conf"
    write_tls_server 127.0.0.1:9443 <<'NGINX'
    location = / {
        proxy_pass http://127.0.0.1:61337;
    }
    location = /api/health {
        proxy_pass http://127.0.0.1:61337;
    }
    location ^~ /sub/ {
        proxy_pass http://127.0.0.1:61337;
    }
    location / {
        return 404;
    }
NGINX
    write_tls_server "$port" <<'NGINX'
    location / {
        proxy_pass http://127.0.0.1:61337;
    }
NGINX
} >"$work/nginx.conf"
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

panel_api() { request --noproxy '*' --resolve "$domain:$port:127.0.0.1" "$@"; }
public_api() { request --noproxy '*' --resolve "$domain:443:127.0.0.1" "$@"; }
for ((attempt = 0; attempt < 15; attempt++)); do
    if panel_api "$url/api/health" >/dev/null 2>&1; then break; fi
    sleep 1
done
printf '{"username":"admin","password":"%s"}\n' "$password" |
    panel_api --cookie-jar "$work/cookies" --header 'Content-Type: application/json' \
        --data-binary @- "$url/api/auth/login" >/dev/null
jq -n --arg domain "$domain" '{domain:$domain, certificate_path:"/etc/ez-x-tls/fullchain.pem", private_key_path:"/etc/ez-x-tls/privkey.pem"}' |
    panel_api --cookie "$work/cookies" --header 'Content-Type: application/json' --request PUT --data-binary @- "$url/api/settings" >/dev/null
panel_api --cookie "$work/cookies" "$url/api/inbounds" >"$work/inbounds.json"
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
    panel_api --cookie "$work/cookies" --header 'Content-Type: application/json' \
        --request PUT --data-binary "@$work/inbounds-patch.json" "$url/api/inbounds" >/dev/null
fi

log 'Проверка HTTPS через Xray и статуса ноды'
public_url=$(panel_url "$domain" 443)
for ((attempt = 0; attempt < 15; attempt++)); do
    if public_api "$public_url/api/health" >/dev/null 2>&1; then break; fi
    sleep 1
done
public_api "$public_url/api/health" >/dev/null
request --noproxy '*' --resolve "$domain:80:127.0.0.1" "http://$domain/" >/dev/null
panel_api "$url/panel/" >/dev/null
panel_api --cookie "$work/cookies" "$url/api/nodes" |
    jq -e 'any(.nodes[]; .id == "local" and .status == "online")' >/dev/null ||
    die 'Xray не вышел в online. Проверьте journalctl -u ez-x.'

printf 'Панель: %s/panel/\nЛогин: admin\nПароль: %s\n' "$url" "$password" >"$work/access"
install -o root -g root -m 0600 "$work/access" "$access_file"
if [[ $provider == freemyip ]]; then enable_freemyip_timer; fi
printf '%s\n' "$port" >"$work/panel-port"
install_atomic "$work/panel-port" "$port_file" 0600
printf '%s\n' "$domain" >"$work/installed"
install_atomic "$work/installed" "$install_dir/installed" 0600
install_port_control
rm -f -- "$pending" "$pending_password"
success 'Установка EZ-X завершена.'
while IFS= read -r line; do success "$line"; done <"$access_file"
log "Сохраните данные и удалите файл командой sudo rm -- $access_file"
