package stores

import "context"

// VectorStore 向量存储统一接口
type VectorStore interface {
	// CreateIndex 创建向量索引
	// pgvector: 创建 GIN/IVFFlat/HNSW 索引
	// redis: 创建 RediSearch HNSW 索引
	CreateIndex(ctx context.Context, indexName string, dimension int) error

	// Upsert 插入或更新向量
	Upsert(ctx context.Context, indexName string, doc *VectorDoc) error

	// Search 向量检索（KNN）
	Search(ctx context.Context, indexName string, query []float32, topK int) ([]*VectorDoc, error)

	// BatchUpsert 批量插入
	BatchUpsert(ctx context.Context, indexName string, docs []*VectorDoc) error

	// Delete 删除向量
	Delete(ctx context.Context, indexName string, docID string) error

	// SearchWithScore 向量检索（带相似度分数）
	// minScore > 0 时，pgvector 在 SQL 层过滤低分结果；redis 在应用层过滤。
	SearchWithScore(ctx context.Context, indexName string, query []float32, topK int, minScore float64) ([]*VectorSearchResult, error)

	// SearchByKeywords 关键词检索（redis 专用）
	// pgvector 不支持关键词检索，返回空结果
	SearchByKeywords(ctx context.Context, indexName string, keywords []string, topK int) ([]*VectorDoc, error)

	// GetByID 根据 ID 获取
	GetByID(ctx context.Context, indexName string, docID string) (*VectorDoc, error)

	// UpdateImportance 更新重要性分数（redis 专用）
	// pgvector 通过 UPDATE SQL 实现
	UpdateImportance(ctx context.Context, indexName string, docID string, importance float64) error

	// ListAll 列出所有文档 ID
	ListAll(ctx context.Context, indexName string) ([]string, error)

	// DeleteIndex 删除索引
	DeleteIndex(ctx context.Context, indexName string) error

	// Stats 获取索引统计信息
	Stats(ctx context.Context, indexName string) (map[string]interface{}, error)
}

// VectorDoc 向量文档
type VectorDoc struct {
	ID         string    // 文档 ID
	Content    string    // 文本内容
	Vector     []float32 // 向量
	Keywords   []string  // 关键词
	Importance float64   // 重要性分数
	CreatedAt  int64     // 创建时间戳
}

// VectorSearchResult 向量检索结果
type VectorSearchResult struct {
	Doc   *VectorDoc
	Score float64 // 相似度分数
}
