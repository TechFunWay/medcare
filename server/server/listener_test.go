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
		name         string
		fnOSApp      bool
		wantLoopback bool
	}{
		{name: "ordinary binary listens on all interfaces", wantLoopback: false},
		{name: "fnOS direct port also listens on all interfaces", fnOSApp: true, wantLoopback: false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// macOS 的 Unix socket 路径有长度上限；t.TempDir 会带上很长的测试名。
			dir, err := os.MkdirTemp("", "mc-listen-")
			if err != nil {
				t.Fatalf("create temp dir: %v", err)
			}
			defer os.RemoveAll(dir)
			cfg := config.Config{
				Port:          0,
				FnOSApp:       tt.fnOSApp,
				GatewaySocket: filepath.Join(dir, "app.sock"),
				GatewayPrefix: "/app/techfunway-medcare",
			}
			listeners, err := listen(cfg)
			if err != nil {
				t.Fatalf("listen: %v", err)
			}
			defer func() {
				for _, binding := range listeners {
					_ = binding.Listener.Close()
				}
			}()

			tcpAddr, ok := listeners[0].Listener.Addr().(*net.TCPAddr)
			if !ok {
				t.Fatalf("first listener is %T, want TCP", listeners[0].Listener.Addr())
			}
			if tcpAddr.IP.IsLoopback() != tt.wantLoopback {
				t.Fatalf("TCP bind = %s, loopback=%v, want %v", tcpAddr, tcpAddr.IP.IsLoopback(), tt.wantLoopback)
			}
			if tt.fnOSApp {
				if len(listeners) != 2 || !listeners[1].IsFnOSGateway {
					t.Fatalf("fnOS listeners = %d, want TCP plus trusted Unix gateway", len(listeners))
				}
				if _, ok := listeners[1].Listener.Addr().(*net.UnixAddr); !ok {
					t.Fatalf("gateway listener is %T, want Unix", listeners[1].Listener.Addr())
				}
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
