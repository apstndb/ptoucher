package io.github.apstndb.ptoucher.probe;

final class ProbeResult {
    final String serial;
    final String report;

    private ProbeResult(String serial, String report) {
        this.serial = serial;
        this.report = report;
    }

    static ProbeResult failure(String stage, String code) {
        return new ProbeResult("", stage + " · " + code);
    }

    static boolean validUsb(String usb) {
        return usb.isEmpty() || usb.matches("000[A-Za-z0-9]{9}");
    }

    static ProbeResult success(String value, String usb, String deviceName) {
        if (value == null || value.trim().isEmpty()) {
            return failure("requestSerialNumber", "NoError, empty response");
        }
        String serial = value.trim();
        StringBuilder text = new StringBuilder("requestSerialNumber · NoError");
        text.append("\nLength: ").append(serial.length());
        if (!serial.equals(value)) text.append(" (raw length ").append(value.length()).append(')');
        if (deviceName.matches("PT-P910BT[0-9]{4}") && serial.length() >= 4) {
            text.append("\nBluetooth name suffix: ")
                    .append(serial.endsWith(deviceName.substring(9)) ? "match" : "different");
        }
        if (!usb.isEmpty()) text.append("\nUSB comparison: ").append(compare(serial, usb));
        return new ProbeResult(serial, text.toString());
    }

    private static String compare(String serial, String usb) {
        if (serial.equals(usb)) return "exact match";
        if (serial.endsWith(usb.substring(3))) return "last 9 match";
        if (serial.endsWith(usb.substring(8))) return "only last 4 verified";
        return "no matching suffix";
    }
}
