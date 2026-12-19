package main

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"image/png"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func TestMCPTools(t *testing.T) {
	for _, readOnly := range []bool{true, false} {
		ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
		writes := 0
		s := &printerMCP{connect: func(_ model, addr string, use usePrinter) error {
			if addr != "usb" {
				return errors.New("wrong address")
			}
			frame := make([]byte, 32)
			copy(frame, "\x80\x20B0x0")
			frame[10], frame[11] = 9, 1
			frame[24], frame[25] = 1, 8
			return use(frame, "", func(j printJob, more bool) ([]byte, error) {
				writes++
				if more || len(j.ends) != 4 || j.media != 1 {
					return nil, errors.New("unexpected job")
				}
				for i := range j.timings {
					j.timings[i] = pageTiming{time.Millisecond, time.Second, time.Microsecond, true}
					if i == 0 {
						j.timings[i] = pageTiming{confirmed: true}
					}
				}
				frame[18] = 1
				return frame, nil
			})
		}}
		a, b := mcp.NewInMemoryTransports()
		exit := make(chan error, 1)
		go func() { exit <- s.run(ctx, readOnly, a) }()
		client := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "0"}, nil)
		session, err := client.Connect(ctx, b, nil)
		if err != nil {
			cancel()
			t.Fatal(err)
		}
		if got := session.InitializeResult().ServerInfo.Version; got != currentBuild().Version {
			cancel()
			t.Fatal(got)
		}
		list, err := session.ListTools(ctx, nil)
		if err != nil {
			cancel()
			t.Fatal(err)
		}
		names := map[string]bool{}
		for _, tool := range list.Tools {
			names[tool.Name] = true
			if tool.Annotations.ReadOnlyHint != (tool.Name != "print_labels") {
				t.Fatal(tool.Name)
			}
		}
		if !names["list_tape_conditions"] || !names["list_printers"] || !names["get_status"] || !names["preview_label"] || !names["plan_print"] || names["print_labels"] == readOnly {
			t.Fatal(names)
		}
		call := func(name string, args any, wantError bool) *mcp.CallToolResult {
			r, err := session.CallTool(ctx, &mcp.CallToolParams{Name: name, Arguments: args})
			if err != nil || r.IsError != wantError {
				t.Fatalf("%s: %+v %v", name, r, err)
			}
			return r
		}
		catalog := call("list_tape_conditions", map[string]string{"model": "P710BT"}, false)
		raw, err := json.Marshal(catalog.StructuredContent)
		var values tapeConditions
		if err != nil || json.Unmarshal(raw, &values) != nil || values.Model != "PT-P710BT" || len(values.Widths) != 6 || len(values.Media) != 2 {
			t.Fatal(string(raw), err)
		}
		call("list_tape_conditions", map[string]string{"model": "unknown"}, true)
		call("get_status", map[string]string{"transport": "usb"}, false)
		r := call("preview_label", map[string]any{"labels": []labelInput{{Text: "::"}}}, false)
		im := r.Content[0].(*mcp.ImageContent)
		if _, err := png.Decode(bytes.NewReader(im.Data)); err != nil {
			t.Fatal(err)
		}
		call("preview_label", batchInput{Format: "image", Labels: []labelInput{{Text: base64.StdEncoding.EncodeToString(im.Data)}}}, false)
		call("preview_label", batchInput{Format: "image", Labels: []labelInput{{Text: "./ptoucher"}}}, true)
		call("plan_print", map[string]any{"background": "", "labels": []labelInput{{Text: "A"}}}, true)
		two := 2
		batch := batchInput{tapeSpec: tapeSpec{"laminated", "white", "black"}, destination: destination{Transport: "usb"}, Labels: []labelInput{{Text: "A", Copies: &two}, {Text: "B", Copies: &two}}, Cut: cutInput{BetweenCopies: "half"}}
		r = call("plan_print", batch, false)
		var plan planResult
		data, err := json.Marshal(r.StructuredContent)
		if err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal(data, &plan); err != nil || plan.tapeSpec != batch.tapeSpec || plan.PlanID == "" || plan.CutEvery != 2 || plan.Compressed || len(plan.Pages) != 4 || plan.Pages[0].Cut != "half" || plan.Pages[1].Cut != "full" {
			t.Fatal(plan, err)
		}
		if plan.EstimatedLeadMM != 25 || plan.EstimatedTapeMM != plan.NominalMM+25 ||
			plan.EfficiencyPercent != 100*plan.NominalMM/plan.EstimatedTapeMM {
			t.Fatal(plan.TapeEstimate)
		}
		if !readOnly {
			call("print_labels", printRequest{plan.PlanID, false}, true)
			call("print_labels", printRequest{"invalid", true}, true)
			r = call("print_labels", printRequest{plan.PlanID, true}, false)
			data, _ := json.Marshal(r.StructuredContent)
			var result printResult
			if err := json.Unmarshal(data, &result); err != nil || result.Completed != 4 || result.TransferUS != 3000 || result.CompletionWaitUS != 3000000 {
				t.Fatal(result, err)
			}
			call("print_labels", printRequest{plan.PlanID, true}, true)
		}
		if err := session.Close(); err != nil {
			t.Fatal(err)
		}
		err = <-exit
		cancel()
		if err != nil || readOnly && writes != 0 || !readOnly && writes != 1 {
			t.Fatal(writes, err)
		}
	}
}

func TestMCPPlanMatchesCLI(t *testing.T) {
	two := 2
	in := batchInput{Labels: []labelInput{{Text: "工具", Copies: &two}, {Text: "部品", Copies: &two}}, Cut: cutInput{BetweenCopies: "half", BetweenLabels: "full", Final: "full"}}
	s := &printerMCP{}
	_, p, err := s.plan(t.Context(), in)
	if err != nil {
		t.Fatal(err)
	}
	cli, err := parsePrint(strings.Fields("print --half-cut --copies 2 工具 :: 部品"), strings.NewReader(""))
	if err != nil {
		t.Fatal(err)
	}
	jobs, err := prepareJobs(cli)
	if err != nil || !reflect.DeepEqual(s.pending.jobs, jobs) || p.Jobs != 1 {
		t.Fatal(p, err)
	}
}

func TestMCPFailClosed(t *testing.T) {
	for _, mode := range []string{"expired", "media", "uncertain", "replaced"} {
		writes := 0
		s := &printerMCP{connect: func(_ model, addr string, use usePrinter) error {
			f := make([]byte, 32)
			copy(f, "\x80\x20B0x0")
			f[10], f[11] = 9, 1
			if mode == "media" {
				f[10] = 12
			}
			return use(f, "", func(printJob, bool) ([]byte, error) { writes++; return nil, errors.New("timeout") })
		}}
		in := batchInput{destination: destination{Transport: "usb"}, Labels: []labelInput{{Text: "A"}}}
		_, plan, err := s.plan(t.Context(), in)
		if err != nil {
			t.Fatal(err)
		}
		if mode == "expired" {
			s.pending.created = time.Now().Add(-time.Hour)
		}
		if mode == "replaced" {
			if _, _, err := s.plan(t.Context(), in); err != nil {
				t.Fatal(err)
			}
		}
		for range 2 {
			if _, _, err := s.print(t.Context(), printRequest{plan.PlanID, true}); err == nil {
				t.Fatal(mode)
			}
		}
		if mode == "uncertain" && writes != 1 || mode != "uncertain" && writes != 0 {
			t.Fatal(mode, writes)
		}
	}
}

func TestUnexpectedBluetoothError(t *testing.T) {
	if err := bluetoothError(9, nil); !strings.Contains(err.Error(), "9") {
		t.Fatal(err)
	}
	if err := bluetoothError(-1, nil); !strings.Contains(err.Error(), "-1") {
		t.Fatal(err)
	}
}

func TestMCPBadPlans(t *testing.T) {
	for _, args := range []string{
		`{"labels":[]}`,
		`{"labels":[{"text":"A","copies":0}]}`,
		`{"labels":[{"text":"A","copies":99},{"text":"B"}]}`,
		`{"labels":[{"text":"A"}],"widthMm":4}`,
		`{"labels":[{"text":"A"}],"format":"file"}`,
		`{"labels":[{"text":"A"}],"cut":{"final":"half"}}`,
		`{"labels":[{"text":"A"}],"specialTape":true,"cut":{"betweenCopies":"half"}}`,
		`{"labels":[{"text":"A"}],"transport":"usb","address":"00:11:22:33:44:55"}`,
	} {
		var b batchInput
		if err := json.Unmarshal([]byte(args), &b); err != nil {
			t.Fatal(err)
		}
		if _, err := b.options(); err == nil {
			t.Fatal(args)
		}
	}
}
