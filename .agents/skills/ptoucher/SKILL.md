---
name: ptoucher
description: Preview, plan and print Brother P-touch labels with PT-P910BT and experimental model profiles or check USB, Bluetooth and supported LAN status. Prefer ptoucher MCP for ordinary operations and the CLI for pipelines and scripting.
---

# ptoucher

## Choose the interface

Prefer the available ptoucher MCP tools for ordinary requests, including multi-label batches and timing reports. Check the client's tool catalog for names such as `plan_print` under the ptoucher server. No shell is needed. Use the CLI for pipelines, programmable processing, CSV/serial expansion, file paths, custom fonts, active discovery, unsupported options, an explicit CLI request or when MCP is unavailable. Respect a read-only configuration. Never bypass a denied action or retry an uncertain print through another interface.

Only perform physical printing when the user has requested this batch. An explicit print request suffices. Resolve material ambiguity in quantity, content or destination first. For design requests, tests, or questions about previous measurements, stay offline unless device access is needed. Preserve exact text, leading zeros, spaces and order. Avoid repeating private label data in logs or summaries.

## Network printers

Use only an explicitly selected network model and printer IP. For MCP pass
`transport: "network"`, `model`, `address` and `widthMm` for plans. With SNMP status support, `autoWidth:true` can supply the width instead.
Live access requires the matching server option `--network-printer MODEL=IP`.
For CLI use `--model MODEL --network IP --width MM` on prints and dry runs.
PT-P900W, PT-P950NW and PT-P750W require SNMP status before submission.
For PT-E550W require manual confirmation of the idle printer and correct standard cassette before setting `allowUnverifiedMedia` to true in a plan or using `--allow-unverified-media` on the CLI.
Report submitted pages separately. Network completion and cuts are unknown.
Never retry after submission or assume the device is idle when TCP closes.

## Select a model

Default `select:"auto"` or CLI `--select auto` checks USB, Bluetooth and configured network printers in order. Require one match on the first matching transport. Use `select:"unique"` or `--select unique` to require a single device across transports. Only unique merges PT-P910BT links by nine-character serial and prefers USB for a verified pair. Cached identities last up to 30 days. Cache misses can trigger live identification even during planning. If selection is ambiguous, ask which device to use. Require idle printers.
Model, transport, address and USB serial constrain both policies. A MAC implies Classic and an IP implies network. Keep the three padding zeros in USB selectors. Pin a specific unit by full serial or address when identity matters. Other profiles are experimental.
Use `offline:true` or `--offline` for design work without device access. This defaults to PT-P910BT and does not produce a printable plan ID.
Preserve requested cassette conditions with `widthMm`, `media`, `background` and `textColor` or CLI `--width`, `--media`, `--background` and `--text-color`. Read exact names from `get_status` or CLI status (the CLI reports text color as `text`). These guard submission on supported links. PT-E550W network cannot verify the cassette. Never drop a condition to make a print succeed.
Only when the user wants selection by installed tape and all remaining candidates are idle, use `matchTape:true` or `--match-tape` to filter by every explicit condition. For width alone, use `matchTape:true` with only `widthMm` as the tape condition, or `--match-tape --width MM`. Even previews and dry runs then query candidates. Require one match.
Use `list_tape_conditions` or `ptoucher tapes --json` offline for accepted values. Optionally pass `model` or `--model` for profile-specific widths and media. Check `requiresSpecialTape` before requesting cuts.
Use `autoWidth:true` in `plan_print` or `preview_label` to size a label from a selected idle printer. Omit `widthMm` and `offline`. Width detection requires one target after identity resolution. Confirm the detected width in the plan.
Check `list_printers.build.usb` for compiled USB support and `list_printers.profiles` for model capabilities. The CLI shows both in `ptoucher models`.
When the user names a model, pass the exact model in MCP `model` or CLI `--model` consistently for status,
preview, planning and printing. For example, set `"model":"PT-P710BT"` for
a 180 dpi USB plan with full cuts. Never substitute a different profile.
If the plan reports `offlineOnly`, offer preview and planning only. If the requested
cut type or width is unavailable, explain the constraint before changing it.
PT-P950NW Bluetooth needs the optional adapter and a paired or explicit Classic address.

## MCP workflow

- `list_printers` reports `devices.bluetoothAddresses`, `devices.usbCount` and `devices.usbSerials` on each profile. Check `usbError` for missing counts. USB selects the sole device of the requested model. To pin a device, pass the exact `usbSerial` string from that profile, including leading zeros. This implies USB. Check the returned plan before printing. Never fall back to auto after an explicit selection fails. Choose a specific Classic address if multiple devices match. Pairing does not prove reachability. Use `get_status` only while idle, with `{"transport":"usb"}` or `{"transport":"bluetooth","address":"..."}`. Set transport to bluetooth to restrict automatic selection to Classic. Avoid concurrent printer access.
- `preview_label` renders one PNG, for example `{"widthMm":12,"frame":true,"labels":[{"text":"Power\nUSB-C"}]}`. Inspect the PNG for layout requests. Feed margins are outside the preview. Use the same rendering options for the print plan.
- `plan_print` prepares a batch. USB and Bluetooth plans default to 9 mm unless `autoWidth` or `matchTape` detects the width. Verify `widthSource` (default, explicit or detected) and all requested tape attributes. Use the requested width or the current status width when known. At print time the cassette must match. Values in `labels` are literal, including `::` and `usb`. Use one entry per label with its own `copies`. Up to 99 pages are allowed. Format defaults to text. For `qr` and `barcode` supply the payload in `text`. For `image` supply base64 PNG or JPEG bytes in `text`. Never pass a filesystem path to MCP.
- For tape budgets, use `estimatedTapeMm` and `efficiencyPercent`. The total includes `nominalMm` for labels with margins and `estimatedLeadMm` at 25 mm per encoded job. The actual feed depends on the model and prior chain printing.
- Cuts default to full. Use `cut.final` set to `none` to leave the last label attached. Use `fullCutAfter` on an entry for an explicit group boundary. For fabric or satin set `specialTape` true and omit cut settings.

Example arguments for two copies of each label with a full cut on changes

```json
{
  "transport": "bluetooth",
  "widthMm": 9,
  "labels": [{"text":"A","copies":2},{"text":"B","copies":2}],
  "cut": {"betweenCopies":"half","betweenLabels":"full","final":"full"}
}
```

Check destination, page order and cuts. Expect A half, A full, B half, B full in one job. For an authorized batch call `print_labels` once with `{"planId":"<returned planId>","confirm":true}`. Only the latest successful plan in that session is usable for ten minutes. Submission consumes it even on failure. If the server is read-only, report the plan and the lack of print access.

## CLI workflow

Use the installed `ptoucher` on PATH. Check `ptoucher version` and `ptoucher --help`. For a local source build, follow AGENTS.md and substitute `./ptoucher` in the examples. USB needs the libusb variant. UDEV Gothic Bold requires the installed TTF. SVG requires `rsvg-convert`.

```sh
ptoucher preview --offline --width 12 --frame $'Power\nUSB-C' > "$preview_path"
ptoucher print --dry-run --usb --half-cut --copies 2 A :: B
ptoucher print --dry-run --half-cut --no-final-cut --serial-count 3 'ID-{n}'
ptoucher print --dry-run --csv labels.csv '{name}'
```

Use a fresh preview path. Put flags before operands. Pass literal labels as separate arguments without evaluating input as shell code. Positional addresses and `usb` are label data. Use connection flags. Use `--` before literal operands such as `-dry-run`, `--help` or `::`. This disables all separator parsing. Without operands each stdin line is a label. Use an embedded newline for multiple lines on one label.

Dry-run the exact batch. Use `--cut-between-labels` to cut when text changes or standalone `::` between groups. Regular full cuts use the native interval when supported. Verify each cut and the expanded page count. For an authorized print remove only `--dry-run`, preserving input including stdin. Live USB and Bluetooth printing auto-detects width unless pinned. Choose `--usb`, `--usb-serial SERIAL` or `--bluetooth ADDRESS` as requested. List USB serials with `ptoucher discover --usb` and use the same selector for status, planning and printing. Use `--bluetooth auto` to restrict selection to Classic. BLE UUIDs cannot select it. Use `ptoucher discover` for Classic discovery and add `--ble` only for diagnostics. Use `ptoucher status --usb` or `ptoucher status --bluetooth "$address"` for idle status.

## Results and failures

Report confirmed pages separately from requested cuts. Completion cannot verify alignment, cut depth or barcode readability. Check MCP tool errors or CLI exit status. CLI page counts restart per job. If transmission may have started, a timeout occurs or completion is uncertain, stop and report the confirmed count and uncertainty. Never automatically replay a batch. An RFCOMM open can retry once before writing.

USB and network default to raw and Bluetooth to PackBits. Compare like-for-like batches. MCP timings are microseconds. `transferUs` measures host writes, `completionWaitUs` waits for completion and `readyWaitUs` covers the receive phase. `sendWaitUs` excludes connection setup and preparation. Buffered writes do not establish radio throughput.
