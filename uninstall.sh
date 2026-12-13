#!/bin/sh
set -eu

if [ "$(id -u)" -ne 0 ]; then
    echo "uninstall.sh must run as root" >&2
    exit 1
fi

systemctl disable --now aw5d.service 2>/dev/null || :
rm -f /usr/local/bin/aw5d /etc/udev/rules.d/60-aw5d.rules /etc/systemd/system/aw5d.service
systemctl daemon-reload
udevadm control --reload-rules

echo "Removed AW5D program, udev rule, and service. Preserved /etc/sysconfig/aw5d and the aw5d account."
