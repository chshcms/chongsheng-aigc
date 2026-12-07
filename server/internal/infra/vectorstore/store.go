package vectorstore

import (
	"context"
	"math"
	"sort"
	"sync"
)

// Vector 待索引向量：ID 为业务主键（知识分块 ID），Metadata 用于过滤。
type Vector struct {
	ID       string
	Values   []float64
	Metadata map[string]string
}

// Filter 等值过滤：key 对应任一 value 即命中（IN 语义）。
type Filter map[string][]string

// Result 向量检索结果。
type Result struct {
	ID    string
	Score float64
}

// Store 向量索引抽象：知识库写入与检索共用。
type Store interface {
	// Name 返回实现名称，用于状态展示与日志。
	Name() string
	Upsert(ctx context.Context, collection string, vectors []Vector) error
	Delete(ctx context.Context, collection string, ids []string) error
	Search(ctx context.Context, collection string, vector []float64, topK int, filter Filter) ([]Result, error)
}

// Local 进程内向量索引：默认降级实现，也用于测试与 mock。
type Local struct {
	mu    sync.RWMutex
	items map[string]map[string]Vector
}

// NewLocal 创建进程内向量索引。
func NewLocal() *Local {
	return &Local{items: map[string]map[string]Vector{}}
}

func (l *Local) Name() string { return "local" }

func (l *Local) Upsert(_ context.Context, collection string, vectors []Vector) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.items[collection] == nil {
		l.items[collection] = map[string]Vector{}
	}
	for _, v := range vectors {
		if v.ID == "" || len(v.Values) == 0 {
			continue
		}
		l.items[collection][v.ID] = v
	}
	return nil
}

func (l *Local) Delete(_ context.Context, collection string, ids []string) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	items := l.items[collection]
	for _, id := range ids {
		delete(items, id)
	}
	return nil
}

func (l *Local) Search(_ context.Context, collection string, vector []float64, topK int, filter Filter) ([]Result, error) {
	if topK <= 0 {
		topK = 5
	}
	l.mu.RLock()
	defer l.mu.RUnlock()
	out := make([]Result, 0, len(l.items[collection]))
	for _, item := range l.items[collection] {
		if !matchFilter(item.Metadata, filter) {
			continue
		}
		score := Cosine(vector, item.Values)
		if score <= 0 {
			continue
		}
		out = append(out, Result{ID: item.ID, Score: score})
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Score > out[j].Score })
	if len(out) > topK {
		out = out[:topK]
	}
	return out, nil
}

func matchFilter(metadata map[string]string, filter Filter) bool {
	for key, values := range filter {
		if len(values) == 0 {
			continue
		}
		actual := metadata[key]
		hit := false
		for _, value := range values {
			if actual == value {
				hit = true
				break
			}
		}
		if !hit {
			return false
		}
	}
	return true
}

// Cosine 余弦相似度；维度不一致或零向量返回 0。
func Cosine(a, b []float64) float64 {
	if len(a) != len(b) || len(a) == 0 {
		return 0
	}
	var dot, na, nb float64
	for i := range a {
		dot += a[i] * b[i]
		na += a[i] * a[i]
		nb += b[i] * b[i]
	}
	if na == 0 || nb == 0 {
		return 0
	}
	return dot / (math.Sqrt(na) * math.Sqrt(nb))
}
