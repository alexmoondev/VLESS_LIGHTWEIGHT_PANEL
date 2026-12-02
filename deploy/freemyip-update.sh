#!/usr/bin/env bash
set -euo pipefail

if ! response=$(curl --disable --proto '=https' --fail --silent --show-error \
    --connect-timeout 10 --max-time 30 --config "$1" --data-urlencode "$2" 2>/dev/null) ||
    [[ ${response%$'\r'} != OK ]]; then
    printf 'FreeMyIP did not confirm the DNS update.\n' >&2
    exit 1
fi
