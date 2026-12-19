package main

import (
	"context"
	"crypto/subtle"
	"crypto/tls"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func serveMCP(args []string) error {
	fs := flag.NewFlagSet("mcp", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	network := make(networkPrinters)
	fs.Func("network-printer", "", network.add)
	readOnly := fs.Bool("read-only", false, "")
	addr := fs.String("http", "", "")
	cert := fs.String("tls-cert", "", "")
	key := fs.String("tls-key", "", "")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 0 {
		return fmt.Errorf("unexpected MCP argument %q", fs.Arg(0))
	}
	var empty string
	fs.Visit(func(f *flag.Flag) {
		if f.Name != "network-printer" && f.Value.String() == "" {
			empty = f.Name
		}
	})
	if empty != "" {
		return fmt.Errorf("--%s requires a nonempty value", empty)
	}
	s := &printerMCP{cache: localIdentityCache(), inventory: localInventory, network: network, connect: mcpConnect}
	if *addr == "" {
		if *cert != "" || *key != "" {
			return fmt.Errorf("TLS options require --http")
		}
		return s.run(context.Background(), *readOnly, &mcp.StdioTransport{})
	}
	token := os.Getenv("PTOUCHER_MCP_TOKEN")
	if token == "" || strings.ContainsAny(token, " \t\r\n") {
		return fmt.Errorf("set PTOUCHER_MCP_TOKEN to a random bearer token without whitespace")
	}
	if (*cert == "") != (*key == "") {
		return fmt.Errorf("provide both --tls-cert and --tls-key")
	}
	tcp, err := net.ResolveTCPAddr("tcp", *addr)
	if err != nil {
		return err
	}
	if !tcp.IP.IsLoopback() && *cert == "" {
		return fmt.Errorf("non-loopback HTTP requires --tls-cert and --tls-key")
	}
	var tlsConfig *tls.Config
	scheme := "http"
	if *cert != "" {
		pair, err := tls.LoadX509KeyPair(*cert, *key)
		if err != nil {
			return err
		}
		tlsConfig = &tls.Config{Certificates: []tls.Certificate{pair}, MinVersion: tls.VersionTLS12}
		scheme = "https"
	}
	ln, err := net.ListenTCP("tcp", tcp)
	if err != nil {
		return err
	}
	defer ln.Close()
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	return s.dispatch(func() error {
		srv := &http.Server{
			Handler:           s.httpHandler(*readOnly, token),
			TLSConfig:         tlsConfig,
			ReadHeaderTimeout: 5 * time.Second,
			ReadTimeout:       30 * time.Second,
			IdleTimeout:       time.Minute,
		}
		// Stop accepting work on shutdown. The main dispatch loop waits for
		// any active printer call before returning, even on a lost connection.
		go func() {
			<-ctx.Done()
			srv.Close()
		}()
		fmt.Fprintf(os.Stderr, "ptoucher MCP listening on %s://%s/mcp (read-only=%t)\n", scheme, ln.Addr(), *readOnly)
		var err error
		if tlsConfig != nil {
			err = srv.ServeTLS(ln, "", "")
		} else {
			err = srv.Serve(ln)
		}
		if err == http.ErrServerClosed {
			return nil
		}
		return err
	})
}

func (s *printerMCP) httpHandler(readOnly bool, token string) http.Handler {
	h := mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server {
		// The SDK calls this factory once per new stateful session. Share
		// the main-thread queue, but never another client's pending plan.
		session := &printerMCP{cache: s.cache, inventory: s.inventory, network: s.network, queue: s.queue, done: s.done, connect: s.connect}
		return session.server(readOnly)
	}, &mcp.StreamableHTTPOptions{SessionTimeout: 15 * time.Minute, MaxRequestBodyBytes: 16 << 20})
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/mcp" {
			http.NotFound(w, r)
			return
		}
		// This endpoint only accepts native clients. Reject browser origins
		// on all methods, including the standalone SSE stream.
		if len(r.Header.Values("Origin")) != 0 {
			http.Error(w, "browser origins are not allowed", http.StatusForbidden)
			return
		}
		if len(r.Header.Values("Authorization")) != 1 || subtle.ConstantTimeCompare([]byte(r.Header.Get("Authorization")), []byte("Bearer "+token)) != 1 {
			w.Header().Set("WWW-Authenticate", `Bearer realm="ptoucher"`)
			http.Error(w, "invalid bearer token", http.StatusUnauthorized)
			return
		}
		h.ServeHTTP(w, r)
	})
}
