package agent_test

import (
	"context"
	"strings"
	"testing"

	agent "github.com/chongsheng-aigc/server/internal/module/agent"

	"github.com/chongsheng-aigc/server/internal/core"
)

// TestToolRegistryWhitelist 验证工具清单、白名单调用与结果截断。
func TestToolRegistryWhitelist(t *testing.T) {
	reg := agent.NewToolRegistry()
	infos := reg.List()
	names := make([]string, 0, len(infos))
	for _, info := range infos {
		names = append(names, info.Name)
	}
	want := []string{"calc", "json_get", "now", "uuid"}
	if strings.Join(names, ",") != strings.Join(want, ",") {
		t.Fatalf("工具清单异常: %v", names)
	}

	if _, err := reg.Invoke(context.Background(), "rm", nil); err == nil ||
		core.AsAppError(err).Code != core.CodeBadRequest {
		t.Fatalf("未注册工具应拒绝: %v", err)
	}
	if out, err := reg.Invoke(context.Background(), "calc", map[string]string{"expr": "(1+2)*3"}); err != nil || out != "9" {
		t.Fatalf("calc 工具异常: %q %v", out, err)
	}
	if _, err := reg.Invoke(context.Background(), "calc", map[string]string{"expr": "1/0"}); err == nil {
		t.Fatal("工具执行错误应透出")
	}
	if out, err := reg.Invoke(context.Background(), "json_get", map[string]string{"json": `{"a":1}`, "path": "a"}); err != nil || out != "1" {
		t.Fatalf("json_get 工具异常: %q %v", out, err)
	}
	if _, err := reg.Invoke(context.Background(), "json_get", map[string]string{"json": "bad", "path": "a"}); err == nil {
		t.Fatal("非法 JSON 工具调用应失败")
	}

	reg.Register(agent.ToolInfo{Name: "big"}, func(context.Context, map[string]string) (string, error) {
		return strings.Repeat("x", 20000), nil
	})
	out, err := reg.Invoke(context.Background(), "big", nil)
	if err != nil {
		t.Fatalf("big tool: %v", err)
	}
	if len([]rune(out)) != 8001 || !strings.HasSuffix(out, "…") {
		t.Fatalf("超长结果截断异常: %d", len([]rune(out)))
	}
}

// TestWorkflowRuntimeAndValidation 验证运行期节点错误、DAG 校验与子流程边界。
func TestWorkflowRuntimeAndValidation(t *testing.T) {
	svc, ctx := setupAgent(t)

	if _, err := svc.Save(ctx, "", agent.Input{Name: "  "}); err == nil ||
		core.AsAppError(err).Code != core.CodeBadRequest {
		t.Fatalf("空名称应拒绝: %v", err)
	}
	if _, err := svc.Save(ctx, "", agent.Input{Name: "坏 JSON", Kind: agent.KindWorkflow, GraphJSON: "{"}); err == nil ||
		core.AsAppError(err).Code != core.CodeBadRequest {
		t.Fatalf("非法图 JSON 应拒绝: %v", err)
	}
	if _, err := svc.Save(ctx, "", agent.Input{Name: "缺 ID", Kind: agent.KindWorkflow,
		GraphJSON: graphJSON(t, agent.Graph{Nodes: []agent.Node{{Type: "start"}}})}); err == nil ||
		core.AsAppError(err).Code != core.CodeBadRequest {
		t.Fatalf("节点缺 id 应拒绝: %v", err)
	}
	empty, err := svc.Save(ctx, "", agent.Input{Name: "空流程", Kind: agent.KindWorkflow, GraphJSON: "{}"})
	if err != nil {
		t.Fatalf("save empty workflow: %v", err)
	}
	if _, err := svc.Publish(ctx, empty.ID); err == nil ||
		core.AsAppError(err).Code != core.CodeBadRequest {
		t.Fatalf("空工作流发布应拒绝: %v", err)
	}
	if _, err := svc.Run(ctx, empty.ID, "   ", "member", "u1"); err == nil ||
		core.AsAppError(err).Code != core.CodeBadRequest {
		t.Fatalf("空输入运行应拒绝: %v", err)
	}

	runGraph := func(name string, graph agent.Graph, input string) (*agent.Run, error) {
		view, err := svc.Save(ctx, "", agent.Input{Name: name, Kind: agent.KindWorkflow, GraphJSON: graphJSON(t, graph)})
		if err != nil {
			t.Fatalf("save %s: %v", name, err)
		}
		return svc.Run(ctx, view.ID, input, "member", "u1")
	}
	// 运行期错误会落入运行记录（status=failed、errorMsg），而非直接返回 error。
	runFail := func(name string, graph agent.Graph, want string) {
		run, err := runGraph(name, graph, "x")
		if err != nil {
			t.Fatalf("run %s: %v", name, err)
		}
		if run.Status != agent.RunFailed || !strings.Contains(run.ErrorMsg, want) {
			t.Fatalf("%s 应执行失败且包含 %q: status=%s err=%s", name, want, run.Status, run.ErrorMsg)
		}
	}

	runFail("断链", agent.Graph{
		Nodes: []agent.Node{{ID: "s", Type: "start"}, {ID: "e", Type: "end"}},
		Edges: []agent.Edge{{From: "s", To: "ghost"}},
	}, "不存在的节点")

	runFail("未注册工具", agent.Graph{
		Nodes: []agent.Node{{ID: "s", Type: "start"}, {ID: "t", Type: "tool", Config: map[string]any{"tool": "rm"}}, {ID: "e", Type: "end"}},
		Edges: []agent.Edge{{From: "s", To: "t"}, {From: "t", To: "e"}},
	}, "未注册的工具")

	runFail("SSRF", agent.Graph{
		Nodes: []agent.Node{{ID: "s", Type: "start"}, {ID: "h", Type: "http", Config: map[string]any{"url": "http://127.0.0.1:8080/x"}}, {ID: "e", Type: "end"}},
		Edges: []agent.Edge{{From: "s", To: "h"}, {From: "h", To: "e"}},
	}, "公网")

	runFail("除零", agent.Graph{
		Nodes: []agent.Node{{ID: "s", Type: "start"}, {ID: "c", Type: "code", Config: map[string]any{"expr": "1/0"}}, {ID: "e", Type: "end"}},
		Edges: []agent.Edge{{From: "s", To: "c"}, {From: "c", To: "e"}},
	}, "除数不能为 0")

	runFail("循环", agent.Graph{
		Nodes: []agent.Node{{ID: "s", Type: "start"}, {ID: "e", Type: "end"}},
		Edges: []agent.Edge{{From: "s", To: "s"}},
	}, "循环")

	runFail("缺子流程", agent.Graph{
		Nodes: []agent.Node{{ID: "s", Type: "start"}, {ID: "f", Type: "subflow", Config: map[string]any{}}, {ID: "e", Type: "end"}},
		Edges: []agent.Edge{{From: "s", To: "f"}, {From: "f", To: "e"}},
	}, "agentId")

	if _, err := svc.Rollback(ctx, empty.ID, 99); err == nil ||
		core.AsAppError(err).Code != core.CodeNotFound {
		t.Fatalf("回滚不存在版本应 404: %v", err)
	}

	// 自引用子流程验证嵌套深度限制。
	self, err := svc.Save(ctx, "", agent.Input{Name: "自引用", Kind: agent.KindWorkflow,
		GraphJSON: graphJSON(t, agent.Graph{Nodes: []agent.Node{{ID: "s", Type: "start"}, {ID: "e", Type: "end"}}}),
	})
	if err != nil {
		t.Fatalf("save self: %v", err)
	}
	selfGraph := agent.Graph{
		Nodes: []agent.Node{
			{ID: "s", Type: "start"},
			{ID: "f", Type: "subflow", Config: map[string]any{"agentId": self.ID}},
			{ID: "e", Type: "end"},
		},
		Edges: []agent.Edge{{From: "s", To: "f"}, {From: "f", To: "e"}},
	}
	if _, err := svc.Save(ctx, self.ID, agent.Input{Name: "自引用", Kind: agent.KindWorkflow, GraphJSON: graphJSON(t, selfGraph)}); err != nil {
		t.Fatalf("update self: %v", err)
	}
	if run, err := svc.Run(ctx, self.ID, "x", "member", "u1"); err != nil {
		t.Fatalf("run self: %v", err)
	} else if run.Status != agent.RunFailed || !strings.Contains(run.ErrorMsg, "嵌套层级") {
		t.Fatalf("子流程嵌套应限制深度: status=%s err=%s", run.Status, run.ErrorMsg)
	}

	// 子流程引用不存在的版本应明确 404。
	missingVersion := agent.Graph{
		Nodes: []agent.Node{
			{ID: "s", Type: "start"},
			{ID: "f", Type: "subflow", Config: map[string]any{"agentId": self.ID, "version": float64(99)}},
			{ID: "e", Type: "end"},
		},
		Edges: []agent.Edge{{From: "s", To: "f"}, {From: "f", To: "e"}},
	}
	if _, err := svc.Save(ctx, self.ID, agent.Input{Name: "缺版本", Kind: agent.KindWorkflow, GraphJSON: graphJSON(t, missingVersion)}); err != nil {
		t.Fatalf("update self: %v", err)
	}
	if run, err := svc.Run(ctx, self.ID, "x", "member", "u1"); err != nil {
		t.Fatalf("run self: %v", err)
	} else if run.Status != agent.RunFailed || !strings.Contains(run.ErrorMsg, "子流程版本不存在") {
		t.Fatalf("子流程版本不存在应失败: status=%s err=%s", run.Status, run.ErrorMsg)
	}
}
