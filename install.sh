#!/bin/sh
set -eu

usage() {
    cat <<'EOF'
Usage: install.sh [--user]

Install the AW5D telemetry service.

Options:
  --user      Install for the current user under ~/.local and enable a
              systemd --user service. Offers to install the udev rule
              with sudo when it is not already present.
  -h, --help  Show this help.

Without --user the script installs system-wide and must run as root.

Standalone (no source checkout required):
  curl -fsSL <forge>/raw/branch/install.sh | sh
  curl -fsSL <forge>/raw/branch/install.sh | sh -s -- --user

The release download prefers curl and falls back to wget automatically.
EOF
}

mode=system
case "${1:-}" in
    --user) mode=user ;;
    -h|--help) usage; exit 0 ;;
    "") ;;
    *)
        echo "install.sh: unknown option: $1" >&2
        usage >&2
        exit 2
        ;;
esac
if [ "$#" -gt 1 ]; then
    echo "install.sh: too many arguments" >&2
    exit 2
fi

if [ "$mode" = system ] && [ "$(id -u)" -ne 0 ]; then
    echo "install.sh must run as root (or use --user)" >&2
    exit 1
fi

case $(uname -m) in
    x86_64) release_arch=amd64 ;;
    aarch64|arm64) release_arch=arm64 ;;
    *)
        echo "unsupported architecture: $(uname -m)" >&2
        exit 1
        ;;
esac

release_version=${AW5D_VERSION:-latest}
release_base_url=${AW5D_RELEASE_BASE_URL:-https://github.com/SeasonalNet/aw5d-linux/releases}
asset="aw5d-linux_linux_${release_arch}"
case $release_version in
    latest)
        release_url="$release_base_url/latest/download"
        ;;
    *)
        if ! printf '%s\n' "$release_version" | grep -Eq '^v(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)(-[0-9A-Za-z.-]+)?(\+[0-9A-Za-z.-]+)?$'; then
            echo "AW5D_VERSION must be 'latest' or a v-prefixed SemVer value" >&2
            exit 2
        fi
        release_url="$release_base_url/download/$release_version"
        ;;
esac

build_dir=$(mktemp -d)
cleanup() {
    rm -rf "$build_dir"
}
trap cleanup 0
trap 'exit 1' HUP INT TERM

# The packaging files below are embedded so this script is self-contained and
# can be piped from a forge without a source checkout. They are kept in sync
# with packaging/ by install_embed_test.go.

emit_udev_rules() {
    cat <<'AW5D_EMBED_UDEV_RULES'
# AW5D Levelplay display telemetry interface (USB interface 1).
SUBSYSTEM=="hidraw", KERNEL=="hidraw*", ATTRS{idVendor}=="3402", ATTRS{idProduct}=="0406", IMPORT{builtin}="usb_id"
SUBSYSTEM=="hidraw", KERNEL=="hidraw*", ENV{ID_VENDOR_ID}=="3402", ENV{ID_MODEL_ID}=="0406", ENV{ID_USB_INTERFACE_NUM}=="01", GROUP="aw5d", MODE="0660", TAG+="systemd", TAG+="uaccess"
AW5D_EMBED_UDEV_RULES
}

emit_system_unit() {
    cat <<'AW5D_EMBED_SYSTEM_UNIT'
[Unit]
Description=AW5D CPU telemetry display
After=systemd-udevd.service

[Service]
Type=simple
User=aw5d
Group=aw5d
EnvironmentFile=-/etc/sysconfig/aw5d
ExecStart=/usr/local/bin/aw5d $AW5D_OPTIONS
Restart=on-failure
RestartSec=3s
NoNewPrivileges=yes
PrivateTmp=yes
ProtectSystem=strict
ProtectHome=yes
ProtectKernelTunables=yes
ProtectKernelModules=yes
ProtectControlGroups=yes
RestrictSUIDSGID=yes
RestrictRealtime=yes
LockPersonality=yes
MemoryDenyWriteExecute=yes

[Install]
WantedBy=multi-user.target
AW5D_EMBED_SYSTEM_UNIT
}

emit_user_unit() {
    cat <<'AW5D_EMBED_USER_UNIT'
[Unit]
Description=AW5D CPU telemetry display (user)
After=systemd-udevd.service

[Service]
Type=simple
EnvironmentFile=-%h/.config/aw5d/aw5d.conf
ExecStart=%h/.local/bin/aw5d $AW5D_OPTIONS
Restart=on-failure
RestartSec=3s
NoNewPrivileges=yes
PrivateTmp=yes
ProtectSystem=strict
ProtectHome=tmpfs
ProtectKernelTunables=yes
ProtectKernelModules=yes
ProtectControlGroups=yes
RestrictSUIDSGID=yes
RestrictRealtime=yes
LockPersonality=yes
MemoryDenyWriteExecute=yes

[Install]
WantedBy=default.target
AW5D_EMBED_USER_UNIT
}

emit_sysconfig() {
    cat <<'AW5D_EMBED_SYSCONFIG'
# Extra command-line options for aw5d.
# Use --report-length 65 only if the 64-byte default does not work on this unit.
AW5D_OPTIONS="--log-level info"
AW5D_EMBED_SYSCONFIG
}

# confirm reads a yes/no answer from the controlling terminal so the script
# still works when piped from curl/wget (where stdin is the script itself).
confirm() {
    prompt=$1
    [ -r /dev/tty ] || return 1
    printf '%s [Y/n] ' "$prompt" >/dev/tty 2>/dev/null || return 1
    read -r reply </dev/tty || return 1
    case "$reply" in
        n|N|no|NO) return 1 ;;
        *) return 0 ;;
    esac
}

# fetch_url downloads $1 to $2, preferring curl and falling back to wget.
fetch_url() {
    url=$1
    dest=$2
    if command -v curl >/dev/null 2>&1; then
        curl --proto '=https' --tlsv1.2 --fail --location --silent --show-error \
            --output "$dest" "$url"
    elif command -v wget >/dev/null 2>&1; then
        wget --https-only --secure-protocol=TLSv1_2 --quiet \
            --output-document="$dest" "$url"
    else
        echo "install.sh: need curl or wget to download $url" >&2
        exit 1
    fi
}

download_release() {
    fetch_url "$release_url/$asset" "$build_dir/$asset"
    fetch_url "$release_url/SHA256SUMS" "$build_dir/SHA256SUMS"
    (
        cd "$build_dir"
        grep "  $asset\$" SHA256SUMS >checksum
        sha256sum -c checksum
    )
}

# ensure_user_udev_rule makes the device reachable by the current user. If the
# rule directory is already writable we install directly and report the path;
# otherwise we offer to install it with sudo rather than forcing a separate
# manual run.
rule_path=/etc/udev/rules.d/60-aw5d.rules
rule_written=no
rule_via_sudo=no

ensure_user_udev_rule() {
    if [ -r "$rule_path" ]; then
        return 0
    fi

    emit_udev_rules >"$build_dir/60-aw5d.rules"

    # Prefer a direct write when the caller can already place files in the
    # rules directory (e.g. running with sufficient privileges).
    if [ -w /etc/udev/rules.d ]; then
        install -Dm644 "$build_dir/60-aw5d.rules" "$rule_path"
        rule_written=yes
        udevadm control --reload-rules
        udevadm trigger --subsystem-match=hidraw --action=change
        return 0
    fi

    echo "The udev rule $rule_path is not installed." >&2
    echo "It is required so your user can reach the AW5D device." >&2
    if ! confirm "Install it now with sudo?"; then
        cat >&2 <<EOF
Cannot continue without the udev rule. Install it manually, then re-run:
  sudo install -Dm644 <checkout>/packaging/60-aw5d.rules $rule_path
  sudo udevadm control --reload-rules
  sudo udevadm trigger --subsystem-match=hidraw --action=change
EOF
        exit 1
    fi

    sudo install -Dm644 "$build_dir/60-aw5d.rules" "$rule_path"
    rule_written=yes
    rule_via_sudo=yes
    sudo udevadm control --reload-rules
    sudo udevadm trigger --subsystem-match=hidraw --action=change
}

download_release

if [ "$mode" = user ]; then
    ensure_user_udev_rule

    bin_dir="$HOME/.local/bin"
    unit_dir="$HOME/.config/systemd/user"
    conf_dir="$HOME/.config/aw5d"
    install -Dm755 "$build_dir/$asset" "$bin_dir/aw5d"
    emit_user_unit >"$unit_dir/aw5d.service"
    if [ ! -e "$conf_dir/aw5d.conf" ]; then
        emit_sysconfig >"$conf_dir/aw5d.conf"
    fi

    systemctl --user daemon-reload
    systemctl --user enable aw5d.service
    systemctl --user restart aw5d.service

    echo "Installed $release_version and started aw5d.service (user)."
    if [ "$rule_written" = yes ]; then
        if [ "$rule_via_sudo" = yes ]; then
            echo "Wrote udev rule $rule_path (via sudo)."
        else
            echo "Wrote udev rule $rule_path."
        fi
    fi
    echo "To run without an active login session, enable lingering:"
    echo "  sudo loginctl enable-linger \"$USER\""
    exit 0
fi

getent group aw5d >/dev/null || groupadd --system aw5d
id -u aw5d >/dev/null 2>&1 || useradd --system --gid aw5d --home-dir /nonexistent --shell /usr/sbin/nologin aw5d

install -Dm755 "$build_dir/$asset" /usr/local/bin/aw5d
emit_udev_rules >/etc/udev/rules.d/60-aw5d.rules
emit_system_unit >/etc/systemd/system/aw5d.service
if [ ! -e /etc/sysconfig/aw5d ]; then
    emit_sysconfig >/etc/sysconfig/aw5d
fi

udevadm control --reload-rules
udevadm trigger --subsystem-match=hidraw --action=change
systemctl daemon-reload
systemctl enable aw5d.service
systemctl restart aw5d.service

echo "Installed $release_version and started aw5d.service"
