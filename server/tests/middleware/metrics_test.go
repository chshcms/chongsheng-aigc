package middleware_test

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	mw "github.com/chongsheng-aigc/server/internal/middleware"
	"github.com/gin-gonic/gin"
)

func TestMetricsExposition(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(mw.Metrics())
	r.GET("/ping", func(c *gin.Context) { c.String(http.StatusOK, "pong") })
	r.GET("/api/metrics", mw.MetricsHandler())

	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/ping", nil))
	if w.Code != http.StatusOK {
		t.Fatalf("ping status = %d", w.Code)
	}

	w = httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/metrics", nil))
	body := w.Body.String()
	for _, want := range []string{
		`http_requests_total{method="GET",route="/ping",status="200"} 1`,
		"http_request_duration_seconds_count",
		"# TYPE http_requests_in_flight gauge",
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("metrics body missing %q:\n%s", want, body)
		}
	}
}
