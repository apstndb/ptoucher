# PT-P910BT serial probe

Standalone Android 8+ diagnostic for a paired, idle PT-P910BT. The app
opens a Bluetooth Classic channel through Brother Print SDK for Android,
calls `requestSerialNumber()` once per press and closes the driver. It
does not print or use the macOS printer lock. Stop other printer clients
before testing.

## Build

Use JDK 17 and Android SDK platform 36. Set `ANDROID_HOME`. Obtain the
[official Brother Android v4 SDK](https://support.brother.com/g/s/es/dev/en/mobilesdk/download/index.html)
under its own license. The tested package is 4.13.2. Extract the inner
`bpsdka4132.zip` and copy `bpsdka4132/libs/BrotherPrintLibrary.aar` to
`libs/BrotherPrintLibrary.aar` here. Alternatively pass
`-PbrotherAar=/absolute/path/to/BrotherPrintLibrary.aar` to Gradle.
Keep the SDK and the resulting APK out of source control.

```sh
./gradlew assembleDebug testDebugUnitTest lintDebug
adb install -r build/outputs/apk/debug/ptoucher-serial-probe-debug.apk
```

## Check one printer

1. Optionally record the 12-character USB descriptor from
   `./ptoucher discover --usb` on the Mac. Disconnect the USB cable.
2. Pair the printer in Android Bluetooth settings. Allow nearby devices
   in the probe and choose the paired PT-P910BT. The app uses the paired
   list and never starts discovery.
3. Optionally enter the USB descriptor including leading zeros. Tap
   **Read serial number**. Use **Show full serial** only in private.
4. **Copy redacted report** copies the stage, result code, Android API level
   and available comparison results. The serial and MAC address are omitted.

An open failure does not test the serial API. An `Unsupported` response
comes from the request itself. On success, compare all nine trailing
characters with the USB descriptor. A four-digit name match alone cannot
establish physical identity. The SDK value may be shorter than the number
on the manufacturer's label.
