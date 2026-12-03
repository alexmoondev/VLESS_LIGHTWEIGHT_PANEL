#!/usr/bin/env bash
set -euo pipefail

if [[ ${1:-} == --help ]]; then
    printf 'Установка и обновление: sudo bash install.sh\nУдаление: sudo bash install.sh --uninstall\n'
    exit 0
fi
[[ $# == 0 || ( $# == 1 && $1 == --uninstall ) ]] || exit 2
[[ $EUID == 0 ]] || { printf 'Запустите установщик через sudo.\n' >&2; exit 1; }

addon_id=hello-world
state_dir=/var/lib/ez-x
addon_dir=$state_dir/addons
[[ -d $state_dir ]] && id ez-x >/dev/null 2>&1 || {
    printf 'Сначала установите EZ-X.\n' >&2
    exit 1
}
[[ ! -L $addon_dir ]] || { printf 'Каталог аддонов должен быть обычной папкой.\n' >&2; exit 1; }

if [[ ${1:-} == --uninstall ]]; then
    rm -f -- "$addon_dir/$addon_id.json" "$addon_dir/$addon_id.html"
    exit 0
fi

source_dir=$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd)
if [[ ! -d $addon_dir ]]; then
    install -d -o ez-x -g ez-x -m 0700 "$addon_dir"
fi
staged=$(mktemp -d -- "$addon_dir/.$addon_id.XXXXXXXX")
trap 'rm -f -- "$staged/$addon_id.html" "$staged/$addon_id.json"; rmdir -- "$staged"' EXIT

install -m 0644 -- "$source_dir/$addon_id.html" "$staged/$addon_id.html"
install -m 0644 -- "$source_dir/$addon_id.json" "$staged/$addon_id.json"
mv -T -- "$staged/$addon_id.html" "$addon_dir/$addon_id.html"
mv -T -- "$staged/$addon_id.json" "$addon_dir/$addon_id.json"
printf 'Аддон установлен. Откройте раздел «Аддоны» в панели EZ-X.\n'
