package server

import (
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"smallgo/server/config"
)

func TestListenBindingByDeploymentMode(t *testing.T) {
	tests := []struct {
		name    string
		fnOSApp bool
	}{
		{name: "ordinary binary defaults to LAN IPv4"},
		{name: "fnOS direct port also defaults to LAN IPv4", fnOSApp: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir, err := os.MkdirTemp("", "mc-listen-")
			if err != nil {
				t.Fatalf("create temp dir: %v", err)
			}
			defer os.RemoveAll(dir)
			cfg := config.Config{Port: 0, FnOSApp: tt.fnOSApp, GatewaySocket: filepath.Join(dir, "app.sock"), GatewayPrefix: "/app/techfunway-medcare"}
			listeners, err := listen(cfg)
			if err != nil {
				t.Fatalf("listen: %v", err)
			}
			defer func() {
				for _, b := range listeners {
					_ = b.Listener.Close()
				}
			}()
			tcpCount := 0
			for _, b := range listeners {
				if b.IsFnOSGateway {
					if _, ok := b.Listener.Addr().(*net.UnixAddr); !ok {
						t.Fatalf("gateway listener is %T, want Unix", b.Listener.Addr())
					}
					continue
				}
				tcpCount++
				addr, ok := b.Listener.Addr().(*net.TCPAddr)
				if !ok {
					t.Fatalf("listener is %T, want TCP", b.Listener.Addr())
				}
				if addr.IP.To4() == nil || addr.IP.IsUnspecified() || !isLANIPv4(addr.IP) {
					t.Fatalf("TCP bind = %s, want concrete LAN IPv4 only", addr)
				}
			}
			if tcpCount == 0 {
				t.Fatal("no TCP listener")
			}
			if tt.fnOSApp && (len(listeners) != tcpCount+1 || !listeners[len(listeners)-1].IsFnOSGateway) {
				t.Fatalf("fnOS listeners = %d, want TCP plus trusted Unix gateway", len(listeners))
			}
		})
	}
}

func TestStripGatewayHeaders(t *testing.T) {
	handler := stripGatewayHeaders(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		for _, name := range []string{"X-Trim-Userid", "X-Trim-Username", "X-Trim-Isadmin"} {
			if got := r.Header.Get(name); got != "" {
				t.Fatalf("%s survived direct-port filtering: %q", name, got)
			}
		}
		if got := r.Header.Get("X-FnOS-Ticket"); got != "ticket" {
			t.Fatalf("X-FnOS-Ticket = %q, want ticket", got)
		}
		w.WriteHeader(http.StatusNoContent)
	}))

	req := httptest.NewRequest(http.MethodGet, "/api/health", nil)
	req.Header.Set("X-Trim-Userid", "1000")
	req.Header.Set("X-Trim-Username", "nas-admin")
	req.Header.Set("X-Trim-Isadmin", "true")
	req.Header.Set("X-FnOS-Ticket", "ticket")
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, req)
	if recorder.Code != http.StatusNoContent {
		t.Fatalf("status = %d, want %d", recorder.Code, http.StatusNoContent)
	}
}
