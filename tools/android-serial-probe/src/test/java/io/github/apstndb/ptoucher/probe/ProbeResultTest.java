package io.github.apstndb.ptoucher.probe;

import static org.junit.Assert.*;

import org.junit.Test;

public class ProbeResultTest {
    private static final String USB = "000A1B2C1234";
    private static final String NAME = "PT-P910BT1234";

    @Test public void requiresUsbDescriptorFormatWhenEntered() {
        assertTrue(ProbeResult.validUsb(""));
        assertTrue(ProbeResult.validUsb(USB));
        assertFalse(ProbeResult.validUsb("A1B2C1234"));
        assertFalse(ProbeResult.validUsb("000A1B2C1234X"));
        assertFalse(ProbeResult.validUsb("000A1B2-1234"));
    }

    @Test public void matchesDifferentRepresentationsWithoutLeakingValues() {
        check(USB, "exact match");
        check("A1B2C1234", "last 9 match");
        check("PREFIXA1B2C1234", "last 9 match");
        check("1234", "only last 4 verified");
        check("XYZ91234", "only last 4 verified");
        check("A1B2C5678", "no matching suffix");
    }

    private void check(String value, String expected) {
        ProbeResult r = ProbeResult.success(value, USB, NAME);
        assertEquals(value, r.serial);
        assertTrue(r.report.contains(expected));
        assertFalse(r.report.contains(value));
        assertFalse(r.report.contains(USB));
        assertFalse(r.report.contains(NAME));
        assertFalse(r.report.contains("1234"));
    }

    @Test public void handlesMissingResponse() {
        assertTrue(ProbeResult.success(null, USB, NAME).serial.isEmpty());
        assertTrue(ProbeResult.success(" \r\n", USB, NAME).report.contains("empty response"));
        assertTrue(ProbeResult.failure("requestSerialNumber", "Unsupported").serial.isEmpty());
    }

    @Test public void withoutUsbChecksOnlyFactorySuffix() {
        ProbeResult r = ProbeResult.success(" 001231234\r\n", "", NAME);
        assertEquals("001231234", r.serial);
        assertTrue(r.report.contains("suffix: match"));
        assertTrue(r.report.contains("Length: 9"));
        assertFalse(r.report.contains("USB"));
        assertTrue(ProbeResult.success("000000000", "", NAME).report.contains("different"));
        assertFalse(ProbeResult.success("000000000", "", "PT-P910BT").report.contains("suffix"));
    }
}
