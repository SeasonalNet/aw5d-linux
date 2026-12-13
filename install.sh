#!/bin/sh
set -eu

usage() {
    cat <<'EOF'
Usage: install.sh [--user] [--check] [--print-version]

Install the AW5D telemetry service.

Options:
  --user          Install for the current user under ~/.local and enable a
                  systemd --user service. Offers to install the udev rule
                  with sudo when it is not already present.
  --check         Compare the installed version with the latest release
                  and exit 0 (current), 1 (update available), or 2 (error).
                  Implies --user when ~/.local/bin/aw5d exists and the
                  system binary is absent.
  --print-version Print the installed version string and exit. Implies
                  --user under the same auto-detection as --check.
  -h, --help      Show this help.

Without --user the script installs system-wide and must run as root.
Updating an installation is a plain re-run of the install command; it
replaces the binary, preserves existing configuration, and restarts the
service so the new build is running.

Standalone (no source checkout required):
  curl -fsSL <forge>/raw/branch/install.sh | sh
  curl -fsSL <forge>/raw/branch/install.sh | sh -s -- --user

The release download prefers curl and falls back to wget automatically.
EOF
}

mode=system
user_flag_set=no
check_only=no
print_version_only=no
# semver_ok validates a v-prefixed SemVer string; used to sanity-check
# untrusted version output before printing or comparing it.
semver_ok() {
    printf '%s\n' "$1" | grep -Eq '^v(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)(-[0-9A-Za-z.-]+)?(\+[0-9A-Za-z.-]+)?$'
}
for arg in "$@"; do
    case "$arg" in
        --user) user_flag_set=yes ;;
        --check) check_only=yes ;;
        --print-version) print_version_only=yes ;;
        -h|--help) usage; exit 0 ;;
        *)
            echo "install.sh: unknown option: $arg" >&2
            usage >&2
            exit 2
            ;;
    esac
done

# resolve_install_mode picks system vs user. An explicit --user wins;
# otherwise --check/--print-version auto-detect, falling back to system.
resolve_install_mode() {
    if [ "$user_flag_set" = yes ]; then
        mode=user
        return 0
    fi
    if [ "$check_only" = yes ] || [ "$print_version_only" = yes ]; then
        if [ ! -x /usr/local/bin/aw5d ] && [ -x "$HOME/.local/bin/aw5d" ]; then
            mode=user
        fi
    fi
}
resolve_install_mode

if [ "$mode" = system ] && [ "$(id -u)" -ne 0 ] && [ "$check_only" = no ] && [ "$print_version_only" = no ]; then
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
        if ! semver_ok "$release_version"; then
            echo "AW5D_VERSION must be 'latest' or a v-prefixed SemVer value" >&2
            exit 2
        fi
        release_url="$release_base_url/download/$release_version"
        ;;
esac

# installed_binary points at the executable for the resolved install mode.
installed_binary=/usr/local/bin/aw5d
if [ "$mode" = user ]; then
    installed_binary="$HOME/.local/bin/aw5d"
fi

# semver_key prints the release version without the leading v, with a sort
# suffix so that plain releases order above prereleases of the same version
# (1.2.3 > 1.2.3-rc1) under plain string comparison.
semver_key() {
    printf '%s\n' "$1" | sed -e 's/^v//' -e 's/-/~/'
}

# installed_version echoes the installed binary's version, or nothing when
# the binary is missing or reports a non-SemVer (e.g. a devel build).
installed_version() {
    if [ -x "$installed_binary" ]; then
        version=$("$installed_binary" --version 2>/dev/null | sed -n 's/^aw5d //p' | head -n 1)
        if [ -n "$version" ] && semver_ok "$version"; then
            printf '%s\n' "$version"
        fi
    fi
}

# latest_release_version echoes the newest release version, probing the
# VERSION asset published by the release workflow and falling back to the
# latest tag via the forge API.
latest_release_version() {
    if [ "$release_version" != latest ]; then
        printf '%s\n' "$release_version"
        return 0
    fi
    if version=$(fetch_url "$release_url/VERSION" - 2>/dev/null) \
        && semver_ok "$(printf '%s\n' "$version" | head -n 1)"; then
        printf '%s\n' "$version" | head -n 1
        return 0
    fi
    api_url=${release_base_url%/releases}/releases/latest
    if tag=$(fetch_url "$api_url" - 2>/dev/null) \
        && printf '%s\n' "$tag" | grep -Eq '^v(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)'; then
        printf '%s\n' "$tag" | head -n 1
        return 0
    fi
    return 1
}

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
# No ProtectHome here: the executable, unit, and config all live under %h,
# and ProtectHome (tmpfs or yes) would hide them from the user service.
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
# dest "-" writes to stdout instead of a file.
fetch_url() {
    url=$1
    dest=$2
    if [ "$dest" = - ]; then
        if command -v curl >/dev/null 2>&1; then
            curl --proto '=https' --tlsv1.2 --fail --location --silent --show-error "$url"
            return
        fi
        if command -v wget >/dev/null 2>&1; then
            wget --https-only --secure-protocol=TLSv1_2 --quiet -O- "$url"
            return
        fi
        echo "install.sh: need curl or wget to download $url" >&2
        exit 1
    fi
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

# report_installed_version prints the installed version and service state.
report_installed_version() {
    installed=$(installed_version)
    if [ -z "$installed" ]; then
        echo "aw5d is not installed ($installed_binary)."
        return 1
    fi
    if [ "$mode" = user ]; then
        echo "installed version: $installed ($installed_binary)"
        systemctl --user is-active aw5d.service 2>/dev/null || :
    else
        echo "installed version: $installed ($installed_binary)"
        systemctl is-active aw5d.service 2>/dev/null || :
    fi
}

# run_check compares installed and available versions and prints guidance.
# Exit status: 0 when up to date, 1 when an update is available, 2 on error.
run_check() {
    installed=$(installed_version)
    if [ -z "$installed" ]; then
        echo "No aw5d installation found ($installed_binary)."
        return 2
    fi
    if ! available=$(latest_release_version); then
        echo "Could not determine the latest release version." >&2
        return 2
    fi
    if [ "$installed" = "$available" ]; then
        echo "aw5d $installed is the latest release."
        return 0
    fi
    echo "Update available: installed $installed, latest $available."
    if [ "$mode" = user ]; then
        echo "Run: sh install.sh --user"
    else
        echo "Run: sudo sh install.sh"
    fi
    return 1
}

if [ "$print_version_only" = yes ]; then
    report_installed_version
    exit $?
fi

if [ "$check_only" = yes ]; then
    run_check
    exit $?
fi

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

# ensure_aw5d_group creates the aw5d system group if missing. Must run as root
# (directly, or via the sudo prompt in ensure_user_aw5d_group) and BEFORE any
# useradd --gid aw5d. Idempotent.
ensure_aw5d_group() {
    getent group aw5d >/dev/null 2>&1 || groupadd --system aw5d
}

# ensure_user_aw5d_group makes the caller a member of the aw5d group so the
# rule's GROUP/MODE grants access. Checks the *effective* group list (id -nG),
# not NSS-stored data (id -nG <user>): a session started before the membership
# was added lacks the group until re-login, even though /etc/group already
# lists it. Idempotent.
ensure_user_aw5d_group() {
    if [ "$(id -u)" -eq 0 ]; then
        # Root needs no membership in aw5d; just make sure the group exists.
        ensure_aw5d_group
        return 0
    fi

    getent group aw5d >/dev/null 2>&1 || sudo groupadd --system aw5d

    if ! id -nG 2>/dev/null | tr ' ' '\n' | grep -qx aw5d; then
        sudo usermod -aG aw5d "$(id -un)"
        sudo udevadm trigger --subsystem-match=hidraw --action=change
        echo "Added $(id -un) to group aw5d. If access still fails, log out and back in."
    fi
}

ensure_user_udev_rule() {
    if [ -r "$rule_path" ]; then
        ensure_user_aw5d_group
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
        ensure_user_aw5d_group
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
    ensure_user_aw5d_group
}

download_release

if [ "$mode" = user ]; then
    ensure_user_udev_rule

    bin_dir="$HOME/.local/bin"
    unit_dir="$HOME/.config/systemd/user"
    conf_dir="$HOME/.config/aw5d"
    # The unit and config files are written by redirection, so their parent
    # directories must exist first (install -D only covers the binary's path).
    mkdir -p "$unit_dir" "$conf_dir"
    install -Dm755 "$build_dir/$asset" "$bin_dir/aw5d"
    emit_user_unit >"$unit_dir/aw5d.service"
    if [ ! -e "$conf_dir/aw5d.conf" ]; then
        emit_sysconfig >"$conf_dir/aw5d.conf"
    fi

    systemctl --user daemon-reload
    systemctl --user enable aw5d.service
    systemctl --user restart aw5d.service

    # The service was restarted onto the new binary; show its provenance so
    # the operator can confirm the running build matches the release.
    running_version=$("$bin_dir/aw5d" --version 2>/dev/null | head -n 1 || :)
    echo "Installed $release_version and started aw5d.service (user)."
    if [ -n "$running_version" ]; then
        echo "Running binary: $running_version"
    fi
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

# The group must exist before useradd references it as the account's primary
# group. Root needs no membership in aw5d itself.
ensure_aw5d_group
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

# The service was restarted onto the new binary; show its provenance so the
# operator can confirm the running build matches the release.
running_version=$(/usr/local/bin/aw5d --version 2>/dev/null | head -n 1 || :)
echo "Installed $release_version and started aw5d.service"
if [ -n "$running_version" ]; then
    echo "Running binary: $running_version"
fi
