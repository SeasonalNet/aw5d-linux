#!/bin/sh
set -eu

usage() {
    cat <<'EOF'
Usage: uninstall.sh [--user] [--full]

Remove the AW5D telemetry service.

Options:
  --user    Remove the systemd --user service and ~/.local installation.
            Must run as the installing user (not root).
  --full    Also remove configuration, the udev rule, the system unit,
            the aw5d system account and group. Must run as root.
  -h, --help  Show this help.

Default: remove the system-wide program, udev rule, and unit, preserving
/etc/sysconfig/aw5d and the aw5d account.
EOF
}

mode=system
full=no
while [ "$#" -gt 0 ]; do
    case "$1" in
        --user) mode=user ;;
        --full) full=yes ;;
        -h|--help) usage; exit 0 ;;
        *)
            echo "uninstall.sh: unknown option: $1" >&2
            usage >&2
            exit 2
            ;;
    esac
    shift
done

if [ "$mode" = user ]; then
    if [ "$(id -u)" -eq 0 ]; then
        echo "uninstall.sh --user must run as the installing user, not root" >&2
        exit 1
    fi

    systemctl --user disable --now aw5d.service 2>/dev/null || :
    rm -f "$HOME/.local/bin/aw5d" \
          "$HOME/.config/systemd/user/aw5d.service"
    rmdir "$HOME/.config/systemd/user" 2>/dev/null || :
    rmdir "$HOME/.local/bin" 2>/dev/null || :
    if [ "$full" = yes ]; then
        rm -rf "$HOME/.config/aw5d"
    fi
    systemctl --user daemon-reload

    if [ "$full" = yes ]; then
        echo "Removed AW5D user program, unit, and configuration."
    else
        echo "Removed AW5D user program and unit. Preserved ~/.config/aw5d."
    fi
    exit 0
fi

if [ "$(id -u)" -ne 0 ]; then
    echo "uninstall.sh must run as root (or use --user)" >&2
    exit 1
fi

systemctl disable --now aw5d.service 2>/dev/null || :
rm -f /usr/local/bin/aw5d /etc/udev/rules.d/60-aw5d.rules /etc/systemd/system/aw5d.service
systemctl daemon-reload
udevadm control --reload-rules

if [ "$full" = yes ]; then
    rm -f /etc/sysconfig/aw5d
    if id -u aw5d >/dev/null 2>&1; then
        userdel aw5d 2>/dev/null || :
    fi
    if getent group aw5d >/dev/null 2>&1; then
        groupdel aw5d 2>/dev/null || :
    fi
    echo "Removed AW5D program, udev rule, unit, configuration, and aw5d account."
else
    echo "Removed AW5D program, udev rule, and service. Preserved /etc/sysconfig/aw5d and the aw5d account."
fi
