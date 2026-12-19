package main

import (
	"errors"
	"net"
	"strings"
	"testing"
	"time"
)

func TestBluetoothWorker(t *testing.T) {
	for _, mode := range []string{"status", "multiple", "write failure", "open failure", "crash"} {
		t.Run(mode, func(t *testing.T) {
			parent, child := net.Pipe()
			defer parent.Close()
			defer child.Close()
			parent.SetDeadline(time.Now().Add(5 * time.Second))
			child.SetDeadline(time.Now().Add(5 * time.Second))
			done := make(chan error, 1)
			writes := 0
			go func() {
				err := bluetoothWorker("paired", child, child, func(addr string, use usePrinter) error {
					if mode == "open failure" {
						return errors.New("open failed")
					}
					return use([]byte("idle"), "ABCDE1234", func(j printJob, more bool) ([]byte, error) {
						writes++
						if !more && writes != 2 || string(j.data) != "sample" || len(j.ends) != 1 {
							return nil, errors.New("wrong group")
						}
						if mode == "crash" {
							child.Close()
						}
						if mode == "write failure" {
							return nil, errors.New("partial write")
						}
						j.timings[0] = pageTiming{confirmed: true, transfer: time.Millisecond}
						return []byte("ok"), nil
					})
				})
				child.Close()
				done <- err
			}()
			err := useBluetoothWorker(parent, parent, func(f []byte, serial string, send sendGroup) error {
				if serial != "ABCDE1234" || string(f) != "idle" {
					return errors.New("bad status")
				}
				if mode == "status" {
					return nil
				}
				for i := 0; i < 2; i++ {
					j := printJob{data: []byte("sample"), ends: []uint32{6}, timings: make([]pageTiming, 1)}
					reply, err := send(j, i == 0)
					if err != nil {
						return err
					}
					if string(reply) != "ok" || !j.timings[0].confirmed || j.timings[0].transfer != time.Millisecond {
						return errors.New("missing result")
					}
				}
				return nil
			})
			parent.Close()
			childErr := <-done
			if mode != "crash" && childErr != nil {
				t.Fatal(childErr)
			}
			want := map[string]string{"open failure": "open failed", "write failure": "partial write", "crash": "result unknown"}[mode]
			if want == "" && err != nil || want != "" && (err == nil || !strings.Contains(err.Error(), want)) {
				t.Fatal(err)
			}
			if writes != map[string]int{"multiple": 2, "write failure": 1, "crash": 1}[mode] {
				t.Fatal(writes)
			}
		})
	}
}
