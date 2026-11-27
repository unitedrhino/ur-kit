// 文件说明：提供 PostgreSQL 向量存储、关键词召回及向量/数组结果解析。
package stores

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"github.com/lib/pq"
	"github.com/zeromicro/go-zero/core/logx"
	"gorm.io/gorm"
)

// PgVectorStore pgvector 向量存储实现
type PgVectorStore struct {
	db *gorm.DB
}

// NewPgVectorStore 创建 pgvector 向量存储
func NewPgVectorStore(db *gorm.DB) *PgVectorStore {
	return &PgVectorStore{db: db}
}

func shouldUsePgvectorHNSWIndex(dimension int) bool {
	return dimension > 0 && dimension <= 2000
}

// CreateIndex 创建向量索引（创建表 + HNSW 索引）
func (p *PgVectorStore) CreateIndex(ctx context.Context, indexName string, dimension int) error {
	tableName := fmt.Sprintf("vector_docs_%s", indexName)

	if err := p.db.WithContext(ctx).Exec(`CREATE EXTENSION IF NOT EXISTS vector`).Error; err != nil {
		return ErrFmt(err)
	}

	// 创建表
	createTableSQL := fmt.Sprintf(`
		CREATE TABLE IF NOT EXISTS %s (
			id VARCHAR(255) PRIMARY KEY,
			content TEXT,
			vector vector(%d),
			keywords TEXT[],
			importance DECIMAL(3,2),
			created_at BIGINT
		)
	`, tableName, dimension)

	if err := p.db.WithContext(ctx).Exec(createTableSQL).Error; err != nil {
		return ErrFmt(err)
	}

	if shouldUsePgvectorHNSWIndex(dimension) {
		indexNameSQL := fmt.Sprintf("idx_vector_%s_hnsw", indexName)
		createIndexSQL := fmt.Sprintf(`
			CREATE INDEX IF NOT EXISTS %s
			ON %s USING hnsw (vector vector_cosine_ops)
		`, indexNameSQL, tableName)

		if err := p.db.WithContext(ctx).Exec(createIndexSQL).Error; err != nil {
			return ErrFmt(err)
		}
	} else {
		logx.Infof("Skip pgvector hnsw index for %s because dimension=%d exceeds limit", indexName, dimension)
	}

	// 为关键词数组创建 GIN 索引，支持 SearchByKeywords 的高效数组重叠查询。
	ginIndexNameSQL := fmt.Sprintf("idx_vector_%s_keywords_gin", indexName)
	createGinIndexSQL := fmt.Sprintf(`
		CREATE INDEX IF NOT EXISTS %s
		ON %s USING gin (keywords)
	`, ginIndexNameSQL, tableName)
	if err := p.db.WithContext(ctx).Exec(createGinIndexSQL).Error; err != nil {
		logx.WithContext(ctx).Infof("Create keywords gin index failed for %s: %v", indexName, err)
	}

	logx.Infof("Created pgvector index: %s", indexName)
	return nil
}

// Upsert 插入或更新指定索引中的向量；关键词通过参数绑定无损保存，失败返回存储错误。
func (p *PgVectorStore) Upsert(ctx context.Context, indexName string, doc *VectorDoc) error {
	tableName := fmt.Sprintf("vector_docs_%s", indexName)

	// 空关键词编码为空数组而非 SQL NULL；驱动负责引号、逗号、换行和反斜杠的转义。
	keywordsArray := pq.StringArray(append([]string{}, doc.Keywords...))

	// 向量字面量格式: '[0.1,0.2,0.3]'
	vectorLiteral := p.vectorToLiteral(doc.Vector)

	upsertSQL := fmt.Sprintf(`
		INSERT INTO %s (id, content, vector, keywords, importance, created_at)
		VALUES (?, ?, %s, ?::text[], ?, ?)
		ON CONFLICT (id) DO UPDATE SET
			content = EXCLUDED.content,
			vector = EXCLUDED.vector,
			keywords = EXCLUDED.keywords,
			importance = EXCLUDED.importance
	`, tableName, vectorLiteral)

	return ErrFmt(p.db.WithContext(ctx).Exec(upsertSQL,
		doc.ID, doc.Content, keywordsArray, doc.Importance, doc.CreatedAt).Error)
}

// Search 向量检索（余弦相似度）
func (p *PgVectorStore) Search(ctx context.Context, indexName string, query []float32, topK int) ([]*VectorDoc, error) {
	tableName := fmt.Sprintf("vector_docs_%s", indexName)
	vectorLiteral := p.vectorToLiteral(query)

	searchSQL := fmt.Sprintf(`
		SELECT id, content, vector, keywords, importance, created_at
		FROM %s
		ORDER BY vector <=> %s
		LIMIT ?
	`, tableName, vectorLiteral)

	rows, err := p.db.WithContext(ctx).Raw(searchSQL, topK).Rows()
	if err != nil {
		return nil, ErrFmt(err)
	}
	defer rows.Close()

	var results []*VectorDoc
	for rows.Next() {
		var doc VectorDoc
		var vectorStr string
		var keywordsStr string

		err := rows.Scan(&doc.ID, &doc.Content, &vectorStr, &keywordsStr,
			&doc.Importance, &doc.CreatedAt)
		if err != nil {
			return nil, ErrFmt(err)
		}

		// 解析向量和关键词
		doc.Vector = p.parseVector(vectorStr)
		doc.Keywords = p.parseKeywords(keywordsStr)
		results = append(results, &doc)
	}

	return results, nil
}

// BatchUpsert 批量插入
func (p *PgVectorStore) BatchUpsert(ctx context.Context, indexName string, docs []*VectorDoc) error {
	if len(docs) == 0 {
		return nil
	}

	// 确保索引存在（dimension 从第一个 doc 获取）
	if err := p.CreateIndex(ctx, indexName, len(docs[0].Vector)); err != nil {
		return err
	}

	// 批量插入（逐条 upsert）
	for _, doc := range docs {
		if err := p.Upsert(ctx, indexName, doc); err != nil {
			return err
		}
	}

	return nil
}

// Delete 删除向量
func (p *PgVectorStore) Delete(ctx context.Context, indexName string, docID string) error {
	tableName := fmt.Sprintf("vector_docs_%s", indexName)
	deleteSQL := fmt.Sprintf("DELETE FROM %s WHERE id = ?", tableName)
	return ErrFmt(p.db.WithContext(ctx).Exec(deleteSQL, docID).Error)
}

// SearchWithScore 向量检索（带相似度分数）
// minScore > 0 时在 SQL 层增加相似度阈值过滤，减少无效数据传输。
func (p *PgVectorStore) SearchWithScore(ctx context.Context, indexName string, query []float32, topK int, minScore float64) ([]*VectorSearchResult, error) {
	tableName := fmt.Sprintf("vector_docs_%s", indexName)
	vectorLiteral := p.vectorToLiteral(query)

	var searchSQL string
	if minScore > 0 {
		searchSQL = fmt.Sprintf(`
			SELECT id, content, vector, keywords, importance, created_at,
				   1 - (vector <=> %s) AS similarity
			FROM %s
			WHERE 1 - (vector <=> %s) > %f
			ORDER BY vector <=> %s
			LIMIT ?
		`, vectorLiteral, tableName, vectorLiteral, minScore, vectorLiteral)
	} else {
		searchSQL = fmt.Sprintf(`
			SELECT id, content, vector, keywords, importance, created_at,
				   1 - (vector <=> %s) AS similarity
			FROM %s
			ORDER BY vector <=> %s
			LIMIT ?
		`, vectorLiteral, tableName, vectorLiteral)
	}

	rows, err := p.db.WithContext(ctx).Raw(searchSQL, topK).Rows()
	if err != nil {
		return nil, ErrFmt(err)
	}
	defer rows.Close()

	var results []*VectorSearchResult
	for rows.Next() {
		var doc VectorDoc
		var vectorStr string
		var keywordsStr string
		var similarity float64

		err := rows.Scan(&doc.ID, &doc.Content, &vectorStr, &keywordsStr,
			&doc.Importance, &doc.CreatedAt, &similarity)
		if err != nil {
			return nil, ErrFmt(err)
		}

		doc.Vector = p.parseVector(vectorStr)
		doc.Keywords = p.parseKeywords(keywordsStr)
		results = append(results, &VectorSearchResult{
			Doc:   &doc,
			Score: similarity,
		})
	}

	return results, nil
}

// SearchByKeywords 关键词检索（基于 keywords TEXT[] 数组重叠）。
// 返回与查询关键词存在交集的文档，按匹配关键词数量降序、id 升序排列。
func (p *PgVectorStore) SearchByKeywords(ctx context.Context, indexName string, keywords []string, topK int) ([]*VectorDoc, error) {
	if len(keywords) == 0 {
		return []*VectorDoc{}, nil
	}
	tableName := fmt.Sprintf("vector_docs_%s", indexName)

	searchSQL := fmt.Sprintf(`
		SELECT id, content, vector, keywords, importance, created_at,
			(SELECT count(*) FROM unnest(keywords) k WHERE k = ANY (?::text[])) AS match_count
		FROM %s
		WHERE keywords && ?::text[]
		ORDER BY match_count DESC, id ASC
		LIMIT ?
	`, tableName)

	// 使用数组参数，避免 GORM 将多个关键词展开为 SQL 元组，或误解词内逗号。
	keywordsArray := pq.StringArray(keywords)
	rows, err := p.db.WithContext(ctx).Raw(searchSQL, keywordsArray, keywordsArray, topK).Rows()
	if err != nil {
		return nil, ErrFmt(err)
	}
	defer rows.Close()

	var results []*VectorDoc
	for rows.Next() {
		var doc VectorDoc
		var vectorStr string
		var keywordsStr string
		var matchCount int

		err := rows.Scan(&doc.ID, &doc.Content, &vectorStr, &keywordsStr,
			&doc.Importance, &doc.CreatedAt, &matchCount)
		if err != nil {
			return nil, ErrFmt(err)
		}

		doc.Vector = p.parseVector(vectorStr)
		doc.Keywords = p.parseKeywords(keywordsStr)
		results = append(results, &doc)
	}

	return results, nil
}

// GetByID 根据 ID 获取
func (p *PgVectorStore) GetByID(ctx context.Context, indexName string, docID string) (*VectorDoc, error) {
	tableName := fmt.Sprintf("vector_docs_%s", indexName)

	getSQL := fmt.Sprintf(`
		SELECT id, content, vector, keywords, importance, created_at
		FROM %s
		WHERE id = ?
	`, tableName)

	var doc VectorDoc
	var vectorStr string
	var keywordsStr string

	row := p.db.WithContext(ctx).Raw(getSQL, docID).Row()
	err := row.Scan(&doc.ID, &doc.Content, &vectorStr, &keywordsStr,
		&doc.Importance, &doc.CreatedAt)
	if err != nil {
		if err == gorm.ErrRecordNotFound {
			return nil, nil
		}
		return nil, ErrFmt(err)
	}

	doc.Vector = p.parseVector(vectorStr)
	doc.Keywords = p.parseKeywords(keywordsStr)
	return &doc, nil
}

// UpdateImportance 更新重要性分数
func (p *PgVectorStore) UpdateImportance(ctx context.Context, indexName string, docID string, importance float64) error {
	tableName := fmt.Sprintf("vector_docs_%s", indexName)
	updateSQL := fmt.Sprintf("UPDATE %s SET importance = ? WHERE id = ?", tableName)
	return ErrFmt(p.db.WithContext(ctx).Exec(updateSQL, importance, docID).Error)
}

// ListAll 列出所有文档 ID
func (p *PgVectorStore) ListAll(ctx context.Context, indexName string) ([]string, error) {
	tableName := fmt.Sprintf("vector_docs_%s", indexName)

	listSQL := fmt.Sprintf("SELECT id FROM %s", tableName)
	rows, err := p.db.WithContext(ctx).Raw(listSQL).Rows()
	if err != nil {
		return nil, ErrFmt(err)
	}
	defer rows.Close()

	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, ErrFmt(err)
		}
		ids = append(ids, id)
	}

	return ids, nil
}

// DeleteIndex 删除索引（删除表）
func (p *PgVectorStore) DeleteIndex(ctx context.Context, indexName string) error {
	tableName := fmt.Sprintf("vector_docs_%s", indexName)
	dropSQL := fmt.Sprintf("DROP TABLE IF EXISTS %s", tableName)
	return ErrFmt(p.db.WithContext(ctx).Exec(dropSQL).Error)
}

// Stats 获取索引统计信息
func (p *PgVectorStore) Stats(ctx context.Context, indexName string) (map[string]any, error) {
	tableName := fmt.Sprintf("vector_docs_%s", indexName)

	// 获取记录数
	var count int64
	countSQL := fmt.Sprintf("SELECT COUNT(*) FROM %s", tableName)
	if err := p.db.WithContext(ctx).Raw(countSQL).Scan(&count).Error; err != nil {
		return nil, ErrFmt(err)
	}

	// 获取表大小
	var tableSize string
	sizeSQL := fmt.Sprintf("SELECT pg_size_pretty(pg_total_relation_size('%s'))", tableName)
	if err := p.db.WithContext(ctx).Raw(sizeSQL).Scan(&tableSize).Error; err != nil {
		return nil, ErrFmt(err)
	}

	return map[string]any{
		"count":      count,
		"table_size": tableSize,
	}, nil
}

// vectorToLiteral 将 []float32 转换为 PostgreSQL vector 字面量
func (p *PgVectorStore) vectorToLiteral(v []float32) string {
	literal := "'["
	for i, val := range v {
		if i > 0 {
			literal += ","
		}
		literal += fmt.Sprintf("%f", val)
	}
	literal += "]'"
	return literal
}

// parseVector 解析 PostgreSQL vector 字符串为 []float32
func (p *PgVectorStore) parseVector(s string) []float32 {
	// 去除前后空格和括号
	s = strings.TrimSpace(s)
	s = strings.Trim(s, "[]")

	if s == "" {
		return []float32{}
	}

	parts := strings.Split(s, ",")
	vector := make([]float32, 0, len(parts))
	for _, part := range parts {
		part = strings.TrimSpace(part)
		if val, err := strconv.ParseFloat(part, 32); err == nil {
			vector = append(vector, float32(val))
		}
	}

	return vector
}

// parseKeywords 无损解析 PostgreSQL TEXT[]，兼容旧版无花括号列表；空值或非法数组返回空切片。
func (p *PgVectorStore) parseKeywords(s string) []string {
	s = strings.TrimSpace(s)
	if s == "" {
		return []string{}
	}
	if !strings.HasPrefix(s, "{") {
		s = "{" + s + "}"
	}
	var keywords pq.StringArray
	if err := keywords.Scan(s); err != nil {
		return []string{}
	}
	// 老格式未加引号时沿用空格裁剪；标准引号数组中的空串和首尾空格必须保留。
	if !strings.ContainsAny(s, "\"\\") {
		for i := range keywords {
			keywords[i] = strings.TrimSpace(keywords[i])
		}
	}
	return []string(keywords)
}
