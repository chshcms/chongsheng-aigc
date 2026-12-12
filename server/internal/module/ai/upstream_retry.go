package ai

import (
	"context"
	"io"
	"log/slog"
	"math/rand"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// upstreamRetryAttempts 限流/临时错误的最大尝试次数（含首次请求）。
const upstreamRetryAttempts = 5

// retryableUpstreamStatus 限流与服务端临时错误可安全重试；其余错误直接返回。
func retryableUpstreamStatus(status int) bool {
	switch status {
	case http.StatusTooManyRequests, http.StatusBadGateway, http.StatusServiceUnavailable, http.StatusGatewayTimeout:
		return true
	}
	return false
}

// upstreamBackoff 指数退避（1s/2s/4s/8s...），叠加少量抖动避免并发任务同时重试。
func upstreamBackoff(attempt int) time.Duration {
	base := time.Duration(1<<(attempt-1)) * time.Second
	if base > 20*time.Second {
		base = 20 * time.Second
	}
	jitter := time.Duration(rand.Int63n(int64(base/2 + 1)))
	return base + jitter
}

// parseRetryAfter 解析上游 Retry-After（秒数或 HTTP 时间），无法解析时返回 0。
func parseRetryAfter(value string) time.Duration {
	value = strings.TrimSpace(value)
	if value == "" {
		return 0
	}
	if seconds, err := strconv.Atoi(value); err == nil && seconds > 0 {
		return time.Duration(seconds) * time.Second
	}
	if at, err := http.ParseTime(value); err == nil {
		if d := time.Until(at); d > 0 {
			return d
		}
	}
	return 0
}

func sleepWithContext(ctx context.Context, d time.Duration) bool {
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-timer.C:
		return true
	}
}

// doUpstream 执行上游 HTTP 请求；遇到 429 与 502/503/504 时按退避重试。
// build 每次尝试都会重新构造请求，保证 body 可重复读取。
func doUpstream(ctx context.Context, build func() (*http.Request, error)) (*http.Response, error) {
	for attempt := 1; ; attempt++ {
		req, err := build()
		if err != nil {
			return nil, err
		}
		resp, err := httpClient.Do(req)
		if err != nil {
			return nil, err
		}
		if !retryableUpstreamStatus(resp.StatusCode) || attempt >= upstreamRetryAttempts {
			return resp, nil
		}
		delay := upstreamBackoff(attempt)
		if wait := parseRetryAfter(resp.Header.Get("Retry-After")); wait > 0 {
			delay = wait
		}
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
		_ = resp.Body.Close()
		slog.Warn("上游限流或临时不可用，准备重试",
			"status", resp.StatusCode, "attempt", attempt, "delay", delay.String())
		if !sleepWithContext(ctx, delay) {
			return nil, ctx.Err()
		}
	}
}
