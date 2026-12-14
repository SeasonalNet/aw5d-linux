# Plan: Probe AW5D fan-icon animation speeds

## Context

`protocol.go` currently sends Page 4 byte 6 as `0x01` on every cycle. The icon is display animation only; no fan RPM telemetry or control is implemented. `docs/protocol.md` records unverified candidate animation buckets: `0` stopped, `1`–`4` increasingly fast, with candidate RPM thresholds near 1350, 1900, and 2450.

## Scope and non-goals

- Characterize the fan icon's wire values and visible animation states on the verified Levelplay AW5D (`3402:0406`).
- Determine whether the icon accepts four speed buckets and whether transitions are threshold-based.
- Keep the work display-only; do not control pump/fan hardware.
- Do not wire host fan telemetry into the daemon until the mapping is repeatable and the telemetry source is defined.

## Approach

1. Add a narrowly scoped probe mode or test harness that sends otherwise fixed five-page cycles while varying only Page 4 byte 6 through `0x00`–`0x04`.
2. Validate each value with both 64-byte and, if necessary, 65-byte reports, preserving the normal page order and 15 ms inter-page delay.
3. On hardware, record for each value:
   - whether the glyph is absent, static, or animated;
   - apparent animation period/rate;
   - repeatability across multiple cycles and after reconnect;
   - any effect of Page 4 bytes 3–4 or other fields.
4. If animation states are distinct, sweep candidate RPM values around 0, 1350, 1900, and 2450 using a safe, externally controlled fixture or captured protocol values. Do not change physical fan settings through this project.
5. Repeat boundary sweeps with ascending and descending values to detect hysteresis, quantization, or firmware-side smoothing.
6. Document the observed value-to-state table, confidence, hardware/report path, exact commands, and unresolved variants in `docs/protocol.md`.
7. Add deterministic protocol tests for the finalized Page 4 encoding and bucket helper, without claiming hardware behavior that was not observed.
8. Only after the mapping is confirmed, design a separate telemetry input for fan RPM and decide how unavailable/stale/zero readings map to icon states. Preserve the fixed `0x01` behavior until that follow-up is explicitly implemented and tested.

## Files likely to change

- `docs/protocol.md` — probe procedure, observations, confidence, and final mapping.
- `protocol.go` — only after characterization, extract or add the fan-icon encoding/bucket logic.
- `protocol_test.go` — regression tests for byte values and boundaries.
- `README.md` — update supported behavior and validation status if the daemon gains a documented fan-icon mode.
- A new probe/test file or narrowly scoped CLI option may be added if needed; avoid changing normal telemetry behavior during characterization.

## Verification

- Run the probe on the descriptor-selected display interface, recording the exact device path, report length, page sequence, and displayed animation state.
- Run `GOTELEMETRY=off gofmt -w` on changed Go files.
- Run `GOTELEMETRY=off go vet ./...`, `GOTELEMETRY=off go test ./...`, and `GOTELEMETRY=off go test -race ./...`.
- Re-run the static build and relevant protocol tests.
- Review the final diff to ensure no fan/pump control or unverified RPM claims were introduced.
