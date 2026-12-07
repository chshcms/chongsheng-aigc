package agent

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/chongsheng-aigc/server/internal/core"
	"github.com/chongsheng-aigc/server/internal/infra/database"
	"gorm.io/gorm"
)

// Service 智能体领域服务：定义管理、发布回滚与运行。
type Service struct {
	db   *gorm.DB
	exec *Executor
}

func NewService(db *gorm.DB) *Service { return &Service{db: db} }

func (s *Service) SetExecutor(e *Executor) {
	s.exec = e
	if e != nil {
		e.subflow = s.runSubflow
	}
}

func (s *Service) conn(ctx context.Context) *gorm.DB { return database.Scoped(ctx, s.db) }

func nowUTC() time.Time { return time.Now().UTC() }

// Input 保存智能体入参。
type Input struct {
	Name             string
	Description      string
	Kind             string
	ProviderKey      string
	Model            string
	Temperature      float64
	MaxTokens        int
	SystemPrompt     string
	KnowledgeBaseIDs []string
	GraphJSON        string
}

// View 智能体视图，附带解析后的知识库与图定义。
type View struct {
	Agent
	KnowledgeBaseIDs []string `json:"knowledgeBaseIds"`
	Graph            Graph    `json:"graph"`
}

func toView(row Agent) View {
	ids := []string{}
	_ = json.Unmarshal([]byte(row.KnowledgeBaseIDsJSON), &ids)
	if ids == nil {
		ids = []string{}
	}
	var graph Graph
	if strings.TrimSpace(row.GraphJSON) != "" {
		_ = json.Unmarshal([]byte(row.GraphJSON), &graph)
	}
	if graph.Nodes == nil {
		graph.Nodes = []Node{}
	}
	if graph.Edges == nil {
		graph.Edges = []Edge{}
	}
	return View{Agent: row, KnowledgeBaseIDs: ids, Graph: graph}
}

// List 智能体列表。
func (s *Service) List(ctx context.Context) ([]View, error) {
	var rows []Agent
	if err := s.conn(ctx).Order("updated_at desc").Find(&rows).Error; err != nil {
		return nil, core.Internal(err)
	}
	out := make([]View, 0, len(rows))
	for _, row := range rows {
		out = append(out, toView(row))
	}
	return out, nil
}

// Get 智能体详情。
func (s *Service) Get(ctx context.Context, id string) (*View, error) {
	var row Agent
	if err := s.conn(ctx).Where("id = ?", id).First(&row).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, core.NotFound("智能体不存在")
		}
		return nil, core.Internal(err)
	}
	view := toView(row)
	return &view, nil
}

func (s *Service) save(ctx context.Context, id string, in Input) (*View, error) {
	in.Name = strings.TrimSpace(in.Name)
	if in.Name == "" {
		return nil, core.BadRequest("智能体名称不能为空")
	}
	if in.Kind != KindWorkflow {
		in.Kind = KindChat
	}
	if in.GraphJSON != "" && strings.TrimSpace(in.GraphJSON) != "{}" {
		var graph Graph
		if err := json.Unmarshal([]byte(in.GraphJSON), &graph); err != nil {
			return nil, core.BadRequest("工作流定义不是合法 JSON：" + err.Error())
		}
		for _, node := range graph.Nodes {
			if node.ID == "" {
				return nil, core.BadRequest("工作流节点缺少 id")
			}
			if !NodeTypes[node.Type] {
				return nil, core.BadRequest("不支持的工作流节点类型：" + node.Type)
			}
		}
		if graphJSON, err := json.Marshal(graph); err == nil {
			in.GraphJSON = string(graphJSON)
		}
	}
	idsJSON, _ := json.Marshal(in.KnowledgeBaseIDs)
	if in.KnowledgeBaseIDs == nil {
		idsJSON = []byte("[]")
	}
	now := nowUTC()
	var row Agent
	if id != "" {
		if err := s.conn(ctx).Where("id = ?", id).First(&row).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return nil, core.NotFound("智能体不存在")
			}
			return nil, core.Internal(err)
		}
	}
	if row.ID == "" {
		row = Agent{ID: core.NewID(), Status: StatusDraft, CreatedAt: now}
	}
	row.Name = in.Name
	row.Description = in.Description
	row.Kind = in.Kind
	row.ProviderKey = in.ProviderKey
	row.Model = in.Model
	row.Temperature = in.Temperature
	row.MaxTokens = in.MaxTokens
	row.SystemPrompt = in.SystemPrompt
	row.KnowledgeBaseIDsJSON = string(idsJSON)
	row.GraphJSON = in.GraphJSON
	if row.GraphJSON == "" {
		row.GraphJSON = "{}"
	}
	row.UpdatedAt = now
	if err := s.conn(ctx).Save(&row).Error; err != nil {
		return nil, core.Internal(err)
	}
	view := toView(row)
	return &view, nil
}

// Save 创建或更新智能体。
func (s *Service) Save(ctx context.Context, id string, in Input) (*View, error) {
	return s.save(ctx, id, in)
}

// Delete 删除智能体。
func (s *Service) Delete(ctx context.Context, id string) error {
	if err := s.conn(ctx).Delete(&Agent{}, "id = ?", id).Error; err != nil {
		return core.Internal(err)
	}
	return nil
}

// Publish 发布当前定义为新版本。
func (s *Service) Publish(ctx context.Context, id string) (*View, error) {
	view, err := s.Get(ctx, id)
	if err != nil {
		return nil, err
	}
	if view.Kind == KindWorkflow {
		if len(view.Graph.Nodes) == 0 {
			return nil, core.BadRequest("工作流至少需要一个节点后再发布")
		}
		hasEnd := false
		for _, n := range view.Graph.Nodes {
			if n.Type == "end" {
				hasEnd = true
			}
		}
		if !hasEnd {
			return nil, core.BadRequest("工作流需要 end 节点")
		}
	}
	now := nowUTC()
	next := view.CurrentVersion + 1
	row := view.Agent
	row.CurrentVersion = next
	row.Status = StatusPublished
	row.UpdatedAt = now
	if err := s.conn(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Save(&row).Error; err != nil {
			return err
		}
		return tx.Create(&Version{
			ID: core.NewID(), AgentID: row.ID, Version: next, Kind: row.Kind,
			ProviderKey: row.ProviderKey, Model: row.Model, Temperature: row.Temperature,
			MaxTokens: row.MaxTokens, SystemPrompt: row.SystemPrompt,
			KnowledgeBaseIDsJSON: row.KnowledgeBaseIDsJSON, GraphJSON: row.GraphJSON,
			CreatedAt: now,
		}).Error
	}); err != nil {
		return nil, core.Internal(err)
	}
	return s.Get(ctx, id)
}

// Versions 版本列表。
func (s *Service) Versions(ctx context.Context, id string) ([]Version, error) {
	var rows []Version
	if err := s.conn(ctx).Where("agent_id = ?", id).Order("version desc").Find(&rows).Error; err != nil {
		return nil, core.Internal(err)
	}
	if rows == nil {
		rows = []Version{}
	}
	return rows, nil
}

// Rollback 回滚到指定版本。
func (s *Service) Rollback(ctx context.Context, id string, version int) (*View, error) {
	var snap Version
	if err := s.conn(ctx).Where("agent_id = ? AND version = ?", id, version).First(&snap).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, core.NotFound("版本不存在")
		}
		return nil, core.Internal(err)
	}
	var row Agent
	if err := s.conn(ctx).Where("id = ?", id).First(&row).Error; err != nil {
		return nil, core.NotFound("智能体不存在")
	}
	row.Kind = snap.Kind
	row.ProviderKey = snap.ProviderKey
	row.Model = snap.Model
	row.Temperature = snap.Temperature
	row.MaxTokens = snap.MaxTokens
	row.SystemPrompt = snap.SystemPrompt
	row.KnowledgeBaseIDsJSON = snap.KnowledgeBaseIDsJSON
	row.GraphJSON = snap.GraphJSON
	row.CurrentVersion = snap.Version
	row.Status = StatusPublished
	row.UpdatedAt = nowUTC()
	if err := s.conn(ctx).Save(&row).Error; err != nil {
		return nil, core.Internal(err)
	}
	return s.Get(ctx, id)
}

// PublicView C 端可见的智能体信息，隐藏模型、提示词与工作流配置。
type PublicView struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description"`
	Kind        string `json:"kind"`
}

func toPublicView(row Agent) PublicView {
	return PublicView{ID: row.ID, Name: row.Name, Description: row.Description, Kind: row.Kind}
}

// ListPublished C 端可用的已发布智能体。
func (s *Service) ListPublished(ctx context.Context) ([]PublicView, error) {
	var rows []Agent
	if err := s.conn(ctx).Where("status = ?", StatusPublished).Order("updated_at desc").Find(&rows).Error; err != nil {
		return nil, core.Internal(err)
	}
	out := make([]PublicView, 0, len(rows))
	for _, row := range rows {
		out = append(out, toPublicView(row))
	}
	return out, nil
}

// GetPublished 已发布智能体详情。
func (s *Service) GetPublished(ctx context.Context, id string) (*PublicView, error) {
	var row Agent
	if err := s.conn(ctx).Where("id = ? AND status = ?", id, StatusPublished).First(&row).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, core.NotFound("智能体不存在或未发布")
		}
		return nil, core.Internal(err)
	}
	view := toPublicView(row)
	return &view, nil
}

// RunPublished C 端运行已发布智能体。
func (s *Service) RunPublished(ctx context.Context, id, input, userType, userID string) (*Run, error) {
	if _, err := s.GetPublished(ctx, id); err != nil {
		return nil, err
	}
	return s.Run(ctx, id, input, userType, userID)
}

func defOf(view *View) runDef {
	return runDef{
		Kind: view.Kind, ProviderKey: view.ProviderKey, Model: view.Model,
		Temperature: view.Temperature, MaxTokens: view.MaxTokens,
		SystemPrompt: view.SystemPrompt, KnowledgeBaseIDs: view.KnowledgeBaseIDs,
		GraphJSON: view.GraphJSON,
	}
}

// Run 运行智能体并记录轨迹。
func (s *Service) Run(ctx context.Context, id, input, userType, userID string) (*Run, error) {
	if s.exec == nil {
		return nil, core.Internal(errors.New("执行器未初始化"))
	}
	view, err := s.Get(ctx, id)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(input) == "" {
		return nil, core.BadRequest("请输入运行内容")
	}
	if userType == "" {
		userType = "member"
	}
	runCtx, cancel := context.WithTimeout(ctx, 5*time.Minute)
	defer cancel()
	started := time.Now()
	out, runErr := s.exec.Run(runCtx, defOf(view), input, userType, userID)
	row := Run{
		ID: core.NewID(), AgentID: view.ID, AgentName: view.Name,
		AgentVersion: view.CurrentVersion, Input: input,
		Status: RunSucceeded, CreatedAt: nowUTC(),
	}
	s.applyOutput(&row, out, runErr, started)
	if err := s.conn(ctx).Create(&row).Error; err != nil {
		return nil, core.Internal(err)
	}
	_ = s.conn(ctx).Model(&Agent{}).Where("id = ?", id).Update("updated_at", nowUTC()).Error
	return &row, nil
}

// applyOutput 把执行结果写入运行记录，挂起时保存续跑现场。
func (s *Service) applyOutput(row *Run, out *RunOutput, runErr error, started time.Time) {
	row.DurationMs = time.Since(started).Milliseconds()
	if out != nil {
		row.Output = out.Output
		row.TokensIn = out.TokensIn
		row.TokensOut = out.TokensOut
		if steps, err := json.Marshal(out.Steps); err == nil {
			row.StepsJSON = string(steps)
		}
		if out.Resume != nil {
			row.Status = RunWaiting
			if raw, err := json.Marshal(out.Resume); err == nil {
				row.ResumeJSON = string(raw)
			}
			if row.Output == "" {
				row.Output = "流程已挂起，等待人工审批"
			}
		}
	} else {
		row.StepsJSON = "[]"
	}
	if runErr != nil {
		row.Status = RunFailed
		row.ErrorMsg = runErr.Error()
	}
}

// Approve 处理人工审批并继续执行被挂起的运行。
func (s *Service) Approve(ctx context.Context, agentID, runID string, approved bool, comment, userType, userID string) (*Run, error) {
	if s.exec == nil {
		return nil, core.Internal(errors.New("执行器未初始化"))
	}
	var row Run
	if err := s.conn(ctx).Where("id = ? AND agent_id = ?", runID, agentID).First(&row).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, core.NotFound("运行记录不存在")
		}
		return nil, core.Internal(err)
	}
	if row.Status != RunWaiting {
		return nil, core.BadRequest("该运行不在等待审批状态")
	}
	var state ResumeState
	if err := json.Unmarshal([]byte(row.ResumeJSON), &state); err != nil {
		return nil, core.BadRequest("运行现场已损坏，请重新运行")
	}
	view, err := s.Get(ctx, agentID)
	if err != nil {
		return nil, err
	}
	if userType == "" {
		userType = "member"
	}
	started := time.Now()
	out, runErr := s.exec.Resume(ctx, defOf(view), row.Input, &state, approved, comment, userType, userID)
	prevDuration := row.DurationMs
	row.ResumeJSON = ""
	row.Status = RunSucceeded
	row.ErrorMsg = ""
	if comment != "" {
		row.ApprovalNote = truncate(comment, 200)
	}
	s.applyOutput(&row, out, runErr, started)
	row.DurationMs += prevDuration
	if err := s.conn(ctx).Save(&row).Error; err != nil {
		return nil, core.Internal(err)
	}
	return &row, nil
}

type subflowDepthKey struct{}

// runSubflow 执行子流程节点引用的智能体（可指定版本）。
func (s *Service) runSubflow(ctx context.Context, agentID string, version int, input, userType, userID string) (string, error) {
	if s.exec == nil {
		return "", core.Internal(errors.New("执行器未初始化"))
	}
	depth, _ := ctx.Value(subflowDepthKey{}).(int)
	if depth >= 3 {
		return "", core.BadRequest("子流程嵌套层级超过 3 层")
	}
	def, err := s.subflowDef(ctx, agentID, version)
	if err != nil {
		return "", err
	}
	child := context.WithValue(ctx, subflowDepthKey{}, depth+1)
	out, err := s.exec.Run(child, def, input, userType, userID)
	if err != nil {
		return "", err
	}
	if out == nil {
		return "", nil
	}
	if out.Resume != nil {
		return "", core.BadRequest("子流程包含人工审批节点，暂不支持嵌套挂起")
	}
	return out.Output, nil
}

func (s *Service) subflowDef(ctx context.Context, agentID string, version int) (runDef, error) {
	if version > 0 {
		var snap Version
		if err := s.conn(ctx).Where("agent_id = ? AND version = ?", agentID, version).First(&snap).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return runDef{}, core.NotFound("子流程版本不存在")
			}
			return runDef{}, core.Internal(err)
		}
		ids := []string{}
		_ = json.Unmarshal([]byte(snap.KnowledgeBaseIDsJSON), &ids)
		return runDef{
			Kind: snap.Kind, ProviderKey: snap.ProviderKey, Model: snap.Model,
			Temperature: snap.Temperature, MaxTokens: snap.MaxTokens,
			SystemPrompt: snap.SystemPrompt, KnowledgeBaseIDs: ids, GraphJSON: snap.GraphJSON,
		}, nil
	}
	view, err := s.Get(ctx, agentID)
	if err != nil {
		return runDef{}, err
	}
	return defOf(view), nil
}

// Tools 内置工具清单。
func (s *Service) Tools() []ToolInfo {
	if s.exec == nil {
		return []ToolInfo{}
	}
	return s.exec.Tools()
}

// Runs 智能体运行记录。
func (s *Service) Runs(ctx context.Context, id string, limit int) ([]Run, error) {
	if limit <= 0 || limit > 50 {
		limit = 20
	}
	var rows []Run
	tx := s.conn(ctx).Order("created_at desc").Limit(limit)
	if id != "" {
		tx = tx.Where("agent_id = ?", id)
	}
	if err := tx.Find(&rows).Error; err != nil {
		return nil, core.Internal(err)
	}
	if rows == nil {
		rows = []Run{}
	}
	return rows, nil
}

// GetRun 运行详情。
func (s *Service) GetRun(ctx context.Context, id string) (*Run, error) {
	var row Run
	if err := s.conn(ctx).Where("id = ?", id).First(&row).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, core.NotFound("运行记录不存在")
		}
		return nil, core.Internal(err)
	}
	return &row, nil
}

// Steps 解析运行轨迹。
func StepsOf(row *Run) []Step {
	steps := []Step{}
	if row == nil || row.StepsJSON == "" {
		return steps
	}
	_ = json.Unmarshal([]byte(row.StepsJSON), &steps)
	if steps == nil {
		steps = []Step{}
	}
	return steps
}
