package agent_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	agent "github.com/chongsheng-aigc/server/internal/module/agent"

	"github.com/chongsheng-aigc/server/internal/config"
	"github.com/chongsheng-aigc/server/internal/core"
	"github.com/chongsheng-aigc/server/internal/infra/database"
)

func setupAgent(t *testing.T) (*agent.Service, context.Context) {
	t.Helper()
	dsn := "file:" + strings.ReplaceAll(t.Name(), "/", "_") + "?mode=memory&cache=shared"
	db, err := database.Open(config.DBConfig{Driver: "sqlite", DSN: dsn})
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	mod := agent.NewModule(db)
	if _, err := database.Migrate(context.Background(), db, []core.Module{mod}, true); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	mod.SetExecutor(agent.NewExecutor(nil, nil))
	ctx := core.WithTenant(context.Background(), &core.TenantContext{
		ID: "t1", Code: "alpha", Name: "Alpha", Mode: "shared", AIMode: "platform",
	})
	return mod.Service(), ctx
}

func graphJSON(t *testing.T, graph agent.Graph) string {
	t.Helper()
	raw, err := json.Marshal(graph)
	if err != nil {
		t.Fatalf("marshal graph: %v", err)
	}
	return string(raw)
}

func TestWorkflowRunTemplateAndCondition(t *testing.T) {
	svc, ctx := setupAgent(t)
	graph := agent.Graph{
		Nodes: []agent.Node{
			{ID: "s", Type: "start", Name: "开始"},
			{ID: "t", Type: "template", Name: "组装", Config: map[string]any{
				"template": "你好：{{input}}", "output": "text",
			}},
			{ID: "c", Type: "condition", Name: "判断", Config: map[string]any{
				"left": "{{last}}", "right": "你好", "op": "contains",
			}},
			{ID: "e1", Type: "end", Name: "命中", Config: map[string]any{"template": "命中 {{text}}"}},
			{ID: "e2", Type: "end", Name: "未命中", Config: map[string]any{"template": "未命中"}},
		},
		Edges: []agent.Edge{
			{From: "s", To: "t"},
			{From: "t", To: "c"},
			{From: "c", To: "e1", Condition: "true"},
			{From: "c", To: "e2", Condition: "false"},
		},
	}
	view, err := svc.Save(ctx, "", agent.Input{Name: "问候流程", Kind: agent.KindWorkflow, GraphJSON: graphJSON(t, graph)})
	if err != nil {
		t.Fatalf("save: %v", err)
	}
	if _, err := svc.Publish(ctx, view.ID); err != nil {
		t.Fatalf("publish: %v", err)
	}
	run, err := svc.Run(ctx, view.ID, "世界", "member", "u1")
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	if run.Status != agent.RunSucceeded {
		t.Fatalf("expected succeeded, got %s (%s)", run.Status, run.ErrorMsg)
	}
	if run.Output != "命中 你好：世界" {
		t.Fatalf("unexpected output: %q", run.Output)
	}
	steps := agent.StepsOf(run)
	if len(steps) != 4 {
		t.Fatalf("expected 4 steps, got %d", len(steps))
	}
}

func TestWorkflowExtendedNodesWithApproval(t *testing.T) {
	svc, ctx := setupAgent(t)
	graph := agent.Graph{
		Nodes: []agent.Node{
			{ID: "s", Type: "start", Name: "开始"},
			{ID: "v", Type: "variable", Name: "变量", Config: map[string]any{"name": "who", "value": "{{input}}"}},
			{ID: "lp", Type: "loop", Name: "遍历", Config: map[string]any{
				"items": "a,b,c", "template": "{{index}}:{{item}}", "output": "list", "parallel": true,
			}},
			{ID: "c", Type: "code", Name: "计算", Config: map[string]any{"expr": `len("{{who}}") + 1`, "output": "n"}},
			{ID: "tl", Type: "tool", Name: "工具", Config: map[string]any{
				"tool": "calc", "args": map[string]any{"expr": "{{n}} * 2"}, "output": "twice",
			}},
			{ID: "h", Type: "human", Name: "审批", Config: map[string]any{"message": "请审批 {{who}}"}},
			{ID: "e", Type: "end", Name: "结束", Config: map[string]any{"template": "{{approvalResult}} 结果={{twice}}"}},
		},
		Edges: []agent.Edge{
			{From: "s", To: "v"}, {From: "v", To: "lp"}, {From: "lp", To: "c"},
			{From: "c", To: "tl"}, {From: "tl", To: "h"}, {From: "h", To: "e"},
		},
	}
	view, err := svc.Save(ctx, "", agent.Input{Name: "扩展流程", Kind: agent.KindWorkflow, GraphJSON: graphJSON(t, graph)})
	if err != nil {
		t.Fatalf("save: %v", err)
	}
	if _, err := svc.Publish(ctx, view.ID); err != nil {
		t.Fatalf("publish: %v", err)
	}
	run, err := svc.Run(ctx, view.ID, "世界", "member", "u1")
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	if run.Status != agent.RunWaiting {
		t.Fatalf("expected waiting_approval, got %s (%s)", run.Status, run.ErrorMsg)
	}
	steps := agent.StepsOf(run)
	if len(steps) != 6 || steps[len(steps)-1].Status != "waiting" {
		t.Fatalf("unexpected steps: %+v", steps)
	}
	done, err := svc.Approve(ctx, view.ID, run.ID, true, "同意", "member", "u1")
	if err != nil {
		t.Fatalf("approve: %v", err)
	}
	if done.Status != agent.RunSucceeded {
		t.Fatalf("expected succeeded after approve, got %s (%s)", done.Status, done.ErrorMsg)
	}
	if done.Output != "approved 结果=6" {
		t.Fatalf("unexpected output: %q", done.Output)
	}
	if len(agent.StepsOf(done)) != 7 {
		t.Fatalf("expected 7 steps after resume, got %d", len(agent.StepsOf(done)))
	}
}

func TestWorkflowRejectsUnknownNodeType(t *testing.T) {
	svc, ctx := setupAgent(t)
	_, err := svc.Save(ctx, "", agent.Input{
		Name: "非法节点", Kind: agent.KindWorkflow,
		GraphJSON: graphJSON(t, agent.Graph{Nodes: []agent.Node{{ID: "x", Type: "unknown"}}}),
	})
	if err == nil {
		t.Fatalf("expected error for unknown node type")
	}
}

func TestPublishValidationAndRollback(t *testing.T) {
	svc, ctx := setupAgent(t)
	bad, err := svc.Save(ctx, "", agent.Input{
		Name: "缺少结束", Kind: agent.KindWorkflow,
		GraphJSON: graphJSON(t, agent.Graph{Nodes: []agent.Node{{ID: "s", Type: "start"}}}),
	})
	if err != nil {
		t.Fatalf("save: %v", err)
	}
	if _, err := svc.Publish(ctx, bad.ID); err == nil {
		t.Fatalf("expected publish error without end node")
	}

	view, err := svc.Save(ctx, "", agent.Input{Name: "对话体", Kind: agent.KindChat, SystemPrompt: "旧提示词"})
	if err != nil {
		t.Fatalf("save: %v", err)
	}
	if _, err := svc.Publish(ctx, view.ID); err != nil {
		t.Fatalf("publish v1: %v", err)
	}
	if _, err := svc.Save(ctx, view.ID, agent.Input{Name: "对话体", Kind: agent.KindChat, SystemPrompt: "新提示词"}); err != nil {
		t.Fatalf("update: %v", err)
	}
	if _, err := svc.Publish(ctx, view.ID); err != nil {
		t.Fatalf("publish v2: %v", err)
	}
	versions, err := svc.Versions(ctx, view.ID)
	if err != nil || len(versions) != 2 {
		t.Fatalf("expected 2 versions, got %d (%v)", len(versions), err)
	}
	rolled, err := svc.Rollback(ctx, view.ID, 1)
	if err != nil {
		t.Fatalf("rollback: %v", err)
	}
	if rolled.SystemPrompt != "旧提示词" || rolled.CurrentVersion != 1 {
		t.Fatalf("unexpected rollback result: %+v", rolled.Agent)
	}
}
