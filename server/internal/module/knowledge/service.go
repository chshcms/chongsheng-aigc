package knowledge

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"sort"
	"strings"
	"time"
	"unicode"

	"github.com/chongsheng-aigc/server/internal/core"
	"github.com/chongsheng-aigc/server/internal/infra/database"
	"github.com/chongsheng-aigc/server/internal/infra/vectorstore"
	"github.com/chongsheng-aigc/server/internal/module/ai"
	"gorm.io/gorm"
)

// Embedder 文本向量化函数，由装配期注入。
type Embedder func(ctx context.Context, texts []string) ([][]float64, error)

// Service 知识库领域服务：文档入库、分块与混合检索。
type Service struct {
	db         *gorm.DB
	embedder   Embedder
	vectors    vectorstore.Store
	collection string
}

func NewService(db *gorm.DB) *Service { return &Service{db: db, collection: "knowledge"} }

// SetEmbedder 注入向量化实现；未注入时自动降级为关键词检索。
func (s *Service) SetEmbedder(e Embedder) { s.embedder = e }

// SetVectorStore 注入外部向量索引（qdrant / pgvector）；未注入时沿用数据库 JSON 向量。
func (s *Service) SetVectorStore(store vectorstore.Store, collection string) {
	s.vectors = store
	if name := strings.TrimSpace(collection); name != "" {
		s.collection = name
	}
}

func (s *Service) conn(ctx context.Context) *gorm.DB { return database.Scoped(ctx, s.db) }

func nowUTC() time.Time { return time.Now().UTC() }

// ---------- 知识库 ----------

// ListBases 知识库列表。
func (s *Service) ListBases(ctx context.Context) ([]Base, error) {
	var rows []Base
	if err := s.conn(ctx).Order("created_at desc").Find(&rows).Error; err != nil {
		return nil, core.Internal(err)
	}
	if rows == nil {
		rows = []Base{}
	}
	return rows, nil
}

// SaveBase 创建或更新知识库。
func (s *Service) SaveBase(ctx context.Context, id, name, description string) (*Base, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return nil, core.BadRequest("知识库名称不能为空")
	}
	now := nowUTC()
	var row Base
	if id != "" {
		if err := s.conn(ctx).Where("id = ?", id).First(&row).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return nil, core.NotFound("知识库不存在")
			}
			return nil, core.Internal(err)
		}
	}
	if row.ID == "" {
		row = Base{ID: core.NewID(), Status: StatusActive, CreatedAt: now}
	}
	row.Name = name
	row.Description = description
	row.UpdatedAt = now
	if err := s.conn(ctx).Save(&row).Error; err != nil {
		return nil, core.Internal(err)
	}
	return &row, nil
}

// SetDefault 将指定知识库设为租户默认库，同时取消其他库的默认标记。
func (s *Service) SetDefault(ctx context.Context, id string) (*Base, error) {
	now := nowUTC()
	var out Base
	err := s.conn(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Where("id = ? AND status = ?", id, StatusActive).First(&out).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return core.NotFound("知识库不存在")
			}
			return err
		}
		if err := tx.Model(&Base{}).Where("id <> ?", id).Update("is_default", false).Error; err != nil {
			return err
		}
		if err := tx.Model(&Base{}).Where("id = ?", id).Updates(map[string]any{
			"is_default": true, "updated_at": now,
		}).Error; err != nil {
			return err
		}
		out.IsDefault = true
		out.UpdatedAt = now
		return nil
	})
	if err != nil {
		return nil, err
	}
	return &out, nil
}

// DefaultBaseIDs 返回租户默认知识库 ID；未设置时返回空切片。
func (s *Service) DefaultBaseIDs(ctx context.Context) []string {
	var row Base
	if err := s.conn(ctx).Where("status = ? AND is_default = ?", StatusActive, true).
		Order("updated_at desc").First(&row).Error; err != nil || row.ID == "" {
		return nil
	}
	return []string{row.ID}
}

// DeleteBase 删除知识库及其文档与分块。
func (s *Service) DeleteBase(ctx context.Context, id string) error {
	var row Base
	if err := s.conn(ctx).Where("id = ?", id).First(&row).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return core.NotFound("知识库不存在")
		}
		return core.Internal(err)
	}
	return s.conn(ctx).Transaction(func(tx *gorm.DB) error {
		var chunkIDs []string
		if s.vectors != nil {
			if err := tx.Model(&Chunk{}).Where("base_id = ?", id).Pluck("id", &chunkIDs).Error; err != nil {
				return err
			}
		}
		if err := tx.Where("base_id = ?", id).Delete(&Chunk{}).Error; err != nil {
			return err
		}
		if err := tx.Where("base_id = ?", id).Delete(&Document{}).Error; err != nil {
			return err
		}
		if err := tx.Delete(&Base{}, "id = ?", id).Error; err != nil {
			return err
		}
		if s.vectors != nil && len(chunkIDs) > 0 {
			_ = s.vectors.Delete(ctx, s.collection, chunkIDs)
		}
		return nil
	})
}

// ---------- 文档 ----------

// ListDocuments 文档列表。
func (s *Service) ListDocuments(ctx context.Context, baseID string) ([]Document, error) {
	var rows []Document
	if err := s.conn(ctx).Where("base_id = ?", baseID).Order("created_at desc").Find(&rows).Error; err != nil {
		return nil, core.Internal(err)
	}
	if rows == nil {
		rows = []Document{}
	}
	return rows, nil
}

// CreateDocumentInput 文档入库入参。
type CreateDocumentInput struct {
	Title      string
	Content    string
	SourceType string
}

// CreateDocument 文本入库：清洗 → 分块 → 建索引。
func (s *Service) CreateDocument(ctx context.Context, baseID string, in CreateDocumentInput) (*Document, error) {
	content := normaliseText(in.Content)
	if content == "" {
		return nil, core.BadRequest("文档内容不能为空")
	}
	if len([]rune(content)) > 500000 {
		return nil, core.BadRequest("单个文档不超过 50 万字符")
	}
	var base Base
	if err := s.conn(ctx).Where("id = ?", baseID).First(&base).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, core.NotFound("知识库不存在")
		}
		return nil, core.Internal(err)
	}
	title := strings.TrimSpace(in.Title)
	if title == "" {
		title = truncateRunes(content, 30)
	}
	sourceType := in.SourceType
	if sourceType == "" {
		sourceType = "text"
	}
	now := nowUTC()
	doc := Document{
		ID: core.NewID(), BaseID: baseID, Title: title, SourceType: sourceType,
		Content: content, CharCount: len([]rune(content)), Status: DocProcessing,
		CreatedAt: now, UpdatedAt: now,
	}
	if err := s.conn(ctx).Create(&doc).Error; err != nil {
		return nil, core.Internal(err)
	}
	chunks, err := s.indexDocument(ctx, &doc, now)
	if err != nil {
		_ = s.conn(ctx).Model(&Document{}).Where("id = ?", doc.ID).
			Updates(map[string]any{"status": DocFailed, "error_msg": err.Error(), "updated_at": nowUTC()}).Error
		return nil, core.Internal(err)
	}
	doc.ChunkCount = chunks
	doc.Status = DocReady
	doc.UpdatedAt = nowUTC()
	_ = s.refreshCounts(ctx, baseID)
	return &doc, nil
}

// ReindexDocument 重建单个文档的分块索引。
func (s *Service) ReindexDocument(ctx context.Context, docID string) (*Document, error) {
	var doc Document
	if err := s.conn(ctx).Where("id = ?", docID).First(&doc).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, core.NotFound("文档不存在")
		}
		return nil, core.Internal(err)
	}
	if doc.Content == "" {
		return nil, core.BadRequest("文档原文为空，无法重建索引")
	}
	count, err := s.indexDocument(ctx, &doc, nowUTC())
	if err != nil {
		return nil, core.Internal(err)
	}
	doc.ChunkCount = count
	doc.Status = DocReady
	doc.ErrorMsg = ""
	doc.UpdatedAt = nowUTC()
	if err := s.conn(ctx).Save(&doc).Error; err != nil {
		return nil, core.Internal(err)
	}
	_ = s.refreshCounts(ctx, doc.BaseID)
	return &doc, nil
}

// DeleteDocument 删除文档与分块。
func (s *Service) DeleteDocument(ctx context.Context, docID string) error {
	var doc Document
	if err := s.conn(ctx).Where("id = ?", docID).First(&doc).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return core.NotFound("文档不存在")
		}
		return core.Internal(err)
	}
	var chunkIDs []string
	if s.vectors != nil {
		_ = s.conn(ctx).Model(&Chunk{}).Where("doc_id = ?", docID).Pluck("id", &chunkIDs).Error
	}
	if err := s.conn(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Where("doc_id = ?", docID).Delete(&Chunk{}).Error; err != nil {
			return err
		}
		return tx.Delete(&Document{}, "id = ?", docID).Error
	}); err != nil {
		return core.Internal(err)
	}
	if s.vectors != nil && len(chunkIDs) > 0 {
		_ = s.vectors.Delete(ctx, s.collection, chunkIDs)
	}
	_ = s.refreshCounts(ctx, doc.BaseID)
	return nil
}

func (s *Service) indexDocument(ctx context.Context, doc *Document, now time.Time) (int, error) {
	parts := chunkText(doc.Content, 500, 80)
	var vectors [][]float64
	var embeddedAt *time.Time
	if s.embedder != nil && len(parts) > 0 {
		// 向量化失败不阻断入库，检索时自动降级为关键词。
		if vecs, err := s.embedder(ctx, parts); err == nil && len(vecs) == len(parts) {
			vectors = vecs
			at := now
			embeddedAt = &at
		}
	}
	var oldIDs []string
	if s.vectors != nil {
		_ = s.conn(ctx).Model(&Chunk{}).Where("doc_id = ?", doc.ID).Pluck("id", &oldIDs).Error
	}
	created := make([]string, 0, len(parts))
	err := s.conn(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Where("doc_id = ?", doc.ID).Delete(&Chunk{}).Error; err != nil {
			return err
		}
		for i, part := range parts {
			chunk := Chunk{
				ID: core.NewID(), BaseID: doc.BaseID, DocID: doc.ID, Seq: i,
				Content: part, CharCount: len([]rune(part)), CreatedAt: now,
			}
			if i < len(vectors) {
				if raw, err := json.Marshal(vectors[i]); err == nil {
					chunk.EmbeddingJSON = string(raw)
					chunk.EmbeddedAt = embeddedAt
				}
			}
			if err := tx.Create(&chunk).Error; err != nil {
				return err
			}
			created = append(created, chunk.ID)
		}
		return nil
	})
	if err != nil {
		return 0, err
	}
	s.syncVectorIndex(ctx, doc, vectors, oldIDs, created)
	return len(parts), nil
}

// syncVectorIndex 增量维护外部向量索引；失败只影响向量召回，不影响入库。
func (s *Service) syncVectorIndex(ctx context.Context, doc *Document, vectors [][]float64, oldIDs, newIDs []string) {
	if s.vectors == nil {
		return
	}
	if len(oldIDs) > 0 {
		_ = s.vectors.Delete(ctx, s.collection, oldIDs)
	}
	if len(vectors) == 0 {
		return
	}
	items := make([]vectorstore.Vector, 0, len(newIDs))
	for i, id := range newIDs {
		if i >= len(vectors) {
			break
		}
		items = append(items, vectorstore.Vector{
			ID:     id,
			Values: vectors[i],
			Metadata: map[string]string{
				"baseId": doc.BaseID,
				"docId":  doc.ID,
			},
		})
	}
	_ = s.vectors.Upsert(ctx, s.collection, items)
}

func (s *Service) refreshCounts(ctx context.Context, baseID string) error {
	var docCount, chunkCount int64
	if err := s.conn(ctx).Model(&Document{}).Where("base_id = ?", baseID).Count(&docCount).Error; err != nil {
		return err
	}
	if err := s.conn(ctx).Model(&Chunk{}).Where("base_id = ?", baseID).Count(&chunkCount).Error; err != nil {
		return err
	}
	return s.conn(ctx).Model(&Base{}).Where("id = ?", baseID).
		Updates(map[string]any{"doc_count": docCount, "chunk_count": chunkCount, "updated_at": nowUTC()}).Error
}

// ---------- 检索 ----------

// Hit 检索命中。
type Hit struct {
	ChunkID      string  `json:"chunkId"`
	DocID        string  `json:"docId"`
	DocTitle     string  `json:"docTitle"`
	Seq          int     `json:"seq"`
	Content      string  `json:"content"`
	Score        float64 `json:"score"`
	KeywordScore float64 `json:"keywordScore"`
	VectorScore  float64 `json:"vectorScore"`
}

// SearchResult 检索结果。
type SearchResult struct {
	Query  string `json:"query"`
	Mode   string `json:"mode"`
	Total  int    `json:"total"`
	TookMs int64  `json:"tookMs"`
	Hits   []Hit  `json:"hits"`
}

// Search 知识库混合检索：关键词与向量双路召回，RRF 融合后重排。
func (s *Service) Search(ctx context.Context, baseID, query string, topK int) (*SearchResult, error) {
	started := time.Now()
	query = strings.TrimSpace(query)
	if query == "" {
		return nil, core.BadRequest("检索内容不能为空")
	}
	if topK <= 0 || topK > 20 {
		topK = 5
	}
	var base Base
	if err := s.conn(ctx).Where("id = ?", baseID).First(&base).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, core.NotFound("知识库不存在")
		}
		return nil, core.Internal(err)
	}
	hits, total, mode, err := s.search(ctx, []string{baseID}, query, topK)
	if err != nil {
		return nil, err
	}
	return &SearchResult{Query: query, Mode: mode, Total: total, TookMs: time.Since(started).Milliseconds(), Hits: hits}, nil
}

func (s *Service) search(ctx context.Context, baseIDs []string, query string, topK int) ([]Hit, int, string, error) {
	if len(baseIDs) == 0 {
		return []Hit{}, 0, "keyword", nil
	}
	var chunks []Chunk
	if err := s.conn(ctx).Where("base_id IN ?", baseIDs).Limit(3000).Find(&chunks).Error; err != nil {
		return nil, 0, "", core.Internal(err)
	}
	if len(chunks) == 0 {
		return []Hit{}, 0, "keyword", nil
	}
	docIDs := make([]string, 0, len(chunks))
	seen := map[string]bool{}
	for _, c := range chunks {
		if !seen[c.DocID] {
			seen[c.DocID] = true
			docIDs = append(docIDs, c.DocID)
		}
	}
	var docs []Document
	if err := s.conn(ctx).Where("id IN ?", docIDs).Find(&docs).Error; err != nil {
		return nil, 0, "", core.Internal(err)
	}
	titles := map[string]string{}
	for _, d := range docs {
		titles[d.ID] = d.Title
	}

	terms := queryTerms(query)
	lowerQuery := strings.ToLower(query)
	var queryVec []float64
	if s.embedder != nil {
		if vecs, err := s.embedder(ctx, []string{query}); err == nil && len(vecs) == 1 {
			queryVec = vecs[0]
		}
	}

	kwScores := make([]float64, len(chunks))
	vecScores := make([]float64, len(chunks))
	// 优先使用外部向量索引；未覆盖的分块回退数据库内 JSON 向量。
	storeScores := map[string]float64{}
	if queryVec != nil && s.vectors != nil {
		limit := topK * 4
		if limit < 20 {
			limit = 20
		}
		if limit > len(chunks) {
			limit = len(chunks)
		}
		if results, err := s.vectors.Search(ctx, s.collection, queryVec, limit, vectorstore.Filter{"baseId": baseIDs}); err == nil {
			for _, item := range results {
				storeScores[item.ID] = item.Score
			}
		}
	}
	vectorUsed := false
	for i, c := range chunks {
		text := strings.ToLower(c.Content)
		title := strings.ToLower(titles[c.DocID])
		score := 0.0
		for _, term := range terms {
			count := strings.Count(text, term)
			if count > 5 {
				count = 5
			}
			score += float64(count)
			if strings.Contains(title, term) {
				score += 2
			}
		}
		if strings.Contains(text, lowerQuery) {
			score += 6
		}
		// 长分块做轻度归一，避免长文本天然占优。
		kwScores[i] = score / math.Sqrt(float64(c.CharCount)/200+1)
		if queryVec == nil {
			continue
		}
		if value, ok := storeScores[c.ID]; ok {
			vecScores[i] = value
		} else if c.EmbeddingJSON != "" {
			var vec []float64
			if json.Unmarshal([]byte(c.EmbeddingJSON), &vec) == nil && len(vec) == len(queryVec) {
				vecScores[i] = cosine(queryVec, vec)
			}
		}
		if vecScores[i] > 0 {
			vectorUsed = true
		}
	}

	// RRF 融合：关键词与向量各自排名后取倒数排名和。
	const rrfK = 60.0
	kwRank := rankScores(kwScores)
	vecRank := rankScores(vecScores)
	scored := make([]Hit, 0, len(chunks))
	for i, c := range chunks {
		fused := 0.0
		if rank, ok := kwRank[i]; ok {
			fused += 1 / (rrfK + float64(rank))
		}
		if rank, ok := vecRank[i]; ok {
			fused += 1 / (rrfK + float64(rank))
		}
		if fused <= 0 {
			continue
		}
		// 重排：词覆盖率与标题命中给予小幅加成。
		fused += 0.01*coverage(terms, strings.ToLower(c.Content)) + titleBonus(terms, titles[c.DocID])
		scored = append(scored, Hit{
			ChunkID: c.ID, DocID: c.DocID, DocTitle: titles[c.DocID],
			Seq: c.Seq, Content: c.Content,
			Score:        round4(fused),
			KeywordScore: round4(kwScores[i]),
			VectorScore:  round4(vecScores[i]),
		})
	}
	sort.SliceStable(scored, func(i, j int) bool { return scored[i].Score > scored[j].Score })
	total := len(scored)
	if len(scored) > topK {
		scored = scored[:topK]
	}
	mode := "keyword"
	if vectorUsed {
		mode = "hybrid"
	}
	return scored, total, mode, nil
}

func rankScores(scores []float64) map[int]int {
	idx := make([]int, 0, len(scores))
	for i, v := range scores {
		if v > 0 {
			idx = append(idx, i)
		}
	}
	sort.SliceStable(idx, func(a, b int) bool { return scores[idx[a]] > scores[idx[b]] })
	rank := make(map[int]int, len(idx))
	for r, i := range idx {
		rank[i] = r + 1
	}
	return rank
}

func cosine(a, b []float64) float64 {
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

func coverage(terms []string, text string) float64 {
	if len(terms) == 0 {
		return 0
	}
	hit := 0
	for _, term := range terms {
		if strings.Contains(text, term) {
			hit++
		}
	}
	return float64(hit) / float64(len(terms))
}

func titleBonus(terms []string, title string) float64 {
	lower := strings.ToLower(title)
	for _, term := range terms {
		if strings.Contains(lower, term) {
			return 0.005
		}
	}
	return 0
}

func round4(v float64) float64 { return math.Round(v*10000) / 10000 }

// Retrieve 实现 ai.Retriever，为对话注入知识库片段。
func (s *Service) Retrieve(ctx context.Context, baseIDs []string, query string, topK int) ([]ai.Passage, error) {
	if topK <= 0 || topK > 10 {
		topK = 4
	}
	hits, _, _, err := s.search(ctx, baseIDs, query, topK)
	if err != nil {
		return nil, err
	}
	out := make([]ai.Passage, 0, len(hits))
	for _, hit := range hits {
		out = append(out, ai.Passage{
			ChunkID: hit.ChunkID, DocID: hit.DocID, DocTitle: hit.DocTitle,
			Content: hit.Content, Score: hit.Score,
		})
	}
	return out, nil
}

// ---------- 文本处理 ----------

// normaliseText 清理不可见字符并压缩空白。
func normaliseText(raw string) string {
	raw = strings.ReplaceAll(raw, "\r\n", "\n")
	raw = strings.ReplaceAll(raw, "\r", "\n")
	var b strings.Builder
	b.Grow(len(raw))
	blank := 0
	for _, r := range raw {
		if r == '\n' {
			blank++
			if blank > 2 {
				continue
			}
			b.WriteRune(r)
			continue
		}
		if unicode.IsSpace(r) {
			b.WriteRune(' ')
			continue
		}
		blank = 0
		b.WriteRune(r)
	}
	return strings.TrimSpace(b.String())
}

// chunkText 按段落聚合分块，块间保留少量重叠以提升召回。
func chunkText(content string, maxRunes, overlap int) []string {
	paragraphs := strings.Split(content, "\n")
	var chunks []string
	var buf []rune
	flush := func() {
		if len(buf) == 0 {
			return
		}
		chunks = append(chunks, strings.TrimSpace(string(buf)))
		if overlap > 0 && len(buf) > overlap {
			buf = append([]rune{}, buf[len(buf)-overlap:]...)
		} else {
			buf = nil
		}
	}
	for _, para := range paragraphs {
		runes := []rune(strings.TrimSpace(para))
		if len(runes) == 0 {
			continue
		}
		for len(runes) > 0 {
			space := maxRunes - len(buf)
			if space <= 0 {
				flush()
				continue
			}
			if len(runes) <= space {
				buf = append(buf, runes...)
				buf = append(buf, '\n')
				break
			}
			buf = append(buf, runes[:space]...)
			runes = runes[space:]
			flush()
		}
	}
	if len(buf) > 0 {
		chunks = append(chunks, strings.TrimSpace(string(buf)))
	}
	out := make([]string, 0, len(chunks))
	for _, c := range chunks {
		if strings.TrimSpace(c) != "" {
			out = append(out, c)
		}
	}
	if len(out) == 0 {
		out = []string{content}
	}
	return out
}

// queryTerms 提取检索词：英文按词，中文按二元组。
func queryTerms(query string) []string {
	query = strings.ToLower(query)
	var terms []string
	seen := map[string]bool{}
	add := func(term string) {
		if term == "" || seen[term] {
			return
		}
		seen[term] = true
		terms = append(terms, term)
	}
	var word []rune
	var cjk []rune
	flushWord := func() {
		if len(word) >= 2 {
			add(string(word))
		}
		word = nil
	}
	flushCJK := func() {
		if len(cjk) == 1 {
			add(string(cjk))
		}
		for i := 0; i+1 < len(cjk); i++ {
			add(string(cjk[i : i+2]))
		}
		cjk = nil
	}
	for _, r := range query {
		switch {
		case unicode.Is(unicode.Han, r):
			flushWord()
			cjk = append(cjk, r)
		case unicode.IsLetter(r) || unicode.IsDigit(r):
			flushCJK()
			word = append(word, r)
		default:
			flushWord()
			flushCJK()
		}
	}
	flushWord()
	flushCJK()
	if len(terms) == 0 && strings.TrimSpace(query) != "" {
		terms = append(terms, strings.TrimSpace(query))
	}
	return terms
}

func truncateRunes(s string, max int) string {
	runes := []rune(s)
	if len(runes) <= max {
		return s
	}
	return string(runes[:max])
}
