#!/usr/bin/env bash
set +x
set -Eeuo pipefail
umask 077

die() { printf 'Ошибка: %s\n' "$*" >&2; exit 1; }
usage() {
    cat <<'EOF'
Первичная установка на Debian/Ubuntu:
  sudo bash node/install.sh DOMAIN FULLCHAIN KEY REALITY_SNI REALITY_HOST:PORT
Обновление с сохранением настроек и токена:
  sudo bash node/install.sh --update
EOF
}

if [[ ${1:-} == --help || ${1:-} == -h ]]; then usage; exit 0; fi
[[ $EUID == 0 && $(uname -s) == Linux && -d /run/systemd/system ]] ||
    die 'Запустите установщик через sudo на Linux с systemd.'
. /etc/os-release
[[ $ID == debian || $ID == ubuntu ]] || die 'Поддерживаются Debian и Ubuntu.'
for cmd in curl jq openssl unzip sha256sum flock; do
    command -v "$cmd" >/dev/null || die "Установите необходимые пакеты: curl jq openssl unzip util-linux."
done

case $(uname -m) in
    x86_64)
        arch=amd64 asset=Xray-linux-64.zip
        xray_sha=b651f7e1d9966ee2c1b1ee1bf8b52c72771824d3065dce96bbc8bcc19ed95f82
        ;;
    aarch64)
        arch=arm64 asset=Xray-linux-arm64-v8a.zip
        xray_sha=64ed6858982a7f5eb85d88b811089063bd4f17561f4c8f44e0f1dc8e6f6430be
        ;;
    *) die 'Поддерживаются amd64 и arm64.' ;;
esac

source_dir=$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")/.." && pwd)
config_dir=/etc/ez-x-node
install_dir=/usr/local/lib/ez-x-node
unit=/etc/systemd/system/ez-x-node.service
unit_dir=$unit.d
exec 9>/run/lock/ez-x-node-install.lock
flock -n 9 || die 'Установщик ноды уже запущен.'

if [[ $# == 1 && $1 == --update ]]; then
    if [[ ! -f $config_dir/node.env || ! -f $config_dir/tls.conf ]]; then
        if [[ -f /etc/ez-x/installed && ! -e $config_dir/node.env && ! -e $config_dir/tls.conf ]]; then
            die 'На этом сервере установлена основная панель EZ-X. Для её обновления выполните sudo bash deploy/install.sh --update.'
        fi
        die 'Отсутствуют файлы установки удалённой ноды. Первичная установка описана в node/README.md.'
    fi
elif [[ $# == 5 ]]; then
    command -v ss shuf >/dev/null || die 'Установите необходимые пакеты: iproute2 coreutils.'
    domain=$1
    cert=$2
    key=$3
    reality_sni=$4
    reality_target=$5
    label='[a-z0-9]([a-z0-9-]*[a-z0-9])?'
    hostname="^${label}(\.${label})+$"
    [[ $domain =~ $hostname && $reality_sni =~ $hostname ]] ||
        die 'Укажите домен ноды и REALITY SNI строчными латинскими буквами.'
    [[ $reality_target =~ ^[a-zA-Z0-9.:-]+:[0-9]{1,5}$ ]] || die 'Укажите REALITY-цель в виде HOST:PORT.'
    [[ $cert =~ ^/[a-zA-Z0-9_./-]+$ && $key =~ ^/[a-zA-Z0-9_./-]+$ && -r $cert && -r $key ]] ||
        die 'Укажите абсолютные пути к читаемым fullchain и приватному ключу.'
    LC_ALL=C openssl x509 -in "$cert" -noout -checkhost "$domain" | grep -Fq 'does match' ||
        die 'Сертификат должен соответствовать домену ноды.'
    [[ ! -f $config_dir/node.env ]] ||
        die 'Настройки ноды уже существуют. Для обновления выполните sudo bash node/install.sh --update.'
    free_port() {
        local transport=$1 skip=${2:-} skip_other=${3:-} candidate candidates sockets
        candidates=$(shuf -i 3000-3999) || die 'Не удалось выбрать случайный порт.'
        while IFS= read -r candidate; do
            [[ $candidate != "$skip" && $candidate != "$skip_other" && $candidate != 3659 ]] || continue
            sockets=$(ss -H -an"$transport" "sport = :$candidate") || die 'Не удалось проверить занятые порты.'
            if [[ -z $sockets ]]; then
                printf '%s\n' "$candidate"
                return
            fi
        done <<< "$candidates"
        die 'Нет свободного порта в диапазоне 3000–3999.'
    }
    api_port=$(free_port t) || exit 1
    vless_port=$(free_port t "$api_port") || exit 1
    hysteria_port=$(free_port u "$api_port" "$vless_port") || exit 1
    printf 'Порты ноды: HTTPS API %s/tcp, VLESS %s/tcp, Hysteria2 %s/udp.\n' "$api_port" "$vless_port" "$hysteria_port"
else
    usage
    exit 1
fi

work=$(mktemp -d)
trap 'rm -rf -- "$work"' EXIT
download() { curl --proto '=https' --proto-redir '=https' --fail --silent --show-error --location --retry 2 "$1" -o "$2"; }
verify_sha() { printf '%s  %s\n' "$1" "$2" | sha256sum --check --status; }

go_version=$(awk '$1 == "go" { print $2; exit }' "$source_dir/backend/go.mod")
[[ $go_version =~ ^[0-9]+\.[0-9]+\.[0-9]+$ ]] || die 'В backend/go.mod отсутствует версия Go.'
if command -v go >/dev/null && [[ $(GOTOOLCHAIN=local go env GOVERSION) == "go$go_version" ]]; then
    go_bin=$(command -v go)
else
    archive=go$go_version.linux-$arch.tar.gz
    download 'https://go.dev/dl/?mode=json&include=all' "$work/go-releases.json"
    go_sha=$(jq -er --arg name "$archive" '.[] | .files[] | select(.filename == $name) | .sha256' "$work/go-releases.json")
    [[ $go_sha =~ ^[0-9a-f]{64}$ ]] || die 'Не найдена контрольная сумма Go.'
    download "https://go.dev/dl/$archive" "$work/go.tar.gz"
    verify_sha "$go_sha" "$work/go.tar.gz" || die 'SHA256 архива Go не совпала.'
    tar -xzf "$work/go.tar.gz" -C "$work"
    go_bin=$work/go/bin/go
fi
GOTOOLCHAIN=local CGO_ENABLED=0 "$go_bin" -C "$source_dir/backend" build -mod=readonly -trimpath -ldflags='-s -w' -o "$work/ez-x-node" ./cmd/node
download "https://github.com/XTLS/Xray-core/releases/download/v26.11.9/$asset" "$work/xray.zip"
verify_sha "$xray_sha" "$work/xray.zip" || die 'SHA256 архива Xray не совпала.'
unzip -q "$work/xray.zip" xray geoip.dat geosite.dat -d "$work"

install -d -m 0700 "$config_dir"
install -d -m 0755 "$install_dir"
for file in ez-x-node xray geoip.dat geosite.dat; do
    mode=0644
    [[ $file != ez-x-node && $file != xray ]] || mode=0755
    install -m "$mode" "$work/$file" "$install_dir/.$file.new"
    mv -f -- "$install_dir/.$file.new" "$install_dir/$file"
done
if [[ $# == 5 ]]; then
    token=$(openssl rand -hex 32)
    cat >"$config_dir/tls.conf" <<EOF
[Service]
LoadCredential=tls.crt:$cert
LoadCredential=tls.key:$key
EOF
    cat >"$config_dir/.node.env.new" <<EOF
PLP_NODE_TOKEN=$token
PLP_NODE_DOMAIN=$domain
PLP_NODE_REALITY_SNI=$reality_sni
PLP_NODE_REALITY_TARGET=$reality_target
PLP_NODE_LISTEN=:$api_port
PLP_NODE_VLESS_PORT=$vless_port
PLP_NODE_HYSTERIA_PORT=$hysteria_port
EOF
    mv -f -- "$config_dir/.node.env.new" "$config_dir/node.env"
fi
install -m 0644 "$source_dir/node/ez-x-node.service" "$unit"
install -d -m 0755 "$unit_dir"
install -m 0644 "$config_dir/tls.conf" "$unit_dir/tls.conf"
systemctl daemon-reload
systemctl enable ez-x-node.service
systemctl restart ez-x-node.service

domain=$(sed -n 's/^PLP_NODE_DOMAIN=//p' "$config_dir/node.env")
api_listen=$(sed -n 's/^PLP_NODE_LISTEN=//p' "$config_dir/node.env")
api_port=${api_listen##*:}
api_port=${api_port:-8443}
if [[ -f /var/lib/ez-x-node/api-port ]]; then
    api_port=$(</var/lib/ez-x-node/api-port)
fi
sed -n 's/^PLP_NODE_TOKEN=/Authorization: Bearer /p' "$config_dir/node.env" >"$work/header"
for ((attempt=0; attempt<15; attempt++)); do
    if curl --noproxy '*' --silent --fail --max-time 2 --resolve "$domain:$api_port:127.0.0.1" \
        -H "@$work/header" "https://$domain:$api_port/v1/config" |
        jq -e '.core.state == "online"' >/dev/null; then
        printf '\nАдрес API ноды: https://%s:%s\nТокен: ' "$domain" "$api_port"
        sed -n 's/^PLP_NODE_TOKEN=//p' "$config_dir/node.env"
        exit 0
    fi
    sleep 1
done
die 'HTTPS API или Xray не вышли в online. Проверьте journalctl -u ez-x-node и повторите с --update.'
