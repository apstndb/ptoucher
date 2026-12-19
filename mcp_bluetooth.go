package main

import (
	"encoding/gob"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"time"
)

// See DESIGN.md. A second IOBluetooth open in a long-lived process can
// crash in the native run loop. Use the same executable for one complete
// Bluetooth session. No shell, paths or command lines come from the client.
type wireGroup struct {
	Data []byte
	Ends []uint32
	More bool
}
type wireTiming struct {
	Transfer, CompletionWait, ReadyWait time.Duration
	Confirmed                           bool
}
type wireReply struct {
	Frame   []byte
	Serial  string
	Timings []wireTiming
	Error   string
}

func mcpConnect(m model, addr string, use usePrinter) error {
	if isUSB(addr) {
		return m.withPrinter(addr, use)
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	cmd := exec.Command(exe, "internal-rfcomm", addr, m.String())
	cmd.Stderr = os.Stderr
	// Private pipe for encoded groups. The worker never reads commands from
	// the MCP connection or from a terminal.
	read, write, err := os.Pipe()
	if err != nil {
		return err
	}
	defer read.Close()
	defer write.Close()
	cmd.ExtraFiles = []*os.File{read}
	output, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	read.Close()
	err = useBluetoothWorker(write, output, use)
	write.Close()
	waitErr := cmd.Wait()
	if err != nil {
		return err
	}
	if waitErr != nil {
		return fmt.Errorf("the Bluetooth worker exited: %w", waitErr)
	}
	return nil
}

func useBluetoothWorker(w io.Writer, r io.Reader, use usePrinter) error {
	enc, dec := gob.NewEncoder(w), gob.NewDecoder(r)
	var initial wireReply
	if err := dec.Decode(&initial); err != nil {
		return fmt.Errorf("the Bluetooth worker stopped before status: %w", err)
	}
	if initial.Error != "" {
		return errors.New(initial.Error)
	}
	return use(initial.Frame, initial.Serial, func(j printJob, more bool) ([]byte, error) {
		if err := enc.Encode(wireGroup{j.data, j.ends, more}); err != nil {
			return nil, err
		}
		var reply wireReply
		if err := dec.Decode(&reply); err != nil {
			return nil, fmt.Errorf("print result unknown over Bluetooth, do not resend: %w", err)
		}
		if len(reply.Timings) != len(j.timings) {
			return nil, fmt.Errorf("incomplete Bluetooth timings")
		}
		for i, v := range reply.Timings {
			j.timings[i] = pageTiming{v.Transfer, v.CompletionWait, v.ReadyWait, v.Confirmed}
		}
		if reply.Error != "" {
			return nil, errors.New(reply.Error)
		}
		return reply.Frame, nil
	})
}

func bluetoothWorker(addr string, input io.Reader, output io.Writer, connect func(string, usePrinter) error) error {
	dec, enc := gob.NewDecoder(input), gob.NewEncoder(output)
	opened := false
	err := connect(addr, func(frame []byte, serial string, send sendGroup) error {
		opened = true
		if err := enc.Encode(wireReply{Frame: frame, Serial: serial}); err != nil {
			return err
		}
		for {
			var g wireGroup
			if err := dec.Decode(&g); err != nil {
				if err == io.EOF {
					return nil
				}
				return err
			}
			if len(g.Ends) == 0 || len(g.Ends) > 99 {
				return fmt.Errorf("invalid group size")
			}
			j := printJob{data: g.Data, ends: g.Ends, timings: make([]pageTiming, len(g.Ends))}
			f, err := send(j, g.More)
			reply := wireReply{Frame: f}
			if err != nil {
				reply.Error = err.Error()
			}
			for _, v := range j.timings {
				reply.Timings = append(reply.Timings, wireTiming{v.transfer, v.completionWait, v.readyWait, v.confirmed})
			}
			if e := enc.Encode(reply); e != nil {
				return e
			}
			if err != nil || !g.More {
				return nil
			}
		}
	})
	if err != nil && !opened {
		return enc.Encode(wireReply{Error: err.Error()})
	}
	return err
}
