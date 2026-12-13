# AW5D Linux contributor instructions

## Scope

This repository implements userspace display telemetry for the ShineTek/iBUYPOWER AW5D (`3402:0406`). It does not control cooling hardware and does not require a kernel driver.

## Authoritative references

- `docs/protocol.md` records confirmed protocol behavior and remaining hardware unknowns.
- `README.md` documents supported operation, installation, and validation.
- Preserve descriptor-based discovery of Usage Page `0xFF01`, Usage `0x01`, Feature Report ID `0x07`; never hardcode a `hidraw` number.
- Preserve 64-byte reports as the default physically verified path. Keep 65-byte mode available unless hardware evidence justifies removing it.

## Implementation constraints

- Keep the Go implementation standard-library-only and build a self-contained binary unless a concrete requirement warrants a dependency.
- Treat the AW5D as display telemetry only; do not claim or add pump/fan control without separate protocol evidence.
- Keep udev permissions limited to the intended USB ID and interface.
- Add or update tests for protocol encoding, discovery, telemetry calculations, or recovery behavior changes.

## Validation

Run:

```sh
GOTELEMETRY=off gofmt -w *.go
GOTELEMETRY=off go vet ./...
GOTELEMETRY=off go test ./...
GOTELEMETRY=off go test -race ./...
CGO_ENABLED=0 GOTELEMETRY=off go build -trimpath -o /tmp/aw5d ./
sh -n install.sh uninstall.sh
shellcheck install.sh uninstall.sh
udevadm verify --resolve-names=never packaging/60-aw5d.rules
```

Hardware-affecting tests must state the exact command, report length, displayed result, and whether they ran through direct root access or the installed udev/service path.
