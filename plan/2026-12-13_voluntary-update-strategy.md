# aw5d-linux: voluntary update strategy

Date: 2026-12-13 (planning) · Repo: `aw5d-linux` (Go, standard-library-only, GPLv3)

## Context

`aw5d-linux` is installed two ways, both via `install.sh`, which always downloads a
release asset (`aw5d-linux_linux_<arch>` + `SHA256SUMS`-verified), installs it, and
restarts the service:

- **System** (root): `/usr/local/bin/aw5d`, `/etc/systemd/system/aw5d.service`,
  udev rule, `aw5d` service account.
- **User** (`--user`): `~/.local/bin/aw5d`, `~/.config/systemd/user/aw5d.service`,
  config seeded once from the embedded sysconfig.

Releases are built from `v*` tags by `.forgejo/workflows/release.yml` (amd64/arm64,
SemVer stamped via `scripts/build-release.sh`, prerelease when the tag contains `-`).
Binaries already carry build provenance (`--version`: version, commit, target, date).

The gap: after an update is published, existing installs have **no voluntary path**
other than re-running `install.sh` by hand. A previous review also found that
replacing the executable leaves the old process running until a manual restart.

Goal: let an administrator deliberately check for and apply updates, safely and
predictably — no silent background upgrades (correct for a kernel-adjacent HID
service and appropriate for GPLv3 users).

## Strategy options considered

| Option | Description | Verdict |
|---|---|---|
| A. Update via `install.sh` | Make `install.sh` itself the update mechanism; document "re-run to update"; fix the restart gap | **Adopted as the core** — smallest change, reuses verified download + config preservation |
| B. `aw5d update` subcommand | Binary self-updates (download, verify, atomic replace, restart) | **Rejected for now**: the daemon runs sandboxed (`NoNewPrivileges`, `ProtectSystem=strict`, user `aw5d`/user session) and cannot write its own binary; self-update also raises signature/rollback questions and contradicts the display-only, stdlib-only posture. Revisit only if a systemd timer/manager story materializes |
| C. Distro packaging (Fedora COPR, etc.) | Package managers own updates | **Deferred**: out of scope for this plan; would fully solve updates if the project ever packages. Note `install.sh` files under `/usr/local` and systemd units in `/etc`, which a distro package should not collide with |
| D. Periodic check-in daemon (`--check-updates`, timer) | Binary or timer contacts release endpoint and notifies | **Rejected**: outbound network from a display-telemetry daemon is a privacy surface and scope creep; "voluntary" means the user initiates |

## Implementation plan (Option A)

### 1. Explicit update path and restart correctness — `install.sh`

Today `install.sh` re-downloads `latest` (or `AW5D_VERSION`) and restarts the
service, so re-running it *is* an update. Make that contract explicit and safe:

- Keep `install -Dm755` in place (atomic replace) **before** the restart; add a
  post-install check that the running service reports the expected version:
  `systemctl show -p ExecMainStartTimestamp` sanity or, simpler, print
  `/usr/local/bin/aw5d --version` (or `~/.local/bin/aw5d --version`) after restart
  so the operator can see the new build is live. This addresses the known
  review finding (executable replaced, old process running).
- Document in `README.md` a short "Updating" section: re-run the same command
  used to install; config files are preserved (sysconfig/unit seeded only if
  absent — already true); `AW5D_VERSION=vX.Y.Z` pins a version, unset means
  latest.

Files: `install.sh`, `README.md`.

### 2. Version check before updating — `install.sh --check` (optional, small)

Add a `--check` mode that:

- reads the installed version via `aw5d --version` (parse the `aw5d <version>` line);
- fetches `<release_base_url>/latest/download/SHA256SUMS`… actually fetch the
  latest release tag (GitHub `releases/latest/download` asset, or
  `AW5D_RELEASE_BASE_URL` equivalent) — simplest robust probe is downloading
  `SHA256SUMS` plus a new tiny `VERSION` asset published by the release workflow;
- prints installed vs. available and exits non-zero when an update exists
  (usable in scripts/timers *without* the binary doing anything itself).

This requires the release workflow to emit a `VERSION` file asset next to
`SHA256SUMS` (one line in `.forgejo/workflows/release.yml` and the mirrored
`.github/workflows/release.yml`).

Files: `install.sh`, `.forgejo/workflows/release.yml`, `.github/workflows/release.yml`, `README.md`.

### 3. Keep update checks genuinely voluntary — CI note

The existing `.forgejo/workflows/ci.yml` must **not** invoke `--check` against
live release endpoints (flaky, network-dependent). If a check is exercised in CI,
run it against a local fixture directory via `AW5D_RELEASE_BASE_URL` pointing at
a file/fixture path is not supported by curl; instead gate `--check` tests behind
a shell test that sources the version-comparison function only (unit-test the
SemVer comparison in POSIX sh with a small test script under `scripts/` or keep
the logic inline and cover with `sh -n` + manual verification, matching the
repo's existing shell validation level: `sh -n` + shellcheck).

### 4. Tests and validation

Extend the existing validation suite (per `AGENTS.md`):

- `install_embed_test.go`-style coverage: new embedded/`--check` behavior gets a
  Go test only if it touches embedded files; the `--check` logic is shell, so
  validate with `sh -n`, `shellcheck`, and a manual dry run.
- Manual hardware check (as AGENTS.md requires stating command/result): on Onyx,
  install v1, then re-run `install.sh` after tagging v2, and confirm
  `journalctl -u aw5d.service` shows restart and `aw5d --version` reports v2.

Commands (repo standard):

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

## Non-goals

- No automatic/background updates, no update timers shipped by default.
- No self-update inside the Go daemon.
- No distribution packaging (COPR/AUR) in this plan.
- No signature verification beyond SHA256 checksums (consistent with current
  install flow; transport is HTTPS-only in `fetch_url`).

## Suggested order

1. Step 1 (restart/version-visibility fix + README "Updating") — independent,
   addresses the known review finding; can ship alone.
2. Step 2 (`--check` + `VERSION` asset in release workflows).
3. Docs pass in README tying it together.
