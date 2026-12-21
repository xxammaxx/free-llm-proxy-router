package main

import (
	"context"
	"crypto/subtle"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httputil"
	"net/netip"
	"net/url"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/spf13/cobra"
)

func tailnetCommand() *cobra.Command {
	var listen, backend string
	cmd := &cobra.Command{
		Use:   "tailnet",
		Short: "Expose the authenticated router interface on Tailscale",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			addr, err := netip.ParseAddrPort(listen)
			if err != nil || addr.Port() == 0 || !isTailscaleAddress(addr.Addr()) {
				return fmt.Errorf("listen address must be assigned to tailscale0")
			}
			target, err := netip.ParseAddrPort(backend)
			if err != nil || !target.Addr().IsLoopback() || target.Port() == 0 {
				return fmt.Errorf("backend must use a loopback address and port")
			}
			dir := os.Getenv("CREDENTIALS_DIRECTORY")
			if dir == "" {
				return fmt.Errorf("router-auth systemd credential is required")
			}
			data, err := os.ReadFile(filepath.Join(dir, "router-auth"))
			if err != nil || strings.TrimSpace(string(data)) == "" {
				return fmt.Errorf("router-auth systemd credential is unavailable")
			}
			server := &http.Server{
				Addr: listen, Handler: tailnetHandler(&url.URL{Scheme: "http", Host: target.String()}, strings.TrimSpace(string(data))),
				ReadHeaderTimeout: 10 * time.Second, IdleTimeout: 60 * time.Second,
			}
			ctx, stop := signal.NotifyContext(cmd.Context(), os.Interrupt, syscall.SIGTERM)
			defer stop()
			done := make(chan struct{})
			go func() {
				defer close(done)
				<-ctx.Done()
				drain, cancel := context.WithTimeout(context.Background(), 25*time.Second)
				defer cancel()
				_ = server.Shutdown(drain)
			}()
			err = server.ListenAndServe()
			if !errors.Is(err, http.ErrServerClosed) {
				return err
			}
			<-done
			return nil
		},
	}
	cmd.Flags().StringVar(&listen, "listen", "", "Tailscale IP address and port")
	cmd.Flags().StringVar(&backend, "backend", "127.0.0.1:8081", "Loopback address and port of the router")
	return cmd
}

func isTailscaleAddress(addr netip.Addr) bool {
	device, err := net.InterfaceByName("tailscale0")
	if err != nil {
		return false
	}
	addrs, err := device.Addrs()
	if err != nil {
		return false
	}
	for _, candidate := range addrs {
		prefix, err := netip.ParsePrefix(candidate.String())
		if err == nil && prefix.Addr() == addr && !addr.IsLoopback() && !addr.IsUnspecified() {
			return true
		}
	}
	return false
}

func tailnetHandler(target *url.URL, token string) http.Handler {
	reverse := &httputil.ReverseProxy{
		Rewrite: func(r *httputil.ProxyRequest) {
			r.SetURL(target)
		},
		FlushInterval: -1,
	}
	protected := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		provided, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
		if !ok || token == "" || subtle.ConstantTimeCompare([]byte(provided), []byte(token)) != 1 {
			http.Error(w, "bearer authentication required", http.StatusUnauthorized)
			return
		}
		reverse.ServeHTTP(w, r)
	})
	mux := http.NewServeMux()
	mux.Handle("GET /health", reverse)
	mux.Handle("GET /v1/models", protected)
	mux.Handle("POST /v1/chat/completions", protected)
	mux.Handle("POST /v1/responses", protected)
	return mux
}
