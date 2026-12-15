package ai

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

// AI 日志中的上游原始请求/响应采集：
// 通过 httpClient 的 RoundTripper 统一抓取实际发往厂商的请求体与返回体，
// 落库时合并进 ai_usage_log / platform_ai_log 的 request_json / response_json。
const (
	// 单条日志整体字节上限，兼容 MySQL TEXT 64KB。
	logCapturePayloadLimit = 60000
	// 单个请求/响应体保留的最大字符数，避免日志无限膨胀。
	captureBodyLimit = 12000
	// 单次调用最多保留的交互条目数，轮询重复响应会自动折叠。
	captureMaxExchanges = 40
	// 请求/响应体读取上限，超出时以摘要替代，避免占用过多内存。
	captureMaxRequestBytes  = 16 << 20
	captureMaxResponseBytes = 8 << 20
)

type upstreamExchange struct {
	Method          string
	URL             string
	RequestHeaders  map[string]string
	RequestBody     any
	ResponseStatus  int
	ResponseHeaders map[string]string
	ResponseBody    any
	Error           string
	DurationMs      int64
	Repeat          int
}

type upstreamRequestLog struct {
	Step    int               `json:"step"`
	Method  string            `json:"method"`
	URL     string            `json:"url"`
	Headers map[string]string `json:"headers,omitempty"`
	Body    any               `json:"body,omitempty"`
	Repeat  int               `json:"repeat,omitempty"`
}

type upstreamResponseLog struct {
	Step       int               `json:"step"`
	Method     string            `json:"method"`
	URL        string            `json:"url"`
	Status     int               `json:"status,omitempty"`
	Headers    map[string]string `json:"headers,omitempty"`
	Body       any               `json:"body,omitempty"`
	Error      string            `json:"error,omitempty"`
	DurationMs int64             `json:"durationMs"`
	Repeat     int               `json:"repeat,omitempty"`
}

type upstreamCapture struct {
	mu    sync.Mutex
	items []upstreamExchange
}

type captureCtxKey struct{}

// withUpstreamCapture 给上下文挂载采集器；已存在时复用。
func withUpstreamCapture(ctx context.Context) (context.Context, *upstreamCapture) {
	if existing := captureFrom(ctx); existing != nil {
		return ctx, existing
	}
	c := &upstreamCapture{}
	return context.WithValue(ctx, captureCtxKey{}, c), c
}

// withUpstreamCaptureValue 把已有采集器绑定到新的上下文（如流式对话结算阶段）。
func withUpstreamCaptureValue(ctx context.Context, c *upstreamCapture) context.Context {
	if c == nil || captureFrom(ctx) != nil {
		return ctx
	}
	return context.WithValue(ctx, captureCtxKey{}, c)
}

func captureFrom(ctx context.Context) *upstreamCapture {
	if ctx == nil {
		return nil
	}
	c, _ := ctx.Value(captureCtxKey{}).(*upstreamCapture)
	return c
}

func (c *upstreamCapture) add(item upstreamExchange) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if n := len(c.items); n > 0 && sameCaptureItem(c.items[n-1], item) {
		c.items[n-1].Repeat++
		return
	}
	if len(c.items) >= captureMaxExchanges {
		return
	}
	c.items = append(c.items, item)
}

func sameCaptureItem(a, b upstreamExchange) bool {
	if a.Method != b.Method || a.URL != b.URL || a.ResponseStatus != b.ResponseStatus || a.Error != b.Error {
		return false
	}
	ab, _ := json.Marshal(a.RequestBody)
	bb, _ := json.Marshal(b.RequestBody)
	if !bytes.Equal(ab, bb) {
		return false
	}
	ab, _ = json.Marshal(a.ResponseBody)
	bb, _ = json.Marshal(b.ResponseBody)
	return bytes.Equal(ab, bb)
}

func (c *upstreamCapture) snapshot() ([]upstreamRequestLog, []upstreamResponseLog) {
	c.mu.Lock()
	defer c.mu.Unlock()
	reqs := make([]upstreamRequestLog, 0, len(c.items))
	resps := make([]upstreamResponseLog, 0, len(c.items))
	for i, item := range c.items {
		reqs = append(reqs, upstreamRequestLog{
			Step:    i + 1,
			Method:  item.Method,
			URL:     item.URL,
			Headers: item.RequestHeaders,
			Body:    item.RequestBody,
			Repeat:  item.Repeat,
		})
		resps = append(resps, upstreamResponseLog{
			Step:       i + 1,
			Method:     item.Method,
			URL:        item.URL,
			Status:     item.ResponseStatus,
			Headers:    item.ResponseHeaders,
			Body:       item.ResponseBody,
			Error:      item.Error,
			DurationMs: item.DurationMs,
			Repeat:     item.Repeat,
		})
	}
	return reqs, resps
}

// attachUpstreamCapture 把上下文里采集到的厂商原始请求/响应合并进日志。
func attachUpstreamCapture(ctx context.Context, row *UsageLog) {
	c := captureFrom(ctx)
	if c == nil {
		return
	}
	reqs, resps := c.snapshot()
	if len(reqs) == 0 {
		return
	}
	row.RequestJSON = mergeLogPayload(row.RequestJSON, "upstreamRequests", reqs)
	row.ResponseJSON = mergeLogPayload(row.ResponseJSON, "upstreamResponses", resps)
}

// mergeLogPayload 保留原有业务摘要，并把原始上游内容挂在同一 JSON 下。
func mergeLogPayload(base, key string, upstream any) string {
	out := map[string]any{}
	if strings.TrimSpace(base) != "" {
		var parsed any
		if err := json.Unmarshal([]byte(base), &parsed); err == nil {
			if obj, ok := parsed.(map[string]any); ok {
				out = obj
			} else {
				out["business"] = parsed
			}
		} else {
			out["business"] = base
		}
	}
	out[key] = upstream
	raw, err := json.Marshal(out)
	if err != nil {
		return truncateUTF8Bytes(base, logCapturePayloadLimit)
	}
	return truncateUTF8Bytes(string(raw), logCapturePayloadLimit)
}

type captureTransport struct {
	base http.RoundTripper
}

func (t *captureTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	c := captureFrom(req.Context())
	if c == nil {
		return t.base.RoundTrip(req)
	}
	started := time.Now()
	item := upstreamExchange{
		Method:         req.Method,
		URL:            req.URL.String(),
		RequestHeaders: captureHeaders(req.Header),
	}
	if req.Body != nil && req.Body != http.NoBody {
		ct := req.Header.Get("Content-Type")
		if req.ContentLength > captureMaxRequestBytes {
			item.RequestBody = fmt.Sprintf("[请求体 %d 字节，Content-Type=%s，已省略]", req.ContentLength, ct)
		} else {
			data, err := io.ReadAll(io.LimitReader(req.Body, captureMaxRequestBytes+1))
			switch {
			case err == nil && len(data) <= captureMaxRequestBytes:
				_ = req.Body.Close()
				req.Body = io.NopCloser(bytes.NewReader(data))
				item.RequestBody = captureBody(ct, data)
			case err == nil:
				req.Body = &multiReadCloser{Reader: io.MultiReader(bytes.NewReader(data), req.Body), Closer: req.Body}
				item.RequestBody = fmt.Sprintf("[请求体超过 %d 字节，Content-Type=%s，已省略]", captureMaxRequestBytes, ct)
			default:
				req.Body = &multiReadCloser{Reader: io.MultiReader(bytes.NewReader(data), req.Body), Closer: req.Body}
				item.RequestBody = fmt.Sprintf("[请求体读取失败: %v]", err)
			}
		}
	}

	resp, err := t.base.RoundTrip(req)
	if err != nil {
		item.Error = err.Error()
		item.DurationMs = time.Since(started).Milliseconds()
		c.add(item)
		return nil, err
	}
	item.ResponseStatus = resp.StatusCode
	item.ResponseHeaders = captureHeaders(resp.Header)
	ct := resp.Header.Get("Content-Type")

	switch {
	case strings.Contains(strings.ToLower(ct), "text/event-stream"):
		// 流式响应边读边收集，读取或关闭结束时入库。
		resp.Body = &captureStreamBody{
			ReadCloser: resp.Body,
			capture:    c,
			item:       item,
			started:    started,
		}
		return resp, nil
	case isTextContentType(ct):
		data, rerr := io.ReadAll(io.LimitReader(resp.Body, captureMaxResponseBytes+1))
		if rerr != nil {
			resp.Body = &multiReadCloser{Reader: io.MultiReader(bytes.NewReader(data), resp.Body), Closer: resp.Body}
			item.ResponseBody = fmt.Sprintf("[响应体读取失败: %v]", rerr)
		} else if len(data) > captureMaxResponseBytes {
			resp.Body = &multiReadCloser{Reader: io.MultiReader(bytes.NewReader(data), resp.Body), Closer: resp.Body}
			item.ResponseBody = fmt.Sprintf("[响应体超过 %d 字节，Content-Type=%s，已省略]", captureMaxResponseBytes, ct)
		} else {
			_ = resp.Body.Close()
			resp.Body = io.NopCloser(bytes.NewReader(data))
			item.ResponseBody = captureBody(ct, data)
		}
	default:
		length := resp.Header.Get("Content-Length")
		if length == "" {
			length = "未知"
		}
		item.ResponseBody = fmt.Sprintf("[二进制响应 Content-Type=%s Content-Length=%s]", ct, length)
	}
	item.DurationMs = time.Since(started).Milliseconds()
	c.add(item)
	return resp, nil
}

type multiReadCloser struct {
	io.Reader
	io.Closer
}

type captureStreamBody struct {
	io.ReadCloser
	capture *upstreamCapture
	item    upstreamExchange
	started time.Time
	buf     bytes.Buffer
	once    sync.Once
}

func (b *captureStreamBody) Read(p []byte) (int, error) {
	n, err := b.ReadCloser.Read(p)
	maxBytes := captureBodyLimit * 4
	if n > 0 && b.buf.Len() < maxBytes {
		remain := maxBytes - b.buf.Len()
		if n < remain {
			remain = n
		}
		b.buf.Write(p[:remain])
	}
	if err == io.EOF {
		b.finish()
	}
	return n, err
}

func (b *captureStreamBody) Close() error {
	b.finish()
	return b.ReadCloser.Close()
}

func (b *captureStreamBody) finish() {
	b.once.Do(func() {
		b.item.ResponseBody = truncateRunes(sanitizeCapturedText(b.buf.String()), captureBodyLimit)
		b.item.DurationMs = time.Since(b.started).Milliseconds()
		b.capture.add(b.item)
	})
}

func isTextContentType(ct string) bool {
	ct = strings.ToLower(strings.TrimSpace(ct))
	if ct == "" {
		return true
	}
	if strings.Contains(ct, "event-stream") {
		return false
	}
	return strings.Contains(ct, "json") ||
		strings.Contains(ct, "text/") ||
		strings.Contains(ct, "xml") ||
		strings.Contains(ct, "x-www-form-urlencoded")
}

var captureDataURLPattern = regexp.MustCompile(`data:([^,;"'\s]*);base64,([A-Za-z0-9+/=_-]+)`)

// sanitizeCapturedText 把内嵌的 base64 图片/音视频数据替换为长度摘要，其余原文保留。
func sanitizeCapturedText(text string) string {
	return captureDataURLPattern.ReplaceAllStringFunc(text, func(m string) string {
		sub := captureDataURLPattern.FindStringSubmatch(m)
		if len(sub) < 3 {
			return m
		}
		return fmt.Sprintf("data:%s;base64,<omitted %d chars>", sub[1], len(sub[2]))
	})
}

func captureBody(contentType string, data []byte) any {
	ct := strings.ToLower(strings.TrimSpace(contentType))
	trimmed := bytes.TrimSpace(data)
	if len(trimmed) == 0 {
		return ""
	}
	if strings.HasPrefix(ct, "multipart/") {
		return fmt.Sprintf("[multipart 表单请求体 %d 字节，二进制内容已省略]", len(data))
	}
	if strings.Contains(ct, "octet-stream") || strings.HasPrefix(ct, "image/") ||
		strings.HasPrefix(ct, "video/") || strings.HasPrefix(ct, "audio/") {
		return fmt.Sprintf("[二进制内容 %d 字节，Content-Type=%s]", len(data), contentType)
	}
	text := sanitizeCapturedText(string(trimmed))
	if utf8.RuneCountInString(text) <= captureBodyLimit && json.Valid([]byte(text)) {
		var v any
		if err := json.Unmarshal([]byte(text), &v); err == nil {
			return v
		}
	}
	return truncateRunes(text, captureBodyLimit)
}

func captureHeaders(h http.Header) map[string]string {
	if len(h) == 0 {
		return nil
	}
	out := make(map[string]string, len(h))
	for k, values := range h {
		lk := strings.ToLower(k)
		if lk == "authorization" || lk == "proxy-authorization" || lk == "cookie" ||
			lk == "set-cookie" || strings.Contains(lk, "api-key") || strings.Contains(lk, "apikey") ||
			strings.Contains(lk, "token") || strings.Contains(lk, "secret") {
			out[k] = "***"
			continue
		}
		v := strings.Join(values, ", ")
		if len(v) > 500 {
			v = truncateRunes(v, 500)
		}
		out[k] = v
	}
	return out
}

func truncateUTF8Bytes(s string, max int) string {
	if len(s) <= max {
		return s
	}
	const suffix = "…(日志超长已截断)"
	if max <= len(suffix) {
		return suffix[:max]
	}
	budget := max - len(suffix)
	var b strings.Builder
	for _, r := range s {
		size := utf8.RuneLen(r)
		if size < 0 {
			size = 1
		}
		if b.Len()+size > budget {
			break
		}
		b.WriteRune(r)
	}
	b.WriteString(suffix)
	return b.String()
}
