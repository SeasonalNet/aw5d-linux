#!/bin/sh
set -eu

if [ "$(id -u)" -ne 0 ]; then
    echo "install.sh must run as root" >&2
    exit 1
fi

cd "$(dirname "$0")"
getent group aw5d >/dev/null || groupadd --system aw5d
id -u aw5d >/dev/null 2>&1 || useradd --system --gid aw5d --home-dir /nonexistent --shell /usr/sbin/nologin aw5d

install -Dm755 aw5d.py /usr/local/bin/aw5d
install -Dm644 packaging/60-aw5d.rules /etc/udev/rules.d/60-aw5d.rules
install -Dm644 packaging/aw5d.service /etc/systemd/system/aw5d.service
if [ ! -e /etc/sysconfig/aw5d ]; then
    install -Dm644 packaging/aw5d.sysconfig /etc/sysconfig/aw5d
fi

udevadm control --reload-rules
udevadm trigger --subsystem-match=hidraw --action=change
systemctl daemon-reload
systemctl enable --now aw5d.service

echo "Installed and started aw5d.service"
