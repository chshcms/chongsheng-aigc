package middleware

import (
	"crypto/subtle"
	"fmt"
	"net/http"
	"os"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
)

// 轻量 Prometheus 指标：请求量、耗时与在途请求数，避免引入额外依赖。

type httpMetricKey struct {
	method string
	route  string
	status string
}

type httpMetricValue struct {
	count uint64
	sum   float64
}

type metricStore struct {
	mu       sync.Mutex
	requests map[httpMetricKey]*httpMetricValue
	inflight int
}

var httpMetrics = &metricStore{requests: map[httpMetricKey]*httpMetricValue{}}

// Metrics 采集 HTTP 请求指标，作为全局中间件使用。
func Metrics() gin.HandlerFunc {
	return func(c *gin.Context) {
		started := time.Now()
		httpMetrics.mu.Lock()
		httpMetrics.inflight++
		httpMetrics.mu.Unlock()

		c.Next()

		route := c.FullPath()
		if route == "" {
			route = "unmatched"
		}
		key := httpMetricKey{method: c.Request.Method, route: route, status: strconv.Itoa(c.Writer.Status())}
		elapsed := time.Since(started).Seconds()

		httpMetrics.mu.Lock()
		httpMetrics.inflight--
		value, ok := httpMetrics.requests[key]
		if !ok {
			value = &httpMetricValue{}
			httpMetrics.requests[key] = value
		}
		value.count++
		value.sum += elapsed
		httpMetrics.mu.Unlock()
	}
}

// MetricsHandler 以 Prometheus 文本格式输出指标；配置 CS_METRICS_TOKEN 时需携带令牌。
func MetricsHandler() gin.HandlerFunc {
	return func(c *gin.Context) {
		if token := strings.TrimSpace(os.Getenv("CS_METRICS_TOKEN")); token != "" {
			provided := strings.TrimSpace(strings.TrimPrefix(c.GetHeader("Authorization"), "Bearer "))
			if provided == "" {
				provided = strings.TrimSpace(c.GetHeader("X-Metrics-Token"))
			}
			if subtle.ConstantTimeCompare([]byte(provided), []byte(token)) != 1 {
				c.JSON(http.StatusUnauthorized, gin.H{"code": 401, "message": "metrics token required"})
				return
			}
		}

		httpMetrics.mu.Lock()
		keys := make([]httpMetricKey, 0, len(httpMetrics.requests))
		for key := range httpMetrics.requests {
			keys = append(keys, key)
		}
		sort.Slice(keys, func(i, j int) bool {
			if keys[i].method != keys[j].method {
				return keys[i].method < keys[j].method
			}
			if keys[i].route != keys[j].route {
				return keys[i].route < keys[j].route
			}
			return keys[i].status < keys[j].status
		})
		type snapshot struct {
			key   httpMetricKey
			value httpMetricValue
		}
		rows := make([]snapshot, 0, len(keys))
		for _, key := range keys {
			rows = append(rows, snapshot{key: key, value: *httpMetrics.requests[key]})
		}
		inflight := httpMetrics.inflight
		httpMetrics.mu.Unlock()

		var b strings.Builder
		b.WriteString("# HELP http_requests_total HTTP 请求总数\n")
		b.WriteString("# TYPE http_requests_total counter\n")
		for _, row := range rows {
			fmt.Fprintf(&b, "http_requests_total{method=\"%s\",route=\"%s\",status=\"%s\"} %d\n",
				escapeLabel(row.key.method), escapeLabel(row.key.route), escapeLabel(row.key.status), row.value.count)
		}
		b.WriteString("# HELP http_request_duration_seconds HTTP 请求耗时（秒）\n")
		b.WriteString("# TYPE http_request_duration_seconds summary\n")
		for _, row := range rows {
			labels := fmt.Sprintf("method=\"%s\",route=\"%s\",status=\"%s\"",
				escapeLabel(row.key.method), escapeLabel(row.key.route), escapeLabel(row.key.status))
			fmt.Fprintf(&b, "http_request_duration_seconds_sum{%s} %f\n", labels, row.value.sum)
			fmt.Fprintf(&b, "http_request_duration_seconds_count{%s} %d\n", labels, row.value.count)
		}
		b.WriteString("# HELP http_requests_in_flight 当前处理中的请求数\n")
		b.WriteString("# TYPE http_requests_in_flight gauge\n")
		fmt.Fprintf(&b, "http_requests_in_flight %d\n", inflight)

		c.Data(http.StatusOK, "text/plain; version=0.0.4; charset=utf-8", []byte(b.String()))
	}
}

func escapeLabel(value string) string {
	value = strings.ReplaceAll(value, "\\", "\\\\")
	value = strings.ReplaceAll(value, "\"", "\\\"")
	return strings.ReplaceAll(value, "\n", "\\n")
}
