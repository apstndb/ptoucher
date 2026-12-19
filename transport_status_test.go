package main

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
)

func TestTransportCatalog(t *testing.T) {
	want := map[string]transports{
		"PT-P910BT": {verified, verified, unsupported},
		"PT-P900":   {experimental, unsupported, unsupported},
		"PT-P900W":  {experimental, unsupported, experimental},
		"PT-P950NW": {experimental, experimental, experimental},
		"PT-P710BT": {experimental, unimplemented, unsupported},
		"PT-P750W":  {offlineOnly, unsupported, experimental},
		"PT-E550W":  {offlineOnly, unsupported, experimental},
		"PT-P700":   {experimental, unsupported, unsupported},
		"PT-H500":   {experimental, unsupported, unsupported},
		"PT-E500":   {experimental, unsupported, unsupported},
	}
	var cli bytes.Buffer
	writeModels(&cli)
	rows := strings.Split(strings.TrimSpace(cli.String()), "\n")
	if rows[0] != "Build: "+currentBuild().links() {
		t.Fatal(rows[0])
	}
	rows = rows[1:]
	if len(rows) != len(want)+1 || len(profiles) != len(want) || !strings.Contains(rows[0], "Network") {
		t.Fatal(cli.String())
	}
	for i, p := range profiles {
		expected, ok := want[p.Name]
		if !ok || p.Transports != expected {
			t.Fatal(p)
		}
		delete(want, p.Name)
		f := strings.Fields(rows[i+1])
		if len(f) != 8 || f[0] != p.Name || f[1] != string(expected.USB) || f[2] != string(expected.Bluetooth) || f[3] != string(expected.Network) {
			t.Fatal(rows[i+1])
		}
		b, err := json.Marshal(listedProfile{profile: p, Devices: printerDevices{USBCount: new(int), BluetoothAddresses: []string{}}})
		if err != nil {
			t.Fatal(err)
		}
		var entry struct {
			Model                                string
			Transports                           map[string]support
			Devices                              *printerDevices
			Bluetooth, Experimental, OfflineOnly *bool
		}
		if err = json.Unmarshal(b, &entry); err != nil {
			t.Fatal(err)
		}
		tr := entry.Transports
		if entry.Model != p.Name || len(tr) != 3 || tr["usb"] != expected.USB || tr["bluetooth"] != expected.Bluetooth || tr["network"] != expected.Network {
			t.Fatal(string(b))
		}
		if entry.Devices == nil || entry.Devices.USBCount == nil || entry.Devices.BluetoothAddresses == nil || entry.Bluetooth != nil || entry.Experimental != nil || entry.OfflineOnly != nil {
			t.Fatal(string(b))
		}
		if _, _, err := (destination{Model: p.Name, Transport: "network"}).resolve(); err == nil {
			t.Fatal("missing IP accepted", p.Name)
		}
		for addr, s := range map[string]support{"usb": expected.USB, "00:11:22:33:44:55": expected.Bluetooth} {
			if (model(i).checkLive(addr) == nil) != (s == verified || s == experimental) {
				t.Fatal(p.Name, addr, s)
			}
		}
	}
}
