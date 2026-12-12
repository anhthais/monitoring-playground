package httpx

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"

	"paylens/internal/platform/obs"
	"paylens/internal/platform/obs/obstest"
)

func TestREDMetricsUseRouteTemplate(t *testing.T) {
	tel := obs.Nop()
	engine, api := New(tel, "test", nil)
	api.GET("/orders/:id", func(c *gin.Context) { c.Status(http.StatusTeapot) })

	for _, path := range []string{"/orders/1", "/orders/2", "/healthz"} {
		engine.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, path, nil))
	}

	got := obstest.Value(t, tel.Registry, "http_server_request_duration_seconds",
		map[string]string{"method": "GET", "route": "/orders/:id", "status_code": "418"})
	if got != 2 {
		t.Fatalf("request count for /orders/:id = %v, want 2", got)
	}
	if got := obstest.Value(t, tel.Registry, "http_server_request_duration_seconds",
		map[string]string{"route": "/healthz"}); got != -1 {
		t.Fatalf("admin routes must not be measured, got %v", got)
	}
}
