# Milestones

1. [x] Discover an unpaired PT-P910BT via Bluetooth Classic on macOS.
2. [x] Read live status over RFCOMM channel 2 on macOS (9 mm laminated, black on white).
3. [x] Render and preview a monochrome label offline.
4. [x] Verify one explicitly requested print and its completion notification.
5. [x] Receive ten completion notifications for a chain job with half cuts and no final feed or cut.
6. [x] Read PT-P910BT status over USB on macOS with libusb.
7. [x] Send one chained page over USB and confirm completion and return to idle.
8. [x] Use fixed-width Japanese and Latin text in previews and both print transports.
9. [x] Prepare variable-width jobs from arguments or stdin for USB and Bluetooth. Verify page ordering and USB flow offline.
10. [x] Plan grouped full cuts by text change or standalone :: and verify offline with --dry-run.
11. [x] Render all seven widths, check media before transmission and decode printer errors, colors and notifications.
12. [x] Verify PackBits and blank rows offline. Add mirror, margins, cut intervals and special tape mode.
13. [x] Add images, QR, Code 128, text layout, serial numbers and CSV templates. Verify generated codes with macOS Vision.
14. [ ] With explicit print authorization, check physical alignment across widths, native interval cuts, no-cut media, feed lengths, mirror orientation and compressed transfers on USB and RFCOMM.
15. [x] Default to raw USB and compressed Bluetooth, with explicit overrides and per-page transfer, completion and receive-phase timings.
16. [x] Reuse one USB or RFCOMM connection from the initial status request through all groups. Verify session reuse offline and status on both transports.
17. [x] Combine regular full cuts into one native interval job and compare encoded pages against explicit --cut-every.
18. [x] Expose local stdio MCP tools, check offline rendering, cut equivalence and single-use plans, and prefer MCP in the project skill.
19. [x] Verify live USB, Bluetooth, Bluetooth and USB status in one read-only MCP session with USB attached.
20. [x] Confirm four Bluetooth pages in one physical MCP batch with a native two-page cut interval.
21. [x] Share one host-wide flock across CLI and MCP printer sessions, including the Bluetooth worker.
22. [x] Support authenticated Streamable HTTP with optional local TLS, mandatory remote TLS and independent plans per session.
23. [x] Compare raw and PackBits printing over USB and Bluetooth via Streamable HTTP and record the default selection rationale in DESIGN.md.
24. [x] Add experimental profiles for the three documented raster families, with model-specific command and media checks in CLI and MCP.
25. [ ] Confirm experimental status frames, USB descriptors, physical margins and cut behavior on hardware. Record PT-P710BT and PT-P900W model bytes. Verify PT-P950NW SPP with the optional adapter. Keep PT-P750W and PT-E550W USB offline pending a supported media check.
26. [x] Report USB, Bluetooth and direct network support separately in the CLI, MCP catalog and design matrix.
27. [x] Implement experimental TCP 9100 submission for four LAN profiles, SNMP preflight for three and per-target MCP permissions. Verify with loopback peers.
28. [ ] Validate SNMP frames, media checks, streaming across groups and cuts on LAN hardware.
29. [x] Confirm one PT-P910BT USB completion on 36 mm tape with a combined calibration label. Inspect the existing sample before any further print.
30. [x] Estimate lead, tape consumption and efficiency in CLI dry runs and MCP plans.
31. [x] Unify destination flags, remove the chain command, group MCP devices by profile and mark offline width assumptions. Optimize shorter final cut groups.
32. [ ] Verify shorter final groups on hardware with an authorized batch.
33. [x] Select USB printers by serial from CLI and MCP, retaining single-device selection when omitted.
34. [ ] Verify individual selection with two USB devices of the same model attached.
35. [x] Resolve CLI and MCP destinations from model, transport, address and USB serial. Prefer matching PT-P910BT USB and support explicit width filtering.
36. [ ] Validate width, media and color filtering on multiple physical printers with different cassettes.
37. [x] Guard CLI and MCP submission by tape type, background and text color and support opt-in candidate filtering.
38. [x] Unify tape filters, expose offline tape condition lists and detect the installed width on request for MCP previews and plans.
39. [x] Compare the Android SDK Bluetooth serial with the USB descriptor on one PT-P910BT using the standalone probe.
40. [x] Identify PT-P910BT over RFCOMM and share unit locks across USB and Bluetooth in CLI and MCP.
41. [ ] Verify parallel operation with two physical PT-P910BT units and investigate serial support on experimental transports.
42. [x] Hold locks for two seconds after RFCOMM close and verify automatic USB selection with CLI and MCP.
43. [x] Share USB close timestamps and wait only the remainder of five seconds before RFCOMM open. Verify CLI and MCP on PT-P910BT.
44. [x] Cache verified Classic identities for automatic USB preference across CLI and MCP while keeping live device locks.
45. [x] Default CLI and MCP to transport-priority auto selection, retain cross-transport unique selection and compare live status timings.
46. [x] Share CLI and MCP build information, split command help, add macOS CI and inspect the source distribution.
