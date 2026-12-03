#!/usr/bin/env bash
set -Eeuo pipefail

if [[ ${1:-} == --help || ${1:-} == -h ]]; then
    printf 'Удаляет службу и бинарник EZ-X, сохраняя данные для повторной установки.\n'
    printf '  sudo bash deploy/uninstall.sh\n'
    printf 'Для восстановления: sudo bash deploy/install.sh --update\n'
    exit 0
fi

[[ $# == 0 ]] || { printf 'Используйте --help.\n' >&2; exit 1; }
[[ $EUID == 0 && $(uname -s) == Linux && -d /run/systemd/system ]] ||
    { printf 'Запустите скрипт с sudo на Linux с systemd.\n' >&2; exit 1; }

exec 9>/run/lock/ez-x-install.lock
flock -n 9 || { printf 'Установка, обновление или удаление EZ-X уже выполняется.\n' >&2; exit 1; }

[[ -f /etc/ez-x/installed ]] ||
    { printf 'Не найдена установка, созданная deploy/install.sh.\n' >&2; exit 1; }

unit=/etc/systemd/system/ez-x.service
if [[ -f /etc/systemd/system/ez-x-port.path ]]; then
    systemctl disable --now ez-x-port.path
    systemctl stop ez-x-port.service
fi
if [[ -f $unit ]]; then
    systemctl disable --now ez-x
fi
rm -f -- "$unit" /usr/local/bin/ez-x
systemctl daemon-reload

printf 'Служба и бинарник удалены. Конфигурация и данные клиентов сохранены в /var/lib/ez-x.\n'
printf 'Чтобы снова запустить панель, выполните sudo bash deploy/install.sh --update.\n'
