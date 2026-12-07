package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/chongsheng-aigc/server/internal/core"
	"github.com/chongsheng-aigc/server/internal/module/ai"
)

// Executor 智能体 / 工作流执行器。
type Executor struct {
	ai        *ai.Service
	retriever ai.Retriever
	client    *http.Client
	tools     *ToolRegistry
	subflow   func(ctx context.Context, agentID string, version int, input, userType, userID string) (string, error)
}

func NewExecutor(aiSvc *ai.Service, retriever ai.Retriever) *Executor {
	return &Executor{
		ai:        aiSvc,
		retriever: retriever,
		client:    &http.Client{Timeout: 12 * time.Second},
		tools:     NewToolRegistry(),
	}
}

// Tools 返回内置工具清单。
func (e *Executor) Tools() []ToolInfo { return e.tools.List() }

// runDef 执行所需的定义快照。
type runDef struct {
	Kind             string
	ProviderKey      string
	Model            string
	Temperature      float64
	MaxTokens        int
	SystemPrompt     string
	KnowledgeBaseIDs []string
	GraphJSON        string
}

// RunOutput 执行结果。
type RunOutput struct {
	Output    string
	Steps     []Step
	TokensIn  int
	TokensOut int
	Resume    *ResumeState
}

// Run 执行智能体：chat 直接对话，workflow 按图执行。
func (e *Executor) Run(ctx context.Context, def runDef, input, userType, userID string) (*RunOutput, error) {
	if def.Kind == KindWorkflow {
		return e.runWorkflow(ctx, def, input, userType, userID)
	}
	return e.runChat(ctx, def, input, userType, userID)
}

func (e *Executor) runChat(ctx context.Context, def runDef, input, userType, userID string) (*RunOutput, error) {
	started := time.Now()
	messages := []ai.ChatMessage{}
	system := strings.TrimSpace(def.SystemPrompt)
	if contextText := e.retrieve(ctx, def.KnowledgeBaseIDs, input, 4); contextText != "" {
		system += "\n\n以下是从知识库检索到的资料片段，回答时优先依据资料并标注【资料N】：\n" + contextText
	}
	if system != "" {
		messages = append(messages, ai.ChatMessage{Role: "system", Content: system})
	}
	messages = append(messages, ai.ChatMessage{Role: "user", Content: input})
	res, err := e.ai.RunOnce(ctx, ai.RunRequest{
		ProviderKey: def.ProviderKey, Model: def.Model, Scene: "agent.chat",
		Messages: messages, Temperature: def.Temperature, MaxTokens: def.MaxTokens,
		UserType: userType, UserID: userID,
	})
	step := Step{
		NodeID: "chat", Name: "对话", Type: "llm", Status: "succeeded",
		Input: input, DurationMs: time.Since(started).Milliseconds(),
	}
	if err != nil {
		step.Status = "failed"
		step.Error = err.Error()
		return &RunOutput{Steps: []Step{step}}, err
	}
	step.Output = res.Content
	return &RunOutput{
		Output: res.Content, Steps: []Step{step},
		TokensIn: res.TokensIn, TokensOut: res.TokensOut,
	}, nil
}

func (e *Executor) runWorkflow(ctx context.Context, def runDef, input, userType, userID string) (*RunOutput, error) {
	return e.runWorkflowFrom(ctx, def, input, nil, userType, userID)
}

// Resume 从人工审批挂起处继续执行工作流。
func (e *Executor) Resume(ctx context.Context, def runDef, input string, state *ResumeState, approved bool, comment, userType, userID string) (*RunOutput, error) {
	if state == nil {
		return e.runWorkflow(ctx, def, input, userType, userID)
	}
	if state.Vars == nil {
		state.Vars = map[string]string{}
	}
	state.Vars["approval"] = strconv.FormatBool(approved)
	if approved {
		state.Vars["approvalResult"] = "approved"
	} else {
		state.Vars["approvalResult"] = "rejected"
	}
	state.Vars["approvalComment"] = comment
	return e.runWorkflowFrom(ctx, def, input, state, userType, userID)
}

func (e *Executor) runWorkflowFrom(ctx context.Context, def runDef, input string, resume *ResumeState, userType, userID string) (*RunOutput, error) {
	var graph Graph
	if err := json.Unmarshal([]byte(def.GraphJSON), &graph); err != nil {
		return nil, core.BadRequest("工作流定义不是合法 JSON：" + err.Error())
	}
	if len(graph.Nodes) == 0 {
		return e.runChat(ctx, def, input, userType, userID)
	}
	nodes := map[string]Node{}
	for _, n := range graph.Nodes {
		nodes[n.ID] = n
	}
	current := ""
	vars := map[string]string{"input": input}
	out := &RunOutput{Steps: []Step{}}
	if resume != nil {
		for k, v := range resume.Vars {
			vars[k] = v
		}
		out.Steps = append(out.Steps, resume.Steps...)
		out.TokensIn = resume.TokensIn
		out.TokensOut = resume.TokensOut
		cond := vars["approval"]
		current = nextNode(graph, resume.NodeID, cond)
		if current == "" {
			current = nextNode(graph, resume.NodeID, "")
		}
		if current == "" {
			out.Output = vars["last"]
			if out.Output == "" {
				out.Output = "审批已处理，流程无后续节点"
			}
			return out, nil
		}
	} else {
		for _, n := range graph.Nodes {
			if n.Type == "start" {
				current = n.ID
				break
			}
		}
		if current == "" {
			current = graph.Nodes[0].ID
		}
	}
	seen := map[string]int{}
	for i := 0; i < 50 && current != ""; i++ {
		node, ok := nodes[current]
		if !ok {
			return out, core.BadRequest("工作流连线指向不存在的节点：" + current)
		}
		seen[current]++
		if seen[current] > 20 {
			return out, core.BadRequest("工作流存在循环，节点 " + current + " 执行次数过多")
		}
		if node.Type == "human" {
			step := Step{
				NodeID: node.ID, Name: node.Name, Type: node.Type, Status: "waiting",
				Input: truncate(render(cfgString(node, "message", ""), vars), 500),
			}
			out.Steps = append(out.Steps, step)
			out.Output = vars["last"]
			out.Resume = &ResumeState{
				NodeID: node.ID, Vars: vars, Steps: out.Steps,
				TokensIn: out.TokensIn, TokensOut: out.TokensOut,
			}
			return out, nil
		}
		started := time.Now()
		step := Step{NodeID: node.ID, Name: node.Name, Type: node.Type, Status: "succeeded"}
		output, err := e.runNode(ctx, node, vars, input, def, userType, userID, out)
		step.DurationMs = time.Since(started).Milliseconds()
		if err != nil {
			step.Status = "failed"
			step.Error = err.Error()
			out.Steps = append(out.Steps, step)
			return out, err
		}
		step.Output = truncate(output, 500)
		if node.Type != "start" {
			step.Input = truncate(render(templateOf(node), vars), 500)
		}
		out.Steps = append(out.Steps, step)
		vars["last"] = output
		if node.Type == "end" {
			out.Output = output
			return out, nil
		}
		if node.Type == "condition" {
			cond := "false"
			if output == "true" {
				cond = "true"
			}
			current = nextNode(graph, node.ID, cond)
			continue
		}
		current = nextNode(graph, node.ID, "")
	}
	if out.Output == "" {
		out.Output = vars["last"]
	}
	return out, nil
}

func (e *Executor) runNode(ctx context.Context, node Node, vars map[string]string, input string, def runDef, userType, userID string, out *RunOutput) (string, error) {
	switch node.Type {
	case "start":
		return input, nil
	case "template":
		text := render(cfgString(node, "template", "{{input}}"), vars)
		key := cfgString(node, "output", "text")
		vars[key] = text
		return text, nil
	case "knowledge":
		ids := cfgStrings(node, "baseIds")
		if len(ids) == 0 {
			ids = def.KnowledgeBaseIDs
		}
		query := render(cfgString(node, "query", "{{input}}"), vars)
		topK := int(cfgFloat(node, "topK", 4))
		contextText := e.retrieve(ctx, ids, query, topK)
		key := cfgString(node, "output", "context")
		vars[key] = contextText
		return contextText, nil
	case "llm":
		prompt := render(cfgString(node, "prompt", "{{input}}"), vars)
		system := cfgString(node, "systemPrompt", def.SystemPrompt)
		messages := []ai.ChatMessage{}
		if strings.TrimSpace(system) != "" {
			messages = append(messages, ai.ChatMessage{Role: "system", Content: system})
		}
		messages = append(messages, ai.ChatMessage{Role: "user", Content: prompt})
		model := cfgString(node, "model", def.Model)
		provider := cfgString(node, "providerKey", def.ProviderKey)
		res, err := e.ai.RunOnce(ctx, ai.RunRequest{
			ProviderKey: provider, Model: model, Scene: "agent.workflow",
			Messages: messages, Temperature: def.Temperature, MaxTokens: def.MaxTokens,
			UserType: userType, UserID: userID,
		})
		if err != nil {
			return "", err
		}
		out.TokensIn += res.TokensIn
		out.TokensOut += res.TokensOut
		key := cfgString(node, "output", "text")
		vars[key] = res.Content
		return res.Content, nil
	case "http":
		rawURL := render(cfgString(node, "url", ""), vars)
		if !safeHTTPURL(rawURL) {
			return "", core.BadRequest("HTTP 节点仅允许访问公网 http/https 地址")
		}
		method := strings.ToUpper(cfgString(node, "method", "GET"))
		body := render(cfgString(node, "body", ""), vars)
		req, err := http.NewRequestWithContext(ctx, method, rawURL, strings.NewReader(body))
		if err != nil {
			return "", core.BadRequest("HTTP 请求地址不合法")
		}
		if body != "" && req.Header.Get("Content-Type") == "" {
			req.Header.Set("Content-Type", "application/json")
		}
		if headers, ok := node.Config["headers"].(map[string]any); ok {
			for k, v := range headers {
				req.Header.Set(k, render(fmt.Sprint(v), vars))
			}
		}
		resp, err := e.client.Do(req)
		if err != nil {
			return "", core.AIUnavailable("HTTP 节点请求失败：" + err.Error())
		}
		defer resp.Body.Close()
		raw, _ := io.ReadAll(io.LimitReader(resp.Body, 64*1024))
		text := string(raw)
		key := cfgString(node, "output", "http")
		vars[key] = text
		if resp.StatusCode >= 400 {
			return text, core.AIUnavailable(fmt.Sprintf("HTTP 节点返回 %d", resp.StatusCode))
		}
		return text, nil
	case "condition":
		left := render(cfgString(node, "left", "{{last}}"), vars)
		right := render(cfgString(node, "right", ""), vars)
		op := cfgString(node, "op", "contains")
		result := evalCondition(left, right, op)
		vars["condition"] = strconv.FormatBool(result)
		return strconv.FormatBool(result), nil
	case "end":
		text := cfgString(node, "template", "")
		if text == "" {
			key := cfgString(node, "outputKey", "last")
			if v, ok := vars[key]; ok {
				return v, nil
			}
			return vars["last"], nil
		}
		return render(text, vars), nil
	case "variable":
		name := cfgString(node, "name", "var")
		value := render(cfgString(node, "value", ""), vars)
		vars[name] = value
		return value, nil
	case "loop":
		raw := render(cfgString(node, "items", ""), vars)
		list := splitItems(raw)
		limit := int(cfgFloat(node, "max", 10))
		if limit <= 0 {
			limit = 10
		}
		if limit > 50 {
			limit = 50
		}
		if len(list) > limit {
			list = list[:limit]
		}
		tpl := cfgString(node, "template", "{{item}}")
		results := make([]string, len(list))
		if cfgBool(node, "parallel") {
			sem := make(chan struct{}, 4)
			var wg sync.WaitGroup
			for i, item := range list {
				wg.Add(1)
				sem <- struct{}{}
				go func(i int, item string) {
					defer wg.Done()
					defer func() { <-sem }()
					results[i] = render(tpl, scopeVars(vars, item, i))
				}(i, item)
			}
			wg.Wait()
		} else {
			for i, item := range list {
				results[i] = render(tpl, scopeVars(vars, item, i))
			}
		}
		text := strings.Join(results, cfgString(node, "separator", "\n"))
		vars[cfgString(node, "output", "loop")] = text
		return text, nil
	case "tool":
		name := cfgString(node, "tool", "")
		if name == "" {
			return "", core.BadRequest("工具节点缺少 tool 配置")
		}
		args := map[string]string{}
		if raw, ok := node.Config["args"].(map[string]any); ok {
			for k, v := range raw {
				args[k] = render(fmt.Sprint(v), vars)
			}
		}
		result, err := e.tools.Invoke(ctx, name, args)
		if err != nil {
			return "", err
		}
		vars[cfgString(node, "output", "tool")] = result
		return result, nil
	case "code":
		expr := cfgString(node, "expr", cfgString(node, "code", ""))
		if expr == "" {
			return "", core.BadRequest("代码节点缺少 expr 配置")
		}
		result, err := evalExpr(render(expr, vars), vars)
		if err != nil {
			return "", core.BadRequest("代码节点表达式错误：" + err.Error())
		}
		vars[cfgString(node, "output", "code")] = result
		return result, nil
	case "subflow":
		if e.subflow == nil {
			return "", core.Internal(errors.New("子流程执行器未初始化"))
		}
		agentID := cfgString(node, "agentId", "")
		if agentID == "" {
			return "", core.BadRequest("子流程节点缺少 agentId 配置")
		}
		text, err := e.subflow(ctx, agentID, int(cfgFloat(node, "version", 0)),
			render(cfgString(node, "input", "{{last}}"), vars), userType, userID)
		if err != nil {
			return "", err
		}
		vars[cfgString(node, "output", "subflow")] = text
		return text, nil
	default:
		return "", core.BadRequest("不支持的节点类型：" + node.Type)
	}
}

func (e *Executor) retrieve(ctx context.Context, ids []string, query string, topK int) string {
	if e.retriever == nil || len(ids) == 0 || strings.TrimSpace(query) == "" {
		return ""
	}
	passages, err := e.retriever.Retrieve(ctx, ids, query, topK)
	if err != nil {
		return ""
	}
	var b strings.Builder
	for i, p := range passages {
		b.WriteString(fmt.Sprintf("【资料%d】%s\n%s\n\n", i+1, p.DocTitle, p.Content))
	}
	return strings.TrimSpace(b.String())
}

func nextNode(graph Graph, from, cond string) string {
	for _, edge := range graph.Edges {
		if edge.From != from {
			continue
		}
		if cond != "" && edge.Condition == cond {
			return edge.To
		}
		if cond == "" && edge.Condition == "" {
			return edge.To
		}
	}
	if cond != "" {
		for _, edge := range graph.Edges {
			if edge.From == from && edge.Condition == "" {
				return edge.To
			}
		}
	}
	return ""
}

func safeHTTPURL(raw string) bool {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" {
		return false
	}
	host := strings.ToLower(u.Hostname())
	if host == "localhost" || strings.HasSuffix(host, ".local") {
		return false
	}
	ips := []net.IP{}
	if ip := net.ParseIP(host); ip != nil {
		ips = append(ips, ip)
	} else {
		resolved, err := net.LookupIP(host)
		if err != nil {
			return false
		}
		ips = resolved
	}
	for _, ip := range ips {
		if ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsUnspecified() {
			return false
		}
	}
	return true
}

func evalCondition(left, right, op string) bool {
	switch op {
	case "eq":
		return left == right
	case "ne":
		return left != right
	case "gt", "lt":
		l, err1 := strconv.ParseFloat(strings.TrimSpace(left), 64)
		r, err2 := strconv.ParseFloat(strings.TrimSpace(right), 64)
		if err1 != nil || err2 != nil {
			return false
		}
		if op == "gt" {
			return l > r
		}
		return l < r
	default:
		return strings.Contains(left, right)
	}
}

func render(tpl string, vars map[string]string) string {
	out := tpl
	for i := 0; i < 3; i++ {
		changed := false
		for k, v := range vars {
			token := "{{" + k + "}}"
			if strings.Contains(out, token) {
				out = strings.ReplaceAll(out, token, v)
				changed = true
			}
		}
		if !changed {
			break
		}
	}
	return out
}

func cfgString(node Node, key, fallback string) string {
	if node.Config == nil {
		return fallback
	}
	value, ok := node.Config[key]
	if !ok || value == nil {
		return fallback
	}
	text := strings.TrimSpace(fmt.Sprint(value))
	if text == "" {
		return fallback
	}
	return text
}

func cfgFloat(node Node, key string, fallback float64) float64 {
	if node.Config == nil {
		return fallback
	}
	value, ok := node.Config[key]
	if !ok {
		return fallback
	}
	switch v := value.(type) {
	case float64:
		return v
	case int:
		return float64(v)
	case string:
		if f, err := strconv.ParseFloat(v, 64); err == nil {
			return f
		}
	}
	return fallback
}

func cfgBool(node Node, key string) bool {
	if node.Config == nil {
		return false
	}
	switch v := node.Config[key].(type) {
	case bool:
		return v
	case string:
		return v == "true" || v == "1"
	case float64:
		return v != 0
	}
	return false
}

func splitItems(raw string) []string {
	text := strings.TrimSpace(raw)
	if text == "" {
		return nil
	}
	if strings.HasPrefix(text, "[") {
		var list []any
		if err := json.Unmarshal([]byte(text), &list); err == nil {
			out := make([]string, 0, len(list))
			for _, item := range list {
				out = append(out, strings.TrimSpace(fmt.Sprint(item)))
			}
			return out
		}
	}
	parts := strings.FieldsFunc(text, func(r rune) bool {
		return r == ',' || r == ';' || r == '\n'
	})
	out := make([]string, 0, len(parts))
	for _, part := range parts {
		if item := strings.TrimSpace(part); item != "" {
			out = append(out, item)
		}
	}
	return out
}

func scopeVars(vars map[string]string, item string, index int) map[string]string {
	local := make(map[string]string, len(vars)+2)
	for k, v := range vars {
		local[k] = v
	}
	local["item"] = item
	local["index"] = strconv.Itoa(index)
	return local
}

func cfgStrings(node Node, key string) []string {
	if node.Config == nil {
		return nil
	}
	raw, ok := node.Config[key]
	if !ok {
		return nil
	}
	switch v := raw.(type) {
	case []any:
		out := make([]string, 0, len(v))
		for _, item := range v {
			if text := strings.TrimSpace(fmt.Sprint(item)); text != "" {
				out = append(out, text)
			}
		}
		return out
	case []string:
		return v
	case string:
		if v == "" {
			return nil
		}
		return strings.Split(v, ",")
	}
	return nil
}

func templateOf(node Node) string {
	if node.Config == nil {
		return ""
	}
	if tpl, ok := node.Config["prompt"]; ok {
		return fmt.Sprint(tpl)
	}
	if tpl, ok := node.Config["template"]; ok {
		return fmt.Sprint(tpl)
	}
	if tpl, ok := node.Config["query"]; ok {
		return fmt.Sprint(tpl)
	}
	return ""
}

func truncate(text string, max int) string {
	runes := []rune(text)
	if len(runes) <= max {
		return text
	}
	return string(runes[:max]) + "…"
}
