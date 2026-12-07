package knowledge

import (
	"time"

	"github.com/chongsheng-aigc/server/internal/infra/database"
	"gorm.io/gorm"
)

// 知识库状态。
const (
	StatusActive = "active"
)

// 文档状态。
const (
	DocReady      = "ready"
	DocProcessing = "processing"
	DocFailed     = "failed"
)

// Base 知识库。
type Base struct {
	database.TenantBase
	ID          string `gorm:"column:id;size:26;primaryKey" json:"id"`
	Name        string `gorm:"column:name;size:64;not null" json:"name"`
	Description string `gorm:"column:description;size:255" json:"description"`
	Status      string `gorm:"column:status;size:16;not null;default:active" json:"status"`
	// IsDefault 租户默认知识库；C 端 AI 对话未显式指定知识库时自动使用。
	IsDefault  bool           `gorm:"column:is_default;not null;default:false" json:"isDefault"`
	DocCount   int            `gorm:"column:doc_count;not null;default:0" json:"docCount"`
	ChunkCount int            `gorm:"column:chunk_count;not null;default:0" json:"chunkCount"`
	CreatedAt  time.Time      `gorm:"column:created_at;not null" json:"createdAt"`
	UpdatedAt  time.Time      `gorm:"column:updated_at;not null" json:"updatedAt"`
	DeletedAt  gorm.DeletedAt `gorm:"column:deleted_at;index" json:"-"`
}

func (Base) TableName() string { return "kb_base" }

// Document 知识库文档。文本内容在分块后保留原文，便于重建索引。
type Document struct {
	database.TenantBase
	ID         string         `gorm:"column:id;size:26;primaryKey" json:"id"`
	BaseID     string         `gorm:"column:base_id;size:26;not null;index" json:"baseId"`
	Title      string         `gorm:"column:title;size:180;not null" json:"title"`
	SourceType string         `gorm:"column:source_type;size:16;not null;default:text" json:"sourceType"`
	Content    string         `gorm:"column:content;type:text" json:"-"`
	CharCount  int            `gorm:"column:char_count;not null;default:0" json:"charCount"`
	ChunkCount int            `gorm:"column:chunk_count;not null;default:0" json:"chunkCount"`
	Status     string         `gorm:"column:status;size:16;not null;default:processing" json:"status"`
	ErrorMsg   string         `gorm:"column:error_msg;size:255" json:"errorMsg"`
	CreatedAt  time.Time      `gorm:"column:created_at;not null" json:"createdAt"`
	UpdatedAt  time.Time      `gorm:"column:updated_at;not null" json:"updatedAt"`
	DeletedAt  gorm.DeletedAt `gorm:"column:deleted_at;index" json:"-"`
}

func (Document) TableName() string { return "kb_document" }

// Chunk 文档分块，检索的最小单位。
type Chunk struct {
	database.TenantBase
	ID            string     `gorm:"column:id;size:26;primaryKey" json:"id"`
	BaseID        string     `gorm:"column:base_id;size:26;not null;index" json:"baseId"`
	DocID         string     `gorm:"column:doc_id;size:26;not null;index" json:"docId"`
	Seq           int        `gorm:"column:seq;not null;default:0" json:"seq"`
	Content       string     `gorm:"column:content;type:text;not null" json:"content"`
	EmbeddingJSON string     `gorm:"column:embedding_json;type:text" json:"-"`
	EmbeddedAt    *time.Time `gorm:"column:embedded_at" json:"embeddedAt"`
	CharCount     int        `gorm:"column:char_count;not null;default:0" json:"charCount"`
	CreatedAt     time.Time  `gorm:"column:created_at;not null" json:"createdAt"`
}

func (Chunk) TableName() string { return "kb_chunk" }
