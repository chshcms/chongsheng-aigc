package ai

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/chongsheng-aigc/server/internal/core"
	"gorm.io/gorm"
)

// ---------- 提示词模板 ----------

// SavePromptInput 提示词模板入参。
type SavePromptInput struct {
	ID        string   `json:"id"`
	Key       string   `json:"key"`
	Name      string   `json:"name"`
	Content   string   `json:"content"`
	Variables []string `json:"variables"`
	Enabled   *bool    `json:"enabled"`
}

// PromptView 提示词模板视图。
type PromptView struct {
	PromptTemplate
	Variables []string `json:"variables"`
	Inherited bool     `json:"inherited"`
}

// ListPrompts 当前租户的提示词模板，并补充平台默认模板（租户未覆盖时展示）。
func (s *Service) ListPrompts(ctx context.Context) ([]PromptView, error) {
	var tenantRows []PromptTemplate
	if err := s.conn(ctx).Order("updated_at desc").Find(&tenantRows).Error; err != nil {
		return nil, core.Internal(err)
	}
	seen := make(map[string]bool, len(tenantRows))
	out := make([]PromptView, 0, len(tenantRows))
	for _, row := range tenantRows {
		seen[row.Key] = true
		out = append(out, toPromptView(row, false))
	}
	var platformRows []PromptTemplate
	if err := s.db.WithContext(core.WithPlatform(ctx)).Where("tenant_id = ?", PlatformTenantID).
		Order("updated_at desc").Find(&platformRows).Error; err == nil {
		for _, row := range platformRows {
			if seen[row.Key] {
				continue
			}
			out = append(out, toPromptView(row, true))
		}
	}
	return out, nil
}

func toPromptView(row PromptTemplate, inherited bool) PromptView {
	view := PromptView{PromptTemplate: row, Variables: []string{}, Inherited: inherited}
	if row.VariablesJSON != "" {
		_ = json.Unmarshal([]byte(row.VariablesJSON), &view.Variables)
	}
	return view
}

// SavePrompt 创建或更新租户级提示词模板。
func (s *Service) SavePrompt(ctx context.Context, in SavePromptInput) (*PromptView, error) {
	key := strings.TrimSpace(in.Key)
	name := strings.TrimSpace(in.Name)
	content := strings.TrimSpace(in.Content)
	if key == "" || name == "" || content == "" {
		return nil, core.BadRequest("模板标识、名称与内容均不能为空")
	}
	now := nowUTC()
	var row PromptTemplate
	if in.ID != "" {
		if err := s.conn(ctx).Where("id = ?", in.ID).First(&row).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return nil, core.NotFound("模板不存在")
			}
			return nil, core.Internal(err)
		}
	} else {
		var existing PromptTemplate
		if err := s.conn(ctx).Where("prompt_key = ?", key).First(&existing).Error; err == nil {
			row = existing
		} else {
			row = PromptTemplate{ID: core.NewID(), CreatedAt: now}
		}
	}
	row.Key = key
	row.Name = name
	row.Content = content
	row.UpdatedAt = now
	if in.Enabled != nil {
		row.Enabled = *in.Enabled
	} else if row.ID == "" || row.CreatedAt.Equal(row.UpdatedAt) {
		row.Enabled = true
	}
	if raw, err := json.Marshal(in.Variables); err == nil && in.Variables != nil {
		row.VariablesJSON = string(raw)
	}
	if err := s.conn(ctx).Save(&row).Error; err != nil {
		return nil, core.Internal(err)
	}
	view := toPromptView(row, false)
	return &view, nil
}

// DeletePrompt 删除租户级模板（平台默认模板不可删）。
func (s *Service) DeletePrompt(ctx context.Context, id string) error {
	res := s.conn(ctx).Delete(&PromptTemplate{}, "id = ?", id)
	if res.Error != nil {
		return core.Internal(res.Error)
	}
	if res.RowsAffected == 0 {
		return core.NotFound("模板不存在")
	}
	return nil
}

// ResolvePrompt 解析模板内容：租户覆盖优先，其次平台默认。
func (s *Service) ResolvePrompt(ctx context.Context, key string) (string, bool) {
	key = strings.TrimSpace(key)
	if key == "" {
		return "", false
	}
	var row PromptTemplate
	if err := s.conn(ctx).Where("prompt_key = ? AND enabled = ?", key, true).First(&row).Error; err == nil {
		return row.Content, true
	}
	if err := s.db.WithContext(core.WithPlatform(ctx)).
		Where("tenant_id = ? AND prompt_key = ? AND enabled = ?", PlatformTenantID, key, true).
		First(&row).Error; err == nil {
		return row.Content, true
	}
	return "", false
}

// ---------- 内容审核 ----------

// SaveModerationInput 审核规则入参。
type SaveModerationInput struct {
	ID      string `json:"id"`
	Keyword string `json:"keyword"`
	Scene   string `json:"scene"`
	Enabled *bool  `json:"enabled"`
}

// ListModerationRules 审核规则列表。
func (s *Service) ListModerationRules(ctx context.Context) ([]ModerationRule, error) {
	var rows []ModerationRule
	if err := s.conn(ctx).Order("created_at desc").Find(&rows).Error; err != nil {
		return nil, core.Internal(err)
	}
	if rows == nil {
		rows = []ModerationRule{}
	}
	return rows, nil
}

// SaveModerationRule 新增或更新关键词规则。
func (s *Service) SaveModerationRule(ctx context.Context, in SaveModerationInput) (*ModerationRule, error) {
	keyword := strings.TrimSpace(in.Keyword)
	if keyword == "" {
		return nil, core.BadRequest("关键词不能为空")
	}
	var row ModerationRule
	if in.ID != "" {
		if err := s.conn(ctx).Where("id = ?", in.ID).First(&row).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return nil, core.NotFound("规则不存在")
			}
			return nil, core.Internal(err)
		}
	} else {
		row = ModerationRule{ID: core.NewID(), Level: "block", Enabled: true, CreatedAt: nowUTC()}
	}
	row.Keyword = keyword
	row.Scene = strings.TrimSpace(in.Scene)
	if in.Enabled != nil {
		row.Enabled = *in.Enabled
	}
	if err := s.conn(ctx).Save(&row).Error; err != nil {
		return nil, core.Internal(err)
	}
	return &row, nil
}

// DeleteModerationRule 删除关键词规则。
func (s *Service) DeleteModerationRule(ctx context.Context, id string) error {
	res := s.conn(ctx).Delete(&ModerationRule{}, "id = ?", id)
	if res.Error != nil {
		return core.Internal(res.Error)
	}
	if res.RowsAffected == 0 {
		return core.NotFound("规则不存在")
	}
	return nil
}

// moderate 关键词审核：命中启用规则时拒绝请求。
func (s *Service) moderate(ctx context.Context, scene, text string) error {
	if strings.TrimSpace(text) == "" {
		return nil
	}
	var rules []ModerationRule
	if err := s.conn(ctx).Where("enabled = ?", true).Find(&rules).Error; err != nil {
		return nil // 审核不可用不影响主链路
	}
	lower := strings.ToLower(text)
	for _, rule := range rules {
		if rule.Scene != "" && rule.Scene != scene {
			continue
		}
		if strings.Contains(lower, strings.ToLower(rule.Keyword)) {
			return core.BadRequest("内容包含敏感词「" + rule.Keyword + "」，请修改后重试")
		}
	}
	return nil
}

// ---------- 任务 Webhook ----------

type webhookPayload struct {
	TaskID  string `json:"taskId"`
	Status  string `json:"status"`
	Scene   string `json:"scene"`
	Error   string `json:"error,omitempty"`
	Assets  any    `json:"assets,omitempty"`
	Attempt int    `json:"attempt"`
	SentAt  string `json:"sentAt"`
}

var webhookClient = httpClient

// sendWebhook 异步回调任务结果；失败仅记录日志，不影响主流程。
func (s *Service) sendWebhook(ctx context.Context, task *GenerationTask, status, errMsg string) {
	if task == nil || strings.TrimSpace(task.WebhookURL) == "" {
		return
	}
	payload := webhookPayload{
		TaskID: task.ID, Status: status, Scene: task.Scene,
		Error: errMsg, Attempt: task.Attempts, SentAt: time.Now().UTC().Format(time.RFC3339),
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		return
	}
	url := task.WebhookURL
	go func() {
		req, err := http.NewRequest(http.MethodPost, url, bytes.NewReader(raw))
		if err != nil {
			return
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-CS-Task", task.ID)
		resp, err := webhookClient.Do(req)
		if err != nil {
			slog.Warn("task webhook failed", "task", task.ID, "err", err)
			return
		}
		_ = resp.Body.Close()
	}()
}
