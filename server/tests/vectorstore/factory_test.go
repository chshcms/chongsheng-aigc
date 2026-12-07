package vectorstore_test

import (
	"strings"
	"testing"

	"github.com/chongsheng-aigc/server/internal/config"
	"github.com/chongsheng-aigc/server/internal/infra/database"
	"github.com/chongsheng-aigc/server/internal/infra/vectorstore"
)

func TestFromEnvDefaultsToJSON(t *testing.T) {
	t.Setenv("CS_VECTOR_DRIVER", "")
	store, mode := vectorstore.FromEnv(nil)
	if store != nil || mode != "json" {
		t.Fatalf("expected json default, got store=%v mode=%q", store, mode)
	}
	t.Setenv("CS_VECTOR_DRIVER", "json")
	store, mode = vectorstore.FromEnv(nil)
	if store != nil || mode != "json" {
		t.Fatalf("expected json, got store=%v mode=%q", store, mode)
	}
}

func TestFromEnvQdrantWithoutURL(t *testing.T) {
	t.Setenv("CS_VECTOR_DRIVER", "qdrant")
	t.Setenv("CS_QDRANT_URL", "")
	store, mode := vectorstore.FromEnv(nil)
	if store != nil || !strings.Contains(mode, "降级") {
		t.Fatalf("expected degraded json, got store=%v mode=%q", store, mode)
	}
}

func TestFromEnvPGVectorDegradesOnSQLite(t *testing.T) {
	db, err := database.Open(config.DBConfig{Driver: "sqlite", DSN: "file:vector-factory?mode=memory&cache=shared"})
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	t.Setenv("CS_VECTOR_DRIVER", "pgvector")
	store, mode := vectorstore.FromEnv(db)
	if store != nil || !strings.Contains(mode, "非 Postgres") {
		t.Fatalf("expected degraded json, got store=%v mode=%q", store, mode)
	}
}

func TestFromEnvUnknownDriver(t *testing.T) {
	t.Setenv("CS_VECTOR_DRIVER", "milvus")
	store, mode := vectorstore.FromEnv(nil)
	if store != nil || !strings.Contains(mode, "未知") {
		t.Fatalf("expected degraded json, got store=%v mode=%q", store, mode)
	}
}
