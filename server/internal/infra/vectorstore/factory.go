package vectorstore

import (
	"os"
	"strings"

	"gorm.io/gorm"
)

// FromEnv 按 CS_VECTOR_DRIVER 选择向量索引实现，并返回状态说明。
//
//	json（默认）：返回 nil，知识库沿用数据库内 JSON 向量（进程内余弦计算）。
//	qdrant：读取 CS_QDRANT_URL / CS_QDRANT_API_KEY，未配置时降级 json。
//	pgvector：仅在 Postgres 下启用（自动建扩展与表），失败时降级 json。
func FromEnv(db *gorm.DB) (Store, string) {
	driver := strings.ToLower(strings.TrimSpace(os.Getenv("CS_VECTOR_DRIVER")))
	switch driver {
	case "", "json", "db":
		return nil, "json"
	case "qdrant":
		store := NewQdrant()
		if store == nil {
			return nil, "json（CS_QDRANT_URL 未配置，已降级）"
		}
		return store, "qdrant"
	case "pgvector":
		if db == nil || db.Dialector.Name() != "postgres" {
			return nil, "json（非 Postgres，已降级）"
		}
		store, err := NewPGVector(db)
		if err != nil {
			return nil, "json（pgvector 初始化失败：" + err.Error() + "，已降级）"
		}
		return store, "pgvector"
	default:
		return nil, "json（未知 CS_VECTOR_DRIVER=" + driver + "，已降级）"
	}
}
