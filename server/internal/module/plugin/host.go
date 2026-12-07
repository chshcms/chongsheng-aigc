package plugin

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/chongsheng-aigc/server/internal/core"
)

// 实例状态。
const (
	StatusRunning   = "running"
	StatusStopped   = "stopped"
	StatusUnhealthy = "unhealthy"
)

// 实例日志限制。
const (
	// maxLogLines 每个应用实例在内存中保留的日志条数。
	maxLogLines = 500
	// maxLogLineLen 单条日志最大字符数，超出截断，避免异常输出撑爆内存。
	maxLogLineLen = 2000
	// defaultLogTail 未指定 tail 时默认返回的日志条数。
	defaultLogTail = 200
)

// 日志级别。
const (
	LogLevelInfo  = "info"
	LogLevelWarn  = "warn"
	LogLevelError = "error"
)

// InstanceView 插件实例运行状态。
type InstanceView struct {
	Code        string `json:"code"`
	Runtime     string `json:"runtime"`
	Status      string `json:"status"`
	BaseURL     string `json:"baseUrl,omitempty"`
	HealthPath  string `json:"healthPath,omitempty"`
	LastError   string `json:"lastError,omitempty"`
	Restarts    int    `json:"restarts"`
	Pid         int    `json:"pid,omitempty"`
	StartedAt   string `json:"startedAt,omitempty"`
	LastCheckAt string `json:"lastCheckAt,omitempty"`
}

// LogEntry 插件实例日志条目，仅保存在内存中，不落库。
type LogEntry struct {
	Time  string `json:"time"`
	Level string `json:"level"`
	Line  string `json:"line"`
}

type instance struct {
	manifest    *Manifest
	status      string
	lastErr     string
	restarts    int
	pid         int
	// baseURL/port 为宿主实际使用的地址：process 运行时由宿主分配端口后写入。
	baseURL     string
	port        int
	startedAt   time.Time
	lastCheckAt time.Time
}

// logBuffer 并发安全的环形日志缓冲，最多保留 maxLogLines 条。
type logBuffer struct {
	mu    sync.Mutex
	lines []LogEntry
}

func (b *logBuffer) add(level, line string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.lines = append(b.lines, LogEntry{Time: formatTime(time.Now()), Level: level, Line: line})
	if len(b.lines) > maxLogLines {
		b.lines = b.lines[len(b.lines)-maxLogLines:]
	}
}

// tail 返回最近 n 条日志的副本；n <= 0 时返回全部。
func (b *logBuffer) tail(n int) []LogEntry {
	b.mu.Lock()
	defer b.mu.Unlock()
	if n <= 0 || n > len(b.lines) {
		n = len(b.lines)
	}
	out := make([]LogEntry, n)
	copy(out, b.lines[len(b.lines)-n:])
	return out
}

// lineWriter 按行把子进程输出写入日志缓冲，实现 io.Writer 后直接挂到 cmd.Stdout / cmd.Stderr。
type lineWriter struct {
	mu    sync.Mutex
	buf   []byte
	level string
	sink  func(level, line string)
}

func newLineWriter(level string, sink func(level, line string)) *lineWriter {
	return &lineWriter{level: level, sink: sink}
}

func (w *lineWriter) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.buf = append(w.buf, p...)
	for {
		idx := bytes.IndexByte(w.buf, '\n')
		if idx < 0 {
			break
		}
		w.emit(string(w.buf[:idx]))
		copy(w.buf, w.buf[idx+1:])
		w.buf = w.buf[:len(w.buf)-idx-1]
	}
	// 长时间没有换行的超长输出直接切段，避免无界增长。
	for len(w.buf) >= maxLogLineLen {
		w.emit(string(w.buf[:maxLogLineLen]))
		w.buf = w.buf[maxLogLineLen:]
	}
	return len(p), nil
}

// flush 输出最后一段没有换行符的内容。
func (w *lineWriter) flush() {
	w.mu.Lock()
	defer w.mu.Unlock()
	if len(w.buf) > 0 {
		w.emit(string(w.buf))
		w.buf = w.buf[:0]
	}
}

func (w *lineWriter) emit(raw string) {
	line := strings.TrimRight(raw, "\r")
	if strings.TrimSpace(line) == "" {
		return
	}
	if len(line) > maxLogLineLen {
		line = line[:maxLogLineLen]
	}
	w.sink(w.level, line)
}

var _ io.Writer = (*lineWriter)(nil)

// Host 插件宿主：管理插件实例生命周期、健康检查、日志与路由目标。
type Host struct {
	mu          sync.Mutex
	secret      string
	extraEnv    map[string]string
	storageRoot string
	instances   map[string]*instance
	procs       map[string]*exec.Cmd
	logs        map[string]*logBuffer
	client      *http.Client
}

// NewHost 创建插件宿主。CS_PLUGIN_HOST_SECRET 用于签发 Host API 令牌。
func NewHost() *Host {
	secret := strings.TrimSpace(os.Getenv("CS_PLUGIN_HOST_SECRET"))
	if secret == "" {
		secret = "cs-dev-plugin-host-secret"
	}
	return &Host{
		secret:    secret,
		extraEnv:  map[string]string{},
		instances: map[string]*instance{},
		procs:     map[string]*exec.Cmd{},
		logs:      map[string]*logBuffer{},
		client:    &http.Client{Timeout: 5 * time.Second},
	}
}

// SetExtraEnv 注入子进程公共环境变量（由装配层提供，如 DB 连接、主密钥等）。
// 子进程启动时自动追加这些变量，优先级低于 manifest.command 显式声明的 env。
func (h *Host) SetExtraEnv(env map[string]string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for k, v := range env {
		h.extraEnv[k] = v
	}
}

// SetStorageRoot 注入本地存储根目录；子进程启动目录默认取 <root>/apps/<code>。
func (h *Host) SetStorageRoot(root string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.storageRoot = strings.TrimSpace(root)
}

// Secret Host API 令牌密钥。
func (h *Host) Secret() string { return h.secret }

// logBufferLocked 获取或创建某应用的日志缓冲，调用方需持有 h.mu。
func (h *Host) logBufferLocked(code string) *logBuffer {
	buf, ok := h.logs[code]
	if !ok {
		buf = &logBuffer{}
		h.logs[code] = buf
	}
	return buf
}

// appendLog 写入一条实例日志（仅内存）。
func (h *Host) appendLog(code, level, line string) {
	h.mu.Lock()
	buf := h.logBufferLocked(code)
	h.mu.Unlock()
	buf.add(level, line)
}

// Logs 返回实例最近的日志，tail 为返回条数（1-500，默认 200）。
func (h *Host) Logs(code string, tail int) []LogEntry {
	if tail <= 0 {
		tail = defaultLogTail
	}
	if tail > maxLogLines {
		tail = maxLogLines
	}
	h.mu.Lock()
	buf, ok := h.logs[code]
	h.mu.Unlock()
	if !ok {
		return []LogEntry{}
	}
	return buf.tail(tail)
}

// List 返回全部插件实例状态，按应用标识排序。
func (h *Host) List() []InstanceView {
	h.mu.Lock()
	defer h.mu.Unlock()
	codes := make([]string, 0, len(h.instances))
	for code := range h.instances {
		codes = append(codes, code)
	}
	sort.Strings(codes)
	out := make([]InstanceView, 0, len(codes))
	for _, code := range codes {
		out = append(out, h.viewLocked(code, h.instances[code]))
	}
	return out
}

// viewLocked 组装实例视图，调用方需持有 h.mu。
func (h *Host) viewLocked(code string, inst *instance) InstanceView {
	view := InstanceView{
		Code: code, Status: inst.status, LastError: inst.lastErr, Restarts: inst.restarts,
		Pid: inst.pid, LastCheckAt: formatTime(inst.lastCheckAt), StartedAt: formatTime(inst.startedAt),
	}
	if inst.manifest != nil {
		view.Runtime = inst.manifest.Runtime
		view.BaseURL = inst.manifest.BaseURL
		view.HealthPath = inst.manifest.HealthPath
	}
	if inst.baseURL != "" {
		view.BaseURL = inst.baseURL
	}
	return view
}

// BaseURL 返回插件实际可访问地址；process 运行时优先使用宿主分配的地址。
func (h *Host) BaseURL(code string, m *Manifest) string {
	if m == nil {
		return ""
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if inst, ok := h.instances[code]; ok && inst.baseURL != "" {
		return inst.baseURL
	}
	return m.BaseURL
}

// freePort 申请一个本机空闲端口，供托管子进程监听；分配后立即释放，存在极小的抢占窗口。
func freePort() (int, error) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return 0, err
	}
	defer listener.Close()
	addr, ok := listener.Addr().(*net.TCPAddr)
	if !ok {
		return 0, fmt.Errorf("无法解析监听地址")
	}
	return addr.Port, nil
}

// portOfURL 从 baseUrl 中提取端口，便于向子进程注入 PORT。
func portOfURL(raw string) int {
	parsed, err := url.Parse(raw)
	if err != nil {
		return 0
	}
	port, _ := strconv.Atoi(parsed.Port())
	return port
}

// Ensure 确保插件实例可用；process 运行时按需拉起子进程。
func (h *Host) Ensure(ctx context.Context, code string, m *Manifest) error {
	if m == nil || m.Runtime == RuntimeNone {
		return nil
	}
	h.mu.Lock()
	inst, ok := h.instances[code]
	if !ok {
		inst = &instance{manifest: m}
		h.instances[code] = inst
	}
	inst.manifest = m
	if inst.status == StatusRunning {
		h.mu.Unlock()
		return nil
	}
	h.mu.Unlock()

	if m.Runtime == RuntimeProcess && strings.TrimSpace(m.Command) != "" {
		if err := h.startProcess(code, m); err != nil {
			h.markError(code, err)
			return coreUnavailable(code, err)
		}
	}
	// process 运行时使用宿主分配的地址做健康检查。
	effective := m
	if m.Runtime == RuntimeProcess {
		if base := h.BaseURL(code, m); base != "" && base != m.BaseURL {
			copied := *m
			copied.BaseURL = base
			effective = &copied
		}
	}
	if err := h.WaitHealthy(ctx, effective); err != nil {
		h.appendLog(code, LogLevelError, "健康检查失败："+err.Error())
		h.markError(code, err)
		return coreUnavailable(code, err)
	}
	h.mu.Lock()
	inst.status = StatusRunning
	inst.lastErr = ""
	inst.startedAt = time.Now().UTC()
	inst.lastCheckAt = time.Now().UTC()
	h.mu.Unlock()
	return nil
}

func coreUnavailable(code string, err error) error {
	return core.NewError(core.CodeDependency, "插件 "+code+" 不可用", http.StatusBadGateway).WithCause(err)
}

// resolveCommand 解析子进程可执行文件名。
// manifest 里统一写不带后缀的命令（如 "./my-app"），Windows 下若同目录存在
// my-app.exe 则自动补全，保证同一份 manifest 在 Windows 开发机与 Linux 服务器通用。
func resolveCommand(m *Manifest, dir string) string {
	name := m.Command
	if runtime.GOOS != "windows" || filepath.Ext(name) != "" {
		return name
	}
	exe := name + ".exe"
	if filepath.IsAbs(exe) {
		if _, err := os.Stat(exe); err == nil {
			return exe
		}
		return name
	}
	candidate := exe
	if dir != "" {
		candidate = filepath.Join(dir, exe)
	}
	if _, err := os.Stat(candidate); err == nil {
		// 必须带路径前缀：Windows 下不带分隔符的名字会走 PATH 查找，不会在当前目录找。
		return "./" + filepath.Base(exe)
	}
	return name
}

// processDir 子进程启动目录：历史 manifest 的 workDir 仅在目录真实存在时沿用，
// 其余情况（新包或过期相对路径）一律按存储目录推导。
func (h *Host) processDir(code string, m *Manifest) string {
	if dir := strings.TrimSpace(m.WorkDir); dir != "" {
		if st, err := os.Stat(dir); err == nil && st.IsDir() {
			if abs, err := filepath.Abs(dir); err == nil {
				return abs
			}
			return dir
		}
	}
	h.mu.Lock()
	root := strings.TrimSpace(h.storageRoot)
	h.mu.Unlock()
	if root == "" {
		root = filepath.Join("data", "storage")
	}
	dir, err := filepath.Abs(filepath.Join(root, "apps", code))
	if err != nil {
		return filepath.Join(root, "apps", code)
	}
	return dir
}

func (h *Host) startProcess(code string, m *Manifest) error {
	h.mu.Lock()
	if cmd, ok := h.procs[code]; ok && cmd.Process != nil {
		h.mu.Unlock()
		return nil
	}
	h.mu.Unlock()
	// process 运行时的地址：显式配置则沿用，否则由宿主分配本机空闲端口。
	baseURL := strings.TrimSpace(m.BaseURL)
	port := portOfURL(baseURL)
	h.mu.Lock()
	inst := h.instances[code]
	h.mu.Unlock()
	if baseURL == "" {
		// 每次启动重新分配端口，避免上次进程退出后端口被占用。
		allocated, err := freePort()
		if err != nil {
			h.appendLog(code, LogLevelError, "分配端口失败："+err.Error())
			return err
		}
		port = allocated
		baseURL = fmt.Sprintf("http://127.0.0.1:%d", port)
	}
	h.mu.Lock()
	if inst == nil {
		inst = &instance{manifest: m}
		h.instances[code] = inst
	}
	inst.baseURL = baseURL
	inst.port = port
	h.mu.Unlock()

	dir := h.processDir(code, m)
	cmd := exec.Command(resolveCommand(m, dir), m.Args...)
	if dir != "" {
		cmd.Dir = dir
	}
	env := []string{
		"CS_PLUGIN_APP_CODE=" + code,
		"CS_PLUGIN_BASE_URL=" + baseURL,
		"CS_PLUGIN_HOST_SECRET=" + h.secret,
	}
	// 追加装配层注入的公共 env（DB 连接、主密钥等）。
	h.mu.Lock()
	for k, v := range h.extraEnv {
		env = append(env, k+"="+v)
	}
	h.mu.Unlock()
	if port > 0 {
		env = append(env, "PORT="+strconv.Itoa(port), "CS_PLUGIN_PORT="+strconv.Itoa(port))
	}
	cmd.Env = append(os.Environ(), env...)
	// 直接接管子进程输出，避免 StdoutPipe + Wait 的读写竞态。
	stdout := newLineWriter(LogLevelInfo, func(level, line string) { h.appendLog(code, level, line) })
	stderr := newLineWriter(LogLevelError, func(level, line string) { h.appendLog(code, level, line) })
	cmd.Stdout = stdout
	cmd.Stderr = stderr
	if err := cmd.Start(); err != nil {
		h.appendLog(code, LogLevelError, "进程启动失败："+err.Error())
		return err
	}
	pid := 0
	if cmd.Process != nil {
		pid = cmd.Process.Pid
	}
	h.mu.Lock()
	h.procs[code] = cmd
	if inst, ok := h.instances[code]; ok {
		inst.restarts++
		inst.pid = pid
	}
	h.mu.Unlock()
	command := strings.TrimSpace(strings.Join(append([]string{m.Command}, m.Args...), " "))
	if port > 0 {
		h.appendLog(code, LogLevelInfo, fmt.Sprintf("进程已启动（pid=%d，port=%d，command=%s）", pid, port, command))
	} else {
		h.appendLog(code, LogLevelInfo, fmt.Sprintf("进程已启动（pid=%d，command=%s）", pid, command))
	}
	go func() {
		waitErr := cmd.Wait()
		stdout.flush()
		stderr.flush()
		h.mu.Lock()
		if current, ok := h.procs[code]; ok && current == cmd {
			delete(h.procs, code)
			if inst, ok := h.instances[code]; ok {
				if inst.status == StatusRunning {
					inst.status = StatusStopped
					inst.lastErr = "子进程已退出"
				}
				inst.pid = 0
			}
		}
		h.mu.Unlock()
		if waitErr != nil {
			h.appendLog(code, LogLevelError, "进程已退出（pid="+strconv.Itoa(pid)+"）："+waitErr.Error())
			return
		}
		h.appendLog(code, LogLevelInfo, "进程已退出（pid="+strconv.Itoa(pid)+"）")
	}()
	return nil
}

// WaitHealthy 轮询插件健康检查。
func (h *Host) WaitHealthy(ctx context.Context, m *Manifest) error {
	deadline := time.Now().Add(time.Duration(m.TimeoutSecs) * time.Second)
	var lastErr error
	for {
		if err := h.check(ctx, m); err == nil {
			return nil
		} else {
			lastErr = err
		}
		if time.Now().After(deadline) {
			return lastErr
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(150 * time.Millisecond):
		}
	}
}

func (h *Host) check(ctx context.Context, m *Manifest) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, m.BaseURL+m.HealthPath, nil)
	if err != nil {
		return err
	}
	resp, err := h.client.Do(req)
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode >= 400 {
		return fmt.Errorf("健康检查返回 %s", resp.Status)
	}
	return nil
}

func (h *Host) markError(code string, err error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	inst, ok := h.instances[code]
	if !ok {
		inst = &instance{}
		h.instances[code] = inst
	}
	inst.status = StatusUnhealthy
	inst.lastErr = err.Error()
	inst.lastCheckAt = time.Now().UTC()
}

// Stop 停止插件实例与子进程。
func (h *Host) Stop(code string) {
	h.mu.Lock()
	cmd, hasProc := h.procs[code]
	if hasProc {
		if cmd.Process != nil {
			_ = cmd.Process.Kill()
		}
		delete(h.procs, code)
	}
	if inst, ok := h.instances[code]; ok {
		inst.status = StatusStopped
		inst.pid = 0
		inst.lastCheckAt = time.Now().UTC()
	}
	h.mu.Unlock()
	if hasProc {
		h.appendLog(code, LogLevelWarn, "手动停止实例")
	}
}

// StopAll 停止全部插件实例。
func (h *Host) StopAll() {
	h.mu.Lock()
	codes := make([]string, 0, len(h.procs))
	for code := range h.procs {
		codes = append(codes, code)
	}
	h.mu.Unlock()
	for _, code := range codes {
		h.Stop(code)
	}
}

// Status 查询单个插件实例状态。
func (h *Host) Status(code string) InstanceView {
	h.mu.Lock()
	defer h.mu.Unlock()
	if inst, ok := h.instances[code]; ok {
		return h.viewLocked(code, inst)
	}
	return InstanceView{Code: code, Status: StatusStopped}
}

func formatTime(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.UTC().Format(time.RFC3339)
}
