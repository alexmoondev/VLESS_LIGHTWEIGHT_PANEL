#!/usr/bin/env bash
set +x
set -Eeuo pipefail
umask 077

[[ $# == 0 || ( $# == 1 && $1 == --restart ) ]] || exit 2
exec 9>/run/lock/ez-x-telegram-config.lock
flock 9

panel_config=/var/lib/ez-x/addons/telegram-bot.json
runtime=/etc/ez-x-telegram/telegram-bot.json
binary=/usr/local/bin/ez-x-telegram-bot

staged=$(mktemp /etc/ez-x-telegram/.telegram-bot.XXXXXXXX)
trap 'rm -f -- "$staged"' EXIT

# Read the panel's manifest as the panel user. Only the redacted manifest
# reaches the runtime directory.
runuser -u ez-x -- "$binary" -runtime-config -config "$panel_config" >"$staged"
"$binary" -check -config "$staged"

changed=false
if ! cmp -s -- "$staged" "$runtime"; then
    chown root:ez-x-telegram "$staged"
    chmod 0640 "$staged"
    mv -T -- "$staged" "$runtime"
    changed=true
fi
if $changed || [[ ${1:-} == --restart ]]; then
    if systemctl is-enabled --quiet ez-x-telegram-bot.service; then
        systemctl restart ez-x-telegram-bot.service
    else
        systemctl try-restart ez-x-telegram-bot.service
    fi
fi
