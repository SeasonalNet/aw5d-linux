#!/bin/sh
set -eu

if [ "$(id -u)" -ne 0 ]; then
    echo "install.sh must run as root" >&2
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

curl --proto '=https' --tlsv1.2 --fail --location --silent --show-error \
    --output "$build_dir/$asset" "$release_url/$asset"
curl --proto '=https' --tlsv1.2 --fail --location --silent --show-error \
    --output "$build_dir/SHA256SUMS" "$release_url/SHA256SUMS"
(
    cd "$build_dir"
    grep "  $asset\$" SHA256SUMS >checksum
    sha256sum -c checksum
)

getent group aw5d >/dev/null || groupadd --system aw5d
id -u aw5d >/dev/null 2>&1 || useradd --system --gid aw5d --home-dir /nonexistent --shell /usr/sbin/nologin aw5d

install -Dm755 "$build_dir/$asset" /usr/local/bin/aw5d
install -Dm644 packaging/60-aw5d.rules /etc/udev/rules.d/60-aw5d.rules
install -Dm644 packaging/aw5d.service /etc/systemd/system/aw5d.service
if [ ! -e /etc/sysconfig/aw5d ]; then
    install -Dm644 packaging/aw5d.sysconfig /etc/sysconfig/aw5d
fi

udevadm control --reload-rules
udevadm trigger --subsystem-match=hidraw --action=change
systemctl daemon-reload
systemctl enable aw5d.service
systemctl restart aw5d.service

echo "Installed $release_version and started aw5d.service"
