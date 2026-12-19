package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type bearerTransport struct{ http.RoundTripper }

func (b bearerTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	req := r.Clone(r.Context())
	req.Header.Set("Authorization", "Bearer test-secret")
	return b.RoundTripper.RoundTrip(req)
}

func TestMCPHTTP(t *testing.T) {
	for _, ro := range []bool{false, true} {
		t.Run(map[bool]string{true: "read-only", false: "print"}[ro], func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
			defer cancel()
			var writes atomic.Int32
			s := &printerMCP{connect: func(_ model, addr string, use usePrinter) error {
				frame := make([]byte, 32)
				copy(frame, "\x80\x20B0x0")
				frame[10], frame[11] = 9, 1
				return use(frame, "", func(j printJob, more bool) ([]byte, error) {
					writes.Add(1)
					j.timings[0].confirmed = true
					frame[18] = 1
					return frame, nil
				})
			}}
			ready := make(chan http.Handler)
			stop := make(chan struct{})
			go s.dispatch(func() error {
				ready <- s.httpHandler(ro, "test-secret")
				<-stop
				return nil
			})
			defer close(stop)
			srv := httptest.NewTLSServer(<-ready)
			defer srv.Close()
			client := srv.Client()
			client.Transport = bearerTransport{client.Transport}
			connect := func() *mcp.ClientSession {
				c := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "0"}, nil)
				session, err := c.Connect(ctx, &mcp.StreamableClientTransport{Endpoint: srv.URL + "/mcp", HTTPClient: client, MaxRetries: -1}, nil)
				if err != nil {
					t.Fatal(err)
				}
				return session
			}
			a := connect()
			defer a.Close()
			list, err := a.ListTools(ctx, nil)
			if err != nil {
				t.Fatal(err)
			}
			found := false
			for _, tool := range list.Tools {
				if tool.Name == "print_labels" {
					found = true
				}
			}
			if found == ro {
				t.Fatal("wrong print access")
			}
			call := func(c *mcp.ClientSession, name string, in any, wantErr bool) *mcp.CallToolResult {
				r, err := c.CallTool(ctx, &mcp.CallToolParams{Name: name, Arguments: in})
				if err != nil || r.IsError != wantErr {
					t.Fatalf("%s: %+v %v", name, r, err)
				}
				return r
			}
			plan := func(c *mcp.ClientSession, text string) printRequest {
				r := call(c, "plan_print", batchInput{destination: destination{Transport: "usb"}, Labels: []labelInput{{Text: text}}}, false)
				return printRequest{r.StructuredContent.(map[string]any)["planId"].(string), true}
			}
			pa := plan(a, "A")
			if ro {
				return
			}
			b := connect()
			defer b.Close()
			pb := plan(b, "B")
			call(b, "print_labels", pa, true)
			call(a, "print_labels", pb, true)
			call(a, "print_labels", pa, false)
			call(a, "print_labels", pa, true)
			call(b, "print_labels", pb, false)
			if writes.Load() != 2 {
				t.Fatal(writes.Load())
			}
		})
	}
}

func TestMCPHTTPGuards(t *testing.T) {
	h := new(printerMCP).httpHandler(false, "test-secret")
	for _, tc := range []struct {
		method, auth, origin string
		want                 int
	}{
		{"POST", "", "", 401}, {"DELETE", "Bearer wrong", "", 401}, {"GET", "Bearer test-secret", "https://example.org", 403},
	} {
		r := httptest.NewRequest(tc.method, "/mcp", nil)
		if tc.auth != "" {
			r.Header.Set("Authorization", tc.auth)
		}
		if tc.origin != "" {
			r.Header.Set("Origin", tc.origin)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != tc.want {
			t.Fatal(w.Code)
		}
	}
	t.Setenv("PTOUCHER_MCP_TOKEN", "")
	if err := serveMCP([]string{"--http", "127.0.0.1:0"}); err == nil || !strings.Contains(err.Error(), "TOKEN") {
		t.Fatal(err)
	}
	t.Setenv("PTOUCHER_MCP_TOKEN", "test-secret")
	for _, args := range [][]string{{"--http", ":0"}, {"--http", "0.0.0.0:0"}, {"--tls-cert", "cert"}, {"--http", "127.0.0.1:0", "--tls-key", "key"}, {"--http="}} {
		if err := serveMCP(args); err == nil {
			t.Fatal(args)
		}
	}
}
