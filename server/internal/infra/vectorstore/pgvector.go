package vectorstore

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"gorm.io/gorm"
)

// PGVector 基于 PostgreSQL + pgvector 扩展的向量索引。
type PGVector struct {
	db *gorm.DB
}

// NewPGVector 在 Postgres 上初始化扩展与表结构；非 Postgres 直接报错由调用方降级。
func NewPGVector(db *gorm.DB) (*PGVector, error) {
	if db == nil {
		return nil, fmt.Errorf("pgvector: db is nil")
	}
	if db.Dialector.Name() != "postgres" {
		return nil, fmt.Errorf("pgvector: unsupported driver %q", db.Dialector.Name())
	}
	store := &PGVector{db: db}
	if err := store.migrate(); err != nil {
		return nil, err
	}
	return store, nil
}

func (p *PGVector) Name() string { return "pgvector" }

func (p *PGVector) migrate() error {
	stmts := []string{
		`CREATE EXTENSION IF NOT EXISTS vector`,
		`CREATE TABLE IF NOT EXISTS vector_point (
			collection varchar(64) NOT NULL,
			point_id varchar(64) NOT NULL,
			base_id varchar(64),
			doc_id varchar(64),
			embedding vector NOT NULL,
			PRIMARY KEY (collection, point_id)
		)`,
		`CREATE INDEX IF NOT EXISTS idx_vector_point_collection ON vector_point (collection, base_id)`,
	}
	for _, stmt := range stmts {
		if err := p.db.Exec(stmt).Error; err != nil {
			return fmt.Errorf("pgvector migrate: %w", err)
		}
	}
	return nil
}

func vectorLiteral(values []float64) string {
	parts := make([]string, len(values))
	for i, value := range values {
		parts[i] = strconv.FormatFloat(value, 'f', -1, 64)
	}
	return "[" + strings.Join(parts, ",") + "]"
}

func (p *PGVector) Upsert(ctx context.Context, collection string, vectors []Vector) error {
	for _, item := range vectors {
		if item.ID == "" || len(item.Values) == 0 {
			continue
		}
		if err := p.db.WithContext(ctx).Exec(
			`INSERT INTO vector_point (collection, point_id, base_id, doc_id, embedding)
			 VALUES (?, ?, ?, ?, ?::vector)
			 ON CONFLICT (collection, point_id) DO UPDATE
			 SET base_id = EXCLUDED.base_id, doc_id = EXCLUDED.doc_id, embedding = EXCLUDED.embedding`,
			collection, item.ID, item.Metadata["baseId"], item.Metadata["docId"], vectorLiteral(item.Values),
		).Error; err != nil {
			return err
		}
	}
	return nil
}

func (p *PGVector) Delete(ctx context.Context, collection string, ids []string) error {
	if len(ids) == 0 {
		return nil
	}
	return p.db.WithContext(ctx).Exec(
		`DELETE FROM vector_point WHERE collection = ? AND point_id IN ?`, collection, ids,
	).Error
}

func (p *PGVector) Search(ctx context.Context, collection string, vector []float64, topK int, filter Filter) ([]Result, error) {
	if len(vector) == 0 {
		return nil, fmt.Errorf("pgvector: empty vector")
	}
	if topK <= 0 {
		topK = 5
	}
	literal := vectorLiteral(vector)
	sql := `SELECT point_id, 1 - (embedding <=> ?::vector) AS score FROM vector_point WHERE collection = ?`
	args := []any{literal, collection}
	if baseIDs := filter["baseId"]; len(baseIDs) > 0 {
		sql += ` AND base_id IN ?`
		args = append(args, baseIDs)
	}
	sql += ` ORDER BY embedding <=> ?::vector LIMIT ?`
	args = append(args, literal, topK)

	rows, err := p.db.WithContext(ctx).Raw(sql, args...).Rows()
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := make([]Result, 0, topK)
	for rows.Next() {
		var (
			id    string
			score float64
		)
		if err := rows.Scan(&id, &score); err != nil {
			return nil, err
		}
		if score <= 0 {
			continue
		}
		out = append(out, Result{ID: id, Score: score})
	}
	return out, rows.Err()
}
