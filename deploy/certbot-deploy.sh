#!/usr/bin/env bash
set -Eeuo pipefail
umask 077

if [[ ${1:-} == --copy-only && $# == 2 ]]; then
    lineage=$2
else
    [[ -f /etc/ez-x/installed ]] || exit 0
    lineage=/etc/letsencrypt/live/$(</etc/ez-x/installed)
    [[ ${RENEWED_LINEAGE:-} == "$lineage" ]] || exit 0
    exec 9>/run/lock/ez-x-install.lock
    flock -x 9
fi

tls_dir=/etc/ez-x-tls
install -d -o root -g ez-x -m 0750 "$tls_dir"
staged=$(mktemp -d -- "$tls_dir/.renew.XXXXXXXX")
trap 'rm -f -- "$staged/fullchain.pem" "$staged/privkey.pem"; rmdir -- "$staged"' EXIT
install -o root -g ez-x -m 0640 "$lineage/fullchain.pem" "$staged/fullchain.pem"
install -o root -g ez-x -m 0640 "$lineage/privkey.pem" "$staged/privkey.pem"
cert_key=$(openssl x509 -in "$staged/fullchain.pem" -pubkey -noout)
private_pub=$(openssl pkey -in "$staged/privkey.pem" -pubout)
if [[ $cert_key != "$private_pub" ]]; then
    printf 'Сертификат и ключ Let’s Encrypt не образуют пару.\n' >&2
    exit 1
fi
mv -T -- "$staged/fullchain.pem" "$tls_dir/fullchain.pem"
mv -T -- "$staged/privkey.pem" "$tls_dir/privkey.pem"
if ! runuser -u ez-x -- test -r "$tls_dir/fullchain.pem" ||
   ! runuser -u ez-x -- test -r "$tls_dir/privkey.pem"; then
    printf 'Служба ez-x не может прочитать сертификат или ключ в %s.\n' "$tls_dir" >&2
    exit 1
fi

if [[ ${1:-} != --copy-only ]]; then
    nginx -t
    systemctl reload nginx
    if [[ -f /etc/systemd/system/ez-x.service ]]; then systemctl try-restart ez-x; fi
fi
