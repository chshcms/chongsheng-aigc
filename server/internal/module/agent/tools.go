package agent

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/chongsheng-aigc/server/internal/core"
)

// ToolInfo 工具元信息，供后台展示与 Agent 节点引用。
type ToolInfo struct {
	Name        string   `json:"name"`
	Description string   `json:"description"`
	Args        []string `json:"args"`
}

type toolHandler func(ctx context.Context, args map[string]string) (string, error)

type toolEntry struct {
	info ToolInfo
	run  toolHandler
}

// ToolRegistry 内置工具注册表：代码注册、按名调用，参数只接受字符串键值。
type ToolRegistry struct {
	mu    sync.RWMutex
	tools map[string]toolEntry
}

// NewToolRegistry 创建注册表并注册内置工具。
func NewToolRegistry() *ToolRegistry {
	r := &ToolRegistry{tools: map[string]toolEntry{}}
	r.Register(ToolInfo{Name: "now", Description: "获取当前时间，可用 format 指定 Go 时间格式（默认 RFC3339）", Args: []string{"format"}},
		func(_ context.Context, args map[string]string) (string, error) {
			layout := strings.TrimSpace(args["format"])
			if layout == "" {
				layout = time.RFC3339
			}
			return time.Now().Format(layout), nil
		})
	r.Register(ToolInfo{Name: "calc", Description: "受限表达式计算，如 (2+3)*4、len(\"abc\")", Args: []string{"expr"}},
		func(_ context.Context, args map[string]string) (string, error) {
			return evalExpr(args["expr"], nil)
		})
	r.Register(ToolInfo{Name: "uuid", Description: "生成一个唯一 ID", Args: nil},
		func(_ context.Context, _ map[string]string) (string, error) {
			return core.NewID(), nil
		})
	r.Register(ToolInfo{Name: "json_get", Description: "从 JSON 文本按点路径取值，如 data.items.0.name", Args: []string{"json", "path"}},
		func(_ context.Context, args map[string]string) (string, error) {
			return jsonGetText(args["json"], args["path"])
		})
	return r
}

// Register 注册工具，同名覆盖。
func (r *ToolRegistry) Register(info ToolInfo, fn toolHandler) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.tools == nil {
		r.tools = map[string]toolEntry{}
	}
	r.tools[info.Name] = toolEntry{info: info, run: fn}
}

// List 工具清单，按名称排序。
func (r *ToolRegistry) List() []ToolInfo {
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make([]ToolInfo, 0, len(r.tools))
	for _, entry := range r.tools {
		args := entry.info.Args
		if args == nil {
			args = []string{}
		}
		out = append(out, ToolInfo{Name: entry.info.Name, Description: entry.info.Description, Args: args})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

// Invoke 按名调用工具，带超时与结果大小限制。
func (r *ToolRegistry) Invoke(ctx context.Context, name string, args map[string]string) (string, error) {
	r.mu.RLock()
	entry, ok := r.tools[name]
	r.mu.RUnlock()
	if !ok {
		return "", core.BadRequest("未注册的工具：" + name)
	}
	runCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	result, err := entry.run(runCtx, args)
	if err != nil {
		return "", core.BadRequest(fmt.Sprintf("工具 %s 执行失败：%s", name, err.Error()))
	}
	if len(result) > 16*1024 {
		result = truncate(result, 8000)
	}
	return result, nil
}
