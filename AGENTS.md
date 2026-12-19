# ptoucher

Read DESIGN.md and TODO.md before changing the protocol or transport.
Use macOS with cgo enabled and Xcode Command Line Tools.
Rendering and its tests need UDEVGothic-Bold.ttf in ~/Library/Fonts or /Library/Fonts.
Run `go test ./...`, `go vet ./...`, and `go build -o .tmp/probe/ptoucher .`.
Use `go run . discover` for discovery. Only run `go run . status --bluetooth CLASSIC-ADDRESS`
with an idle PT-P910BT. Never send print commands as part of discovery or tests.

For USB changes, repeat the test, vet and build commands with `-tags libusb`
and use a separate output path such as .tmp/probe/ptoucher-usb. Install
libusb and pkg-config before building that variant. With one idle PT-P910BT
connected, run `go run -tags libusb . status --usb` for a hardware check.
