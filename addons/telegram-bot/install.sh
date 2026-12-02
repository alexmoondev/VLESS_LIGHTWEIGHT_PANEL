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
panel_config=$panel_addons/telegram-bot.json
binary=/usr/local/bin/ez-x-telegram-bot
unit=ez-x-telegram-bot.service
work=$(mktemp -d)
staged=
cleanup() {
    if [[ -n $staged ]]; then rm -f -- "$staged"; fi
    rm -f -- "$work/telegram-bot.json" "$work/ez-x-telegram-bot"
    rmdir -- "$work"
}
trap cleanup EXIT

if [[ $# == 0 ]]; then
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
    install -m 0644 "$source_dir/addons/telegram-bot/$unit" "/etc/systemd/system/$unit"
    systemctl daemon-reload
    runuser -u ez-x -- "$binary" -register-dir "$panel_addons"
fi

if ! runuser -u ez-x -- timeout 5 head -c 524289 -- "$panel_config" >"$work/telegram-bot.json"; then
    printf 'Сначала установите аддон командой sudo bash addons/telegram-bot/install.sh.\n' >&2
    exit 1
fi
"$binary" -check -config "$work/telegram-bot.json"

staged=$(mktemp -- "$config_dir/.telegram-bot.XXXXXXXX")
install -o root -g ez-x-telegram -m 0640 "$work/telegram-bot.json" "$staged"
mv -T -- "$staged" "$config_dir/telegram-bot.json"
staged=
if [[ $# != 0 ]]; then
    systemctl try-restart "$unit"
else
    printf 'Укажите EZ_X_TELEGRAM_TOKEN в %s/bot.env и запустите службу %s.\n' "$config_dir" "$unit"
fi
