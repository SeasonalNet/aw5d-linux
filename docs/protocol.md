# AW5D display protocol notes

**Device:** ShineTek iBUYPOWER Liquid Cooling (AW5D), Levelplay variant, USB `3402:0406`  
**Test system:** Onyx, Fedora Linux. Hardware observations are from the December 2, December 12, and December 14, 2026 tests.
**Status:** The original Python userspace implementation activated the display and correctly rendered CPU temperature, load, and clock using 64-byte Linux hidraw Feature reports. The Go port was also validated directly as root on Onyx on December 12 and renders the same values. On December 14, the packaged rootless systemd user service ran on Onyx for almost ten hours from user-manager startup without an issue, remained connected through `/dev/hidraw8` with 64-byte reports, and kept the display responsive with the desired output. Cold-boot, suspend/resume, USB reset, and unplug/replug coverage remains incomplete.

## 1. Find the telemetry interface

The AW5D exposes more than one HID interface under the same USB ID. Onyx's descriptor dump showed:

| USB interface | Observed node | Descriptor | Role |
|---|---|---|---|
| 0 | `/dev/hidraw2` | Generic Desktop / Keyboard | Not the display interface. An early capture showed writes going here without updating the display. |
| 1 | `/dev/hidraw3` | Vendor Usage Page `0xFF01`, Usage `0x01`, Feature Report ID `0x07` | Display telemetry. Switching to this interface woke the panel. |

Discover the node from the USB ID and the HID collection/report descriptor. The `hidraw` number can change. A reply to GET_FEATURE for report 7 alone was not a reliable discriminator in the early tests. The unprivileged helper also failed discovery in one run where the privileged path worked; check node and descriptor permissions before debugging packets.

Relevant descriptor markers from the dump: `06 01 ff 09 01` (vendor page and usage), and `85 07` (Report ID 7). A reusable driver should validate the usage and Feature report together rather than hardcode an instance path.

[Onyx descriptor dump](https://chatgpt.com/c/6b0cb650-0360-83ea-87e2-c0dccaef8626?messageId=e4c9fb51-b1cc-489b-b455-758c9f7c3b67) · [Interface diagnosis](https://chatgpt.com/c/6b0cb650-0360-83ea-87e2-c0dccaef8626?messageId=cfc713f9-b5a1-44e7-a488-fc6324d9c78d)

## 2. Framing and refresh

- **Transport:** HID Feature reports, not keyboard output, interrupt output, or a custom kernel driver. On Linux use `HIDIOCSFEATURE` for writes and `HIDIOCGFEATURE` for reads. OEM static analysis found the corresponding Windows HID feature calls.
- **Buffer:** The original Onyx proof of concept submitted a **65-byte userspace buffer**, starting with report ID `07`, followed by the page selector and its fields. HYTE and RigHelper construct **64-byte arrays** that also start with `07`. The December 12 service test confirmed that 64-byte buffers work on Onyx through `/dev/hidraw8`; 64 bytes are now the implementation default, while 65-byte mode remains available for comparison.
- **USB setup:** The captured early write was a HID class/interface SET_REPORT (`bmRequestType=0x21`, `bRequest=0x09`, `wValue=0x0307`). Its `wIndex=0` exposed the wrong-interface bug. The display collection was on interface 1.
- **Refresh cycle:** Send pages `00`, `01`, `02`, `03`, `04`, in order, as five separate Report-7 writes. OEM disassembly shows about 10 ms between pages and about a second after the last one. Public implementations also use a roughly one-second cycle with 15 ms inter-frame spacing. Preserve all five pages for now; the minimum required subset and exact timeout were not isolated on Onyx.
- **Probe:** The proof of concept's Feature-7 read, including after its initialization probe, returned `07 00 10 00 00 00 00 00 07 00 10 00 00 00 00 00 …`. The OEM helper interprets bytes 1–2 as big-endian `0x0010`, likely a revision. The response stayed unchanged across telemetry writes. Don't treat it as a live temperature readback, or assume the probe is required to wake the unit.

**Offset convention:** All byte offsets below are zero-based from the host report buffer. Byte 0 is the report ID; byte 1 is the page. “Low nibble” means bits 3:0 of that byte.

## 3. Page map

| Page / bytes | Function | Confidence |
|---|---|---|
| P0 numeric field; candidate b3–b4 low nibbles | Large central temperature in °C; tens then ones in HYTE's encoder | Onyx confirmed the field and visible °C. Exact byte-by-byte isolation on Onyx is still pending. |
| P0 b5 high nibble | Copy of load tens per HYTE; not the primary visible load digits | Reference implementation only. |
| P0 b6 high / low nibbles | OEM `device_type` / `tempe_type` flags | OEM packing found in static analysis; neither tested toggle changed the targeted presentation on Onyx. |
| P0 b7 low nibble | Blue rim arc; 0–12 notch range | Onyx located the control. HYTE maps temperature to the arc. |
| P1 numeric field; candidate b3–b4 low nibbles | Lower-left load percentage; tens then ones in HYTE's encoder | Onyx confirmed the field. Exact byte-by-byte isolation on Onyx is still pending. HYTE clamps the two-digit value to 99. |
| P1 b6 low nibble | Green track; 0–6 notches | Onyx located the control. HYTE maps load to the track. |
| P1 b7 | `01` in the captured/example stream and reference encoder | Meaning unresolved. |
| P2 | Part of the five-page stream; HYTE emits b3=`02`, b4=`04` | No isolated Onyx display effect established; retain the page. |
| P3 b2–b5 low nibbles | Four decimal **MHz** digits, most significant first | Confirmed on Onyx. The rendered clock is not fan RPM. |
| P3 b6 low nibble | Orange track; 0–9 notches | Onyx located the control. HYTE maps clock to the track. |
| P4 b6 | Fan icon animation | The MCU effectively renders six states: `0` static but lit, `1`–`4` progressively faster animation, and `5` static with all glyph blades lit. Higher raw values wrap after `5` and do not increase the animation speed. Animation is not fan or pump control. |
| P4 other bytes | Kept in the refresh cycle; HYTE emits b3=`09`, b4=`09`; the daemon defaults b6 to `01` | Other fields and any commit role are unverified on Onyx. Do not interpret these bytes as the visible clock. |

The notch counts are wire values, not percentages. The public mapping selects them on the host from temperature, load and clock; matching every OEM threshold was not verified on Onyx. HYTE Nexus does not map fan RPM for this glyph and always writes state `1`. This daemon therefore uses its own explicit six-state display map: `≤0` RPM → `0`, `1–599` → `1`, `600–1199` → `2`, `1200–1799` → `3`, `1800–2399` → `4`, and `≥2400` → `5`. These evenly spaced host-side visualization bands are not an OEM fan curve.

### Fan icon probe

The Go daemon now has a display-only probe for characterizing Page 4 byte 6 without adding fan or pump control. With fixed telemetry overrides, run:

```sh
./aw5d --fan-icon-probe --temperature 46 --load 46 --clock-mhz 2468 --log-level info
```

The probe uses descriptor-based discovery, sends the normal five pages in order, and tests b6 values from `0` through `4` by default. Set `--fan-icon-probe-max N` to extend the scan through any byte value up to `255`; for example, `--fan-icon-probe-max 15` checks the full low-nibble range plus the next high-nibble values. It waits one configured cycle (`1.05` seconds by default) between complete cycles. The selected report length applies to every cycle, so repeat with `--report-length 65` only when comparing the alternate path. To hold one state for repeated observation, use for example:

```sh
./aw5d --once --fan-icon-state 3 --temperature 46 --load 46 --clock-mhz 2468
```

Record the exact report length, access path, and observed result for each state:

| b6 value | Glyph state/rate | Repeatable after reconnect? | Notes |
|---:|---|---|---|
| 0 | static, lit | not recorded | Effective state 0 |
| 1 | animated, slowest moving state | not recorded | Effective state 1 |
| 2 | animated | not recorded | Faster than state 1 |
| 3 | animated | not recorded | Faster than state 2 |
| 4 | animated, fastest moving state | not recorded | Faster than state 3 |
| 5 | static, all glyph blades lit | not recorded | Effective maximum; does not continue increasing speed |
| 6+ | wraps to an effective state in `0`–`5` | not recorded | Higher raw values do not produce higher effective speeds |

The MCU renders the effective state as the raw value wrapped after `5` (equivalent to a six-state cycle): `0` is static but lit, `1`–`4` progressively increase glyph animation speed, and `5` is static with every glyph blade lit. Values above `5` therefore repeat these renderings after wraparound; they do not represent higher fan speeds. This probe does not read RPM and does not change physical fan settings.

Normal daemon cycles derive the icon state from host fan RPM telemetry: each cycle reads the highest `fan*_input` tachometer value across all hwmon sensors by default, and `fanIconForRPM` maps `≤0` RPM → state `0`, `1–599` → `1`, `600–1199` → `2`, `1200–1799` → `3`, `1800–2399` → `4`, and `≥2400` → `5`. State `5` is used as a saturated maximum-speed indication even though the glyph itself is static with all blades lit. `--fan-sensor CHIP:fanN` selects one channel by stable hwmon chip name, while `--fan-sensor CHIP` selects the highest channel on that chip; this avoids depending on unstable `hwmonN` directory numbering. `--fan-rpm N` supplies a fixed RPM for testing, while `--fan-icon-fixed --fan-icon-state N` bypasses RPM telemetry and holds a raw state. The bands are an aw5d-linux visualization policy rather than a discovered OEM mapping. A missing or invalid tachometer source logs a warning and falls back to state `0`, so temperature/load/clock still refresh while the fan glyph remains static and lit as an unknown/stopped indication.

## 4. Bench fixture and observed results

The following is the **first eight bytes of each report** from the nonzero fixture in the test notes, not the full reports. Pad the rest of each host buffer with zeros as in the proof of concept.

```text
P0  07 00 12 34 56 78 01 23
P1  07 01 12 34 56 00 03 01
P2  07 02 12 34 56 00 00 00
P3  07 03 12 34 56 78 03 00
P4  07 04 01 02 03 04 03 00
```

Onyx rendered **46 °C, 46%, and 2468 MHz**. The `46` values are consistent with HYTE's b3–b4 low-nibble map, but shared patterns across pages make this fixture insufficient to prove those offsets by itself.

The clock lane was isolated with distinct high and low nibbles:

| P3 b2–b5 | High-nibble stream | Low-nibble stream | Observed MHz |
|---|---|---|---|
| `12 34 56 78` | 1357 | 2468 | 2468 |
| `19 38 57 76` | 1357 | 9876 | 9876 |
| `91 82 73 64` | 9876 | 1234 | 1234 |

The panel reads one decimal digit from each low nibble, not two visible digits from each byte. The high lane carried alternate data in the OEM layout, but its purpose was not verified on the panel.

The selector tests used the `91 82 73 64` clock pattern:

| P0 b6 A/B test | Result |
|---|---|
| `01 → 11 → 01` (change only `device_type`) | Clock displayed `1234 MHz` in all runs; no switch to the high lane. |
| `00 → 01` (change only `tempe_type`) | The °C glyph stayed lit. The test did not change the numeric temperature payload. |

This rules out those specific selector effects on the tested unit. It does not rule out other firmware variants or host-side GPU readings. RigHelper implements CPU/GPU/Hottest selection by choosing the sensor tuple on the host and feeding the same temperature, load, and clock fields. That is a useful reference for a Linux GPU option; it is not evidence of a distinct GPU glyph or layout working on Onyx. Keep Celsius until a different unit glyph is verified.

[Nonzero fixture and observation](https://chatgpt.com/c/6b0cb650-0360-83ea-87e2-c0dccaef8626?messageId=7d1aea1d-4795-456b-af23-f35b75fc0258) · [CPU/GPU selector run](https://chatgpt.com/c/6b0cb650-0360-83ea-87e2-c0dccaef8626?messageId=256be738-b9c0-459c-9874-de7aef916f91) · [Celsius/Fahrenheit selector run](https://chatgpt.com/c/6b0cb650-0360-83ea-87e2-c0dccaef8626?messageId=8888db44-d1a0-48af-af7d-2e7f1ff9efcb)

## 5. December 12 service validation

The original Python implementation was exercised directly on Onyx with:

```sh
sudo python3 aw5d.py --once --temperature 46 --load 46 --clock-mhz 2468 --log-level debug
```

It discovered the display at `/dev/hidraw8`, connected using 64-byte Feature reports, activated the screen, and rendered **46 °C**, **46%**, and **2468 MHz** correctly. The visible green, orange, and blue gauges showed 3, 4, and 4 bars respectively. The fan icon animated at an apparent speed of 1–2.

Running the same command as an ordinary user before installing the udev rule failed with `Permission denied: '/dev/hidraw8'`, as expected. The installed permission path was later validated by the rootless user-service burn-in below.

The Go port was validated the same way on December 12: `sudo ./aw5d --once --temperature 46 --load 46 --clock-mhz 2468 --log-level debug` discovered the display, logged the connection, and rendered **46 °C**, **46%**, and **2468 MHz** with matching gauges. As an ordinary user it failed with `ERROR: permission denied`, as expected.

On December 13, the new probe was exercised on Onyx with the user service stopped:

```sh
./aw5d --fan-icon-probe --fan-icon-probe-max 15 \
  --temperature 46 --load 46 --clock-mhz 2468
```

The direct ordinary-user invocation selected `/dev/hidraw8`, used 64-byte Feature reports, and completed states `0` through `15`. Follow-up testing established the effective six-state rendering: `0` is static but lit, `1`–`4` progressively animate faster, and `5` is static with all blades lit. Raw values above `5` wrap back through those same effective renderings; they do not increase the glyph speed.

## 5.1 December 14 rootless burn-in

The released `v0.4.0` build (`bedbd1a72c8a67c5b373f48419c977de55cef9ab`) was then run through the installed non-root path on Onyx under the user systemd manager. At observation time, `systemctl --user status aw5d.service -l --no-page` showed:

- `aw5d.service` enabled and `active (running)` since `2026-12-14 04:08:40 EST`, almost ten hours earlier;
- main process `/home/seasonal/.local/bin/aw5d --log-level info`;
- connection to `/dev/hidraw8` using 64-byte Feature reports;
- no service error or restart during the observed interval.

The AW5D remained responsive and continued to draw the desired output throughout this burn-in. This is real-hardware validation of the installed udev plus systemd-user access path and sustained live telemetry, but does not cover every lifecycle event.

## 6. Next validation pass

1. **Probe the fan icon states.** Run `--fan-icon-probe` with fixed telemetry on the descriptor-selected display node using 64-byte reports; extend with `--fan-icon-probe-max 15` or another bounded value, then repeat with 65-byte reports if needed. Record whether b6 values 0–4 are stopped, static, or distinct animation rates, and whether values above 4 draw anything. Repeat after reconnect.
2. **Validate the local RPM visualization.** Compare the six-state host map around 0, 600, 1200, 1800, and 2400 RPM against a machine with an accessible tachometer. Adjust the display bands only if real observations make the visualization misleading. This project must not control the fan or pump.
3. **Pin down temperature and load.** Hold the other four pages fixed; independently change one low nibble at a time at P0 b3/b4 and P1 b3/b4. Record temperature and percentage after each change. Repeat with high-nibble-only changes.
4. **Confirm the reference gauge mapping.** Sweep each track independently with the digits fixed. Record the visible track and bounds; verify host scaling separately from the count on the wire. The December 12 observations provide one confirmed point: 46 °C/load and 2468 MHz rendered 3/4/4 visible bars.
5. **Check remaining unattended behavior.** Record behavior after writes stop and across cold boot, suspend/resume, USB reset, and unplug/replug. Verify rediscovery if the `hidraw` number changes; the packaged non-root path and an almost-ten-hour live burn-in are already documented above.
6. **Repeat live telemetry soak tests if needed.** The December 14 rootless burn-in provides an initial sustained-service result; repeat or extend it when validating additional hardware or lifecycle changes.

A first Fedora userspace service can use a narrowly scoped udev permission, validate the descriptor at runtime, and reconnect after USB removal/reset. Use `hwmon` for temperature, a `/proc/stat` delta for CPU load, and `cpufreq` for clock. Leave unverified fields at known fixture/reference values until tested; optional fan RPM would only be used to drive the icon. This protocol was exercised as **display telemetry only**. It does not establish pump, cooling, or fan speed control.

## 7. Linux implementation

This repository contains a self-contained Go service, descriptor-based hidraw discovery, Feature-report transport, CPU telemetry collection, udev/systemd packaging, tests, and bench overrides. It defaults to the physically confirmed 64-byte report path and retains a `--report-length 65` comparison option.

The automated tests validate discovery, complete packet bytes, clamping, round-to-even gauge scaling, page order, ioctl values, telemetry calculations, cancellation, and recovery behavior. The December 12 manual tests confirm the protocol and report path through both the predecessor implementation and the Go binary run directly as root. The December 14 manual burn-in confirms sustained operation through the installed rootless systemd-user path; specific suspend/reset/unplug lifecycle tests remain outstanding.

## References

- [Original Onyx protocol summary](https://chatgpt.com/c/6b0cb650-0360-83ea-87e2-c0dccaef8626?messageId=a764e1f9-2bd6-4d64-a64a-caa789cafa86)
- [HYTE Nexus: Levelplay page encoder](https://github.com/hello-nexus/nexus-service/blob/main/src/Peripherals/Aw5/Aw5Protocol.cs)
- [HYTE Nexus: Linux hidraw backend](https://github.com/hello-nexus/nexus-service/blob/main/src/Peripherals/Hid/LinuxHidDevice.cs)
- [RigHelper: exact-variant encoder](https://github.com/armando-andre/righelper/blob/main/src/RigHelper.Devices/Protocols/Aw5Protocol.cs) and [host-side sensor selection](https://github.com/armando-andre/righelper/blob/main/src/RigHelper.Devices/Lighting/CoolerScreenService.cs). RigHelper credits HYTE for the layout, so these are not two independent field maps.
