#!/bin/sh
set -eu

version=${VERSION:?VERSION is required (for example, v1.2.3)}
output=${OUTPUT:?OUTPUT is required}
target_os=${GOOS:-linux}
target_arch=${GOARCH:-$(go env GOARCH)}
commit=${COMMIT_SHA:-$(git rev-parse HEAD)}
build_date=${BUILD_DATE:-$(date -u +%Y-%m-%dT%H:%M:%SZ)}
build_host_kernel=${BUILD_HOST_KERNEL:-$(uname -sr)}
build_toolchain=${BUILD_TOOLCHAIN:-$(go version | cut -d' ' -f3-)}
build_host=${BUILD_HOST:-$(uname -n)}

if ! printf '%s\n' "$version" | grep -Eq '^v(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)(-[0-9A-Za-z.-]+)?(\+[0-9A-Za-z.-]+)?$'; then
    echo "VERSION must be a v-prefixed SemVer value" >&2
    exit 2
fi

mkdir -p "$(dirname "$output")"
ldflags="-s -w -X 'main.buildVersion=$version' -X 'main.buildCommit=$commit' -X 'main.buildDate=$build_date' -X 'main.buildHostKernel=$build_host_kernel' -X 'main.buildToolchain=$build_toolchain' -X 'main.buildHost=$build_host'"

CGO_ENABLED=0 GOOS=$target_os GOARCH=$target_arch GOTELEMETRY=off \
    go build -trimpath -ldflags "$ldflags" -o "$output" .
