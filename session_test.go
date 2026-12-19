package main

import (
	"errors"
	"strings"
	"testing"
)

func TestBatchSession(t *testing.T) {
	for _, addr := range []string{"usb", "00:11:22:33:44:55"} {
		for _, tc := range []struct {
			name                  string
			wantOpens, wantGroups int
			wantErr               string
		}{
			{"success", 1, 3, ""},
			{"dry", 0, 0, ""},
			{"busy", 1, 0, "not ready"},
			{"invalid last label", 1, 0, "group 3"},
			{"disconnect", 1, 2, "lost connection"},
			{"changed tape", 1, 1, "media changed"},
		} {
			t.Run(addr+"/"+tc.name, func(t *testing.T) {
				args := []string{"print", "--half-cut", "--copies", "2"}
				if addr == "usb" {
					args = append(args, "--usb")
				} else {
					args = append(args, "--bluetooth", addr)
				}
				o, err := parsePrint(append(args, "A", "::", "B", "B", "::", "C"), strings.NewReader(""))
				if err != nil {
					t.Fatal(err)
				}
				o.dryRun = tc.name == "dry"
				if tc.name == "invalid last label" {
					o.labels[3] = " "
				}
				opens, closes, groups := 0, 0, 0
				err = runBatch(o, func(got string, use usePrinter) error {
					opens++
					defer func() { closes++ }()
					if got != addr {
						t.Fatal(got)
					}
					frame := make([]byte, 32)
					copy(frame, "\x80\x20B0x0")
					frame[10], frame[11] = 12, 1
					if tc.name == "busy" {
						frame[19] = 1
					}
					return use(frame, "", func(j printJob, more bool) ([]byte, error) {
						groups++
						if opens != 1 || closes != 0 || more != (groups < 3) || len(j.ends) != []int{2, 4, 2}[groups-1] || j.data[215] != 12 || j.media != 1 {
							t.Fatalf("invalid session at group %d", groups)
						}
						if tc.name == "disconnect" && groups == 2 {
							return nil, errors.New("lost connection")
						}
						reply := append([]byte(nil), frame...)
						reply[18] = 1
						if tc.name == "changed tape" {
							reply[11] = 4
						}
						return reply, nil
					})
				})
				if opens != tc.wantOpens || closes != opens || groups != tc.wantGroups {
					t.Fatal(opens, closes, groups, err)
				}
				if tc.wantErr == "" && err != nil || tc.wantErr != "" && (err == nil || !strings.Contains(err.Error(), tc.wantErr)) {
					t.Fatal(err)
				}
			})
		}
	}
}
