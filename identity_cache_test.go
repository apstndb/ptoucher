package main

import (
	"os"
	"testing"
	"time"
)

func TestIdentityCache(t *testing.T) {
	cache := identityCache(t.TempDir())
	c := candidate{p910, "00:11:22:33:44:55"}
	now := time.Now()
	const id = "000AB1234"
	if err := cache.observe(c, id, now); err != nil {
		t.Fatal(err)
	}
	if got := cache.lookup(c, now); got != id {
		t.Fatal(got)
	}
	if cache.lookup(c, now.Add(identityLifetime)) != "" || cache.lookup(c, now.Add(-time.Hour)) != "" {
		t.Fatal("stale or future entry")
	}
	other := candidate{p910, "00:11:22:33:44:56"}
	data, err := os.ReadFile(cache.path(c))
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(cache.path(other), data, 0600); err != nil {
		t.Fatal(err)
	}
	if cache.lookup(other, now) != "" {
		t.Fatal("wrong address")
	}
	if err = cache.observe(c, "ABCDE1234", now); err == nil || cache.lookup(c, now) != "" {
		t.Fatal("identity change must invalidate and stop")
	}
}

func TestCachedSelection(t *testing.T) {
	cache := identityCache(t.TempDir())
	a := candidate{p910, "usb:000ABCDE1234"}
	b := candidate{p910, "00:11:22:33:44:55"}
	other := candidate{p910, "usb:000XXXXX1234"}
	if err := cache.observe(b, "ABCDE1234", time.Now()); err != nil {
		t.Fatal(err)
	}
	probes := 0
	s := selector{cache: cache, inventory: fixture(b, a), probe: func(c candidate) (printerStatus, error) { probes++; return matchingSerial(c) }}
	if _, addr, err := s.parseStatus([]string{"--select", "unique"}); err != nil || addr != a.addr || probes != 0 {
		t.Fatal(addr, err, probes)
	}
	for _, set := range [][]candidate{{b, other, a}, {a, b, other}, {b, other}} {
		s.inventory = fixture(set...)
		if _, _, err := s.parseStatus([]string{"--select", "unique"}); err == nil {
			t.Fatal("ambiguous selection", set)
		}
	}
	if probes != 1 {
		t.Fatal(probes)
	}
	mcp := printerMCP{inventory: fixture(b, a), cache: cache, connect: func(_ model, addr string, use usePrinter) error {
		if addr != a.addr {
			t.Fatal("unexpected Bluetooth probe")
		}
		probes++
		f := make([]byte, 32)
		copy(f, "\x80\x20B0x0")
		f[10], f[11] = 12, 1
		return use(f, "ABCDE1234", nil)
	}}
	o, err := mcp.options(t.Context(), batchInput{destination: destination{Select: "unique"}, Labels: []labelInput{{Text: "X"}}, AutoWidth: true})
	if err != nil || o.addr != a.addr || o.width != 12 || probes != 2 {
		t.Fatal(err, probes)
	}
	if err := os.WriteFile(cache.path(b), []byte("{"), 0600); err != nil {
		t.Fatal(err)
	}
	s.inventory = fixture(a, b)
	if _, addr, err := s.parseStatus([]string{"--select", "unique"}); err != nil || addr != a.addr || probes != 3 {
		t.Fatal(addr, err, probes)
	}
}
