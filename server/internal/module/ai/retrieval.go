package ai

import "context"

// Passage 知识库检索片段。
type Passage struct {
	ChunkID  string
	DocID    string
	DocTitle string
	Content  string
	Score    float64
}

// Citation 结构化引用，随消息返回给前端做可回溯标注。
type Citation struct {
	Index    int     `json:"index"`
	ChunkID  string  `json:"chunkId"`
	DocID    string  `json:"docId"`
	DocTitle string  `json:"docTitle"`
	Content  string  `json:"content"`
	Score    float64 `json:"score"`
}

// Retriever 知识库检索接口，由 knowledge 模块实现并在装配期注入。
type Retriever interface {
	Retrieve(ctx context.Context, baseIDs []string, query string, topK int) ([]Passage, error)
}

// SetRetriever 注入知识库检索实现。
func (s *Service) SetRetriever(r Retriever) { s.retriever = r }

// SetDefaultKnowledgeBases 注入默认知识库解析函数，用于对话未显式指定知识库时兜底。
func (s *Service) SetDefaultKnowledgeBases(fn func(ctx context.Context) []string) { s.defaultKB = fn }
