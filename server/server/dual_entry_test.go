package server

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestDirectAndGatewayRoutesAreIsolated(t *testing.T) {
	direct, _, _ := setupTestRouter(t)
	gateway, _ := setupFnOSTestRouter(t)

	tests := []struct {
		name    string
		handler http.Handler
		method  string
		path    string
		want    int
	}{
		{name: "direct health", handler: direct, method: http.MethodGet, path: "/api/health", want: http.StatusOK},
		{name: "direct fnos login absent", handler: direct, method: http.MethodPost, path: "/api/auth/fnos/login", want: http.StatusNotFound},
		{name: "direct gateway prefix absent", handler: direct, method: http.MethodGet, path: "/app/techfunway-smallgo/api/health", want: http.StatusNotFound},
		{name: "gateway direct api absent", handler: gateway, method: http.MethodGet, path: "/api/health", want: http.StatusNotFound},
		{name: "gateway health", handler: gateway, method: http.MethodGet, path: "/app/techfunway-smallgo/api/health", want: http.StatusOK},
		{name: "gateway fnos login requires identity", handler: gateway, method: http.MethodPost, path: "/app/techfunway-smallgo/api/auth/fnos/login", want: http.StatusUnauthorized},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req := httptest.NewRequest(tt.method, tt.path, nil)
			recorder := httptest.NewRecorder()
			tt.handler.ServeHTTP(recorder, req)
			if recorder.Code != tt.want {
				t.Fatalf("status = %d, want %d, body=%s", recorder.Code, tt.want, recorder.Body.String())
			}
		})
	}
}
