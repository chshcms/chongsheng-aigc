package agent

import (
	"time"

	"github.com/chongsheng-aigc/server/internal/infra/database"
	"gorm.io/gorm"
)

// 智能体类型。
const (
	KindChat     = "chat"
	KindWorkflow = "workflow"
)

// 状态与运行结果。
const (
	StatusDraft     = "draft"
	StatusPublished = "published"

	RunSucceeded = "succeeded"
	RunFailed    = "failed"
	RunWaiting   = "waiting_approval"
)

// NodeTypes 支持的节点类型，用于保存时校验。
var NodeTypes = map[string]bool{
	"start": true, "end": true, "template": true, "variable": true,
	"knowledge": true, "llm": true, "tool": true, "http": true,
	"condition": true, "loop": true, "code": true, "human": true, "subflow": true,
}

// Agent 智能体：对话型或工作流型，可发布多版本并回滚。
type Agent struct {
	database.TenantBase
	ID                   string         `gorm:"column:id;size:26;primaryKey" json:"id"`
	Name                 string         `gorm:"column:name;size:64;not null" json:"name"`
	Description          string         `gorm:"column:description;size:255" json:"description"`
	Kind                 string         `gorm:"column:kind;size:16;not null;default:chat" json:"kind"`
	Status               string         `gorm:"column:status;size:16;not null;default:draft" json:"status"`
	CurrentVersion       int            `gorm:"column:current_version;not null;default:0" json:"currentVersion"`
	ProviderKey          string         `gorm:"column:provider_key;size:32" json:"providerKey"`
	Model                string         `gorm:"column:model;size:64" json:"model"`
	Temperature          float64        `gorm:"column:temperature;not null;default:0.7" json:"temperature"`
	MaxTokens            int            `gorm:"column:max_tokens;not null;default:0" json:"maxTokens"`
	SystemPrompt         string         `gorm:"column:system_prompt;type:text" json:"systemPrompt"`
	KnowledgeBaseIDsJSON string         `gorm:"column:knowledge_base_ids;type:text;not null;default:'[]'" json:"-"`
	GraphJSON            string         `gorm:"column:graph_json;type:text;not null;default:'{}'" json:"-"`
	CreatedAt            time.Time      `gorm:"column:created_at;not null" json:"createdAt"`
	UpdatedAt            time.Time      `gorm:"column:updated_at;not null" json:"updatedAt"`
	DeletedAt            gorm.DeletedAt `gorm:"column:deleted_at;index" json:"-"`
}

func (Agent) TableName() string { return "agent" }

// Version 已发布版本快照。
type Version struct {
	database.TenantBase
	ID                   string    `gorm:"column:id;size:26;primaryKey" json:"id"`
	AgentID              string    `gorm:"column:agent_id;size:26;not null;index" json:"agentId"`
	Version              int       `gorm:"column:version;not null" json:"version"`
	Kind                 string    `gorm:"column:kind;size:16;not null;default:chat" json:"kind"`
	ProviderKey          string    `gorm:"column:provider_key;size:32" json:"providerKey"`
	Model                string    `gorm:"column:model;size:64" json:"model"`
	Temperature          float64   `gorm:"column:temperature;not null;default:0.7" json:"temperature"`
	MaxTokens            int       `gorm:"column:max_tokens;not null;default:0" json:"maxTokens"`
	SystemPrompt         string    `gorm:"column:system_prompt;type:text" json:"systemPrompt"`
	KnowledgeBaseIDsJSON string    `gorm:"column:knowledge_base_ids;type:text;not null;default:'[]'" json:"-"`
	GraphJSON            string    `gorm:"column:graph_json;type:text;not null;default:'{}'" json:"-"`
	CreatedAt            time.Time `gorm:"column:created_at;not null" json:"createdAt"`
}

func (Version) TableName() string { return "agent_version" }

// Run 运行记录：保存输入输出与节点轨迹。
type Run struct {
	database.TenantBase
	ID           string    `gorm:"column:id;size:26;primaryKey" json:"id"`
	AgentID      string    `gorm:"column:agent_id;size:26;not null;index" json:"agentId"`
	AgentName    string    `gorm:"column:agent_name;size:64" json:"agentName"`
	AgentVersion int       `gorm:"column:agent_version;not null;default:0" json:"agentVersion"`
	Input        string    `gorm:"column:input;type:text" json:"input"`
	Output       string    `gorm:"column:output;type:text" json:"output"`
	Status       string    `gorm:"column:status;size:16;not null;default:succeeded" json:"status"`
	ErrorMsg     string    `gorm:"column:error_msg;size:255" json:"errorMsg"`
	StepsJSON    string    `gorm:"column:steps_json;type:text;not null;default:'[]'" json:"-"`
	ResumeJSON   string    `gorm:"column:resume_json;type:text" json:"-"`
	ApprovalNote string    `gorm:"column:approval_note;size:255" json:"approvalNote"`
	TokensIn     int       `gorm:"column:tokens_in;not null;default:0" json:"tokensIn"`
	TokensOut    int       `gorm:"column:tokens_out;not null;default:0" json:"tokensOut"`
	DurationMs   int64     `gorm:"column:duration_ms;not null;default:0" json:"durationMs"`
	CreatedAt    time.Time `gorm:"column:created_at;not null" json:"createdAt"`
}

func (Run) TableName() string { return "agent_run" }

// ---------- 工作流图 ----------

// Graph 工作流定义：节点 + 连线。
type Graph struct {
	Nodes []Node `json:"nodes"`
	Edges []Edge `json:"edges"`
}

// Node 工作流节点。
type Node struct {
	ID       string         `json:"id"`
	Type     string         `json:"type"`
	Name     string         `json:"name"`
	Config   map[string]any `json:"config"`
	Position *Position      `json:"position,omitempty"`
}

// Position 画布坐标，仅用于后台可视化编排展示，不参与流程执行。
type Position struct {
	X float64 `json:"x"`
	Y float64 `json:"y"`
}

// Edge 节点连线，Condition 用于条件节点分支（true/false）。
type Edge struct {
	From      string `json:"from"`
	To        string `json:"to"`
	Condition string `json:"condition"`
}

// ResumeState 人工审批挂起时的执行现场，用于审批后继续运行。
type ResumeState struct {
	NodeID    string            `json:"nodeId"`
	Vars      map[string]string `json:"vars"`
	Steps     []Step            `json:"steps"`
	TokensIn  int               `json:"tokensIn"`
	TokensOut int               `json:"tokensOut"`
}

// Step 节点执行轨迹。
type Step struct {
	NodeID     string `json:"nodeId"`
	Name       string `json:"name"`
	Type       string `json:"type"`
	Status     string `json:"status"`
	Input      string `json:"input"`
	Output     string `json:"output"`
	DurationMs int64  `json:"durationMs"`
	Error      string `json:"error,omitempty"`
}
