#!/usr/bin/env bash
set +x
set -Eeuo pipefail
umask 077

if [[ ${1:-} == --help ]]; then
    printf 'Установка: sudo bash addons/telegram-bot/install.sh\nПрименение настроек: sudo bash addons/telegram-bot/install.sh --apply\n'
    exit 0
fi
[[ $EUID == 0 && -d /run/systemd/system ]] || { printf 'Запустите с sudo на Linux с systemd.\n' >&2; exit 1; }
[[ $# == 0 || ( $# == 1 && $1 == --apply ) ]] || exit 2
source_dir=$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")/../.." && pwd)
config_dir=/etc/ez-x-telegram
panel_addons=/var/lib/ez-x/addons
binary=/usr/local/bin/ez-x-telegram-bot
unit=ez-x-telegram-bot.service
sync_config=/usr/local/lib/ez-x/telegram-bot-sync
new_service=false
if [[ ! -e /etc/systemd/system/$unit ]]; then new_service=true; fi

if [[ $# != 0 ]]; then
    bash "$source_dir/addons/telegram-bot/sync-config.sh" --restart
    exit 0
fi

work=$(mktemp -d)
cleanup() {
    rm -f -- "$work/ez-x-telegram-bot"
    rmdir -- "$work"
}
trap cleanup EXIT

command -v go >/dev/null || { printf 'Установите Go версии из backend/go.mod.\n' >&2; exit 1; }
CGO_ENABLED=0 go -C "$source_dir/backend" build -mod=readonly -trimpath -o "$work/ez-x-telegram-bot" ./cmd/telegram-bot
if ! id ez-x-telegram >/dev/null 2>&1; then
    useradd --system --user-group --no-create-home --shell /usr/sbin/nologin ez-x-telegram
fi
install -d -o root -g ez-x-telegram -m 0750 "$config_dir"
if [[ ! -e $config_dir/bot.env ]]; then
    install -m 0600 /dev/null "$config_dir/bot.env"
fi
install -m 0755 "$work/ez-x-telegram-bot" "$binary"
install -d -m 0755 /usr/local/lib/ez-x
install -m 0755 "$source_dir/addons/telegram-bot/sync-config.sh" "$sync_config"
for service_file in "$unit" ez-x-telegram-config.service ez-x-telegram-config.path; do
    install -m 0644 "$source_dir/addons/telegram-bot/$service_file" "/etc/systemd/system/$service_file"
done
systemctl daemon-reload
runuser -u ez-x -- "$binary" -register-dir "$panel_addons"
if $new_service; then systemctl enable "$unit"; fi
"$sync_config" --restart
systemctl enable --now ez-x-telegram-config.path
printf 'Откройте настройки аддона в панели и введите токен Telegram.\n'
