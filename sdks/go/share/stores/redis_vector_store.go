package stores

import (
	"context"
	"fmt"
	"math"
	"strconv"
	"strings"

	"github.com/redis/go-redis/v9"
	"github.com/zeromicro/go-zero/core/logx"
)

// RedisVectorStore Redis 向量存储实现
type RedisVectorStore struct {
	client      redis.UniversalClient
	dimension   int
	indexPrefix string
}

// NewRedisVectorStore 创建 Redis 向量存储
func NewRedisVectorStore(client redis.UniversalClient, dimension int, indexPrefix string) *RedisVectorStore {
	return &RedisVectorStore{
		client:      client,
		dimension:   dimension,
		indexPrefix: indexPrefix,
	}
}

// CreateIndex 创建向量索引
func (r *RedisVectorStore) CreateIndex(ctx context.Context, indexName string, dimension int) error {
	fullIndexName := fmt.Sprintf("%s:%s", r.indexPrefix, indexName)

	// 检查索引是否已存在
	_, err := r.client.Do(ctx, "FT.INFO", fullIndexName).Result()
	if err == nil {
		return nil // 索引已存在
	}

	// 创建索引
	keyPrefix := fmt.Sprintf("%s:%s:", r.indexPrefix, indexName)
	args := []interface{}{
		"FT.CREATE", fullIndexName,
		"ON", "HASH",
		"PREFIX", "1", keyPrefix,
		"SCHEMA",
		"content", "TEXT",
		"vector", "VECTOR", "HNSW", "6", "TYPE", "FLOAT32", "DIM", dimension, "DISTANCE_METRIC", "COSINE",
		"keywords", "TAG", "SEPARATOR", ",",
		"importance", "NUMERIC",
		"created_at", "NUMERIC",
	}

	_, err = r.client.Do(ctx, args...).Result()
	if err != nil {
		return ErrFmt(err)
	}

	logx.Infof("Created vector index: %s", fullIndexName)
	return nil
}

// Upsert 插入或更新向量
func (r *RedisVectorStore) Upsert(ctx context.Context, indexName string, doc *VectorDoc) error {
	key := fmt.Sprintf("%s:%s:%s", r.indexPrefix, indexName, doc.ID)

	// 序列化向量
	vectorBytes, err := r.serializeVector(doc.Vector)
	if err != nil {
		return ErrFmt(err)
	}

	// 构建 HSET 参数
	fields := map[string]interface{}{
		"content":    doc.Content,
		"vector":     vectorBytes,
		"keywords":   strings.Join(doc.Keywords, ","),
		"importance": doc.Importance,
		"created_at": doc.CreatedAt,
	}

	err = r.client.HSet(ctx, key, fields).Err()
	if err != nil {
		return ErrFmt(err)
	}

	return nil
}

// Search 向量检索（KNN）
func (r *RedisVectorStore) Search(ctx context.Context, indexName string, query []float32, topK int) ([]*VectorDoc, error) {
	fullIndexName := fmt.Sprintf("%s:%s", r.indexPrefix, indexName)

	// 序列化查询向量
	vectorBytes, err := r.serializeVector(query)
	if err != nil {
		return nil, ErrFmt(err)
	}

	// 构建查询
	searchQuery := fmt.Sprintf("*=>[KNN %d @vector $vec AS score]", topK)
	args := []interface{}{
		"FT.SEARCH", fullIndexName,
		searchQuery,
		"PARAMS", "2", "vec", vectorBytes,
		"SORTBY", "score",
		"DIALECT", "2",
		"LIMIT", "0", topK,
	}

	result, err := r.client.Do(ctx, args...).Result()
	if err != nil {
		return nil, ErrFmt(err)
	}

	// 解析结果
	docs, err := r.parseSearchResult(result)
	if err != nil {
		return nil, ErrFmt(err)
	}

	return docs, nil
}

// BatchUpsert 批量插入
func (r *RedisVectorStore) BatchUpsert(ctx context.Context, indexName string, docs []*VectorDoc) error {
	if len(docs) == 0 {
		return nil
	}

	// 确保索引存在
	if err := r.CreateIndex(ctx, indexName, r.dimension); err != nil {
		return err
	}

	// 批量插入
	pipe := r.client.Pipeline()
	for _, doc := range docs {
		key := fmt.Sprintf("%s:%s:%s", r.indexPrefix, indexName, doc.ID)

		vectorBytes, err := r.serializeVector(doc.Vector)
		if err != nil {
			return ErrFmt(err)
		}

		fields := map[string]interface{}{
			"content":    doc.Content,
			"vector":     vectorBytes,
			"keywords":   strings.Join(doc.Keywords, ","),
			"importance": doc.Importance,
			"created_at": doc.CreatedAt,
		}

		pipe.HSet(ctx, key, fields)
	}

	_, err := pipe.Exec(ctx)
	if err != nil {
		return ErrFmt(err)
	}

	return nil
}

// Delete 删除向量
func (r *RedisVectorStore) Delete(ctx context.Context, indexName string, docID string) error {
	key := fmt.Sprintf("%s:%s:%s", r.indexPrefix, indexName, docID)
	err := r.client.Del(ctx, key).Err()
	if err != nil {
		return ErrFmt(err)
	}
	return nil
}

// SearchWithScore 向量检索（带相似度分数）
// minScore > 0 时在应用层过滤低分结果（RedisSearch KNN 不支持查询层分数过滤）。
func (r *RedisVectorStore) SearchWithScore(ctx context.Context, indexName string, query []float32, topK int, minScore float64) ([]*VectorSearchResult, error) {
	fullIndexName := fmt.Sprintf("%s:%s", r.indexPrefix, indexName)

	vectorBytes, err := r.serializeVector(query)
	if err != nil {
		return nil, ErrFmt(err)
	}

	searchQuery := fmt.Sprintf("*=>[KNN %d @vector $vec AS score]", topK)
	args := []interface{}{
		"FT.SEARCH", fullIndexName,
		searchQuery,
		"PARAMS", "2", "vec", vectorBytes,
		"SORTBY", "score",
		"DIALECT", "2",
		"LIMIT", "0", topK,
		"RETURN", "6", "content", "keywords", "importance", "created_at", "score",
	}

	result, err := r.client.Do(ctx, args...).Result()
	if err != nil {
		return nil, ErrFmt(err)
	}

	results, err := r.parseSearchResultWithScore(result)
	if err != nil {
		return nil, err
	}

	if minScore > 0 {
		filtered := make([]*VectorSearchResult, 0, len(results))
		for _, item := range results {
			if item != nil && item.Score >= minScore {
				filtered = append(filtered, item)
			}
		}
		return filtered, nil
	}
	return results, nil
}

// SearchByKeywords 关键词检索（redis 专用）
func (r *RedisVectorStore) SearchByKeywords(ctx context.Context, indexName string, keywords []string, topK int) ([]*VectorDoc, error) {
	if len(keywords) == 0 {
		return []*VectorDoc{}, nil
	}

	fullIndexName := fmt.Sprintf("%s:%s", r.indexPrefix, indexName)

	// 构建关键词查询
	keywordQuery := strings.Join(keywords, "|")
	searchQuery := fmt.Sprintf("@keywords:{%s}", keywordQuery)

	args := []interface{}{
		"FT.SEARCH", fullIndexName,
		searchQuery,
		"LIMIT", "0", topK,
	}

	result, err := r.client.Do(ctx, args...).Result()
	if err != nil {
		return nil, ErrFmt(err)
	}

	docs, err := r.parseSearchResult(result)
	if err != nil {
		return nil, ErrFmt(err)
	}

	return docs, nil
}

// GetByID 根据 ID 获取
func (r *RedisVectorStore) GetByID(ctx context.Context, indexName string, docID string) (*VectorDoc, error) {
	key := fmt.Sprintf("%s:%s:%s", r.indexPrefix, indexName, docID)

	result, err := r.client.HGetAll(ctx, key).Result()
	if err != nil {
		return nil, ErrFmt(err)
	}

	if len(result) == 0 {
		return nil, nil
	}

	doc := &VectorDoc{
		ID:      docID,
		Content: result["content"],
	}

	if keywords := result["keywords"]; keywords != "" {
		doc.Keywords = strings.Split(keywords, ",")
	}

	if importance := result["importance"]; importance != "" {
		doc.Importance, _ = strconv.ParseFloat(importance, 64)
	}

	if createdAt := result["created_at"]; createdAt != "" {
		doc.CreatedAt, _ = strconv.ParseInt(createdAt, 10, 64)
	}

	return doc, nil
}

// UpdateImportance 更新重要性分数
func (r *RedisVectorStore) UpdateImportance(ctx context.Context, indexName string, docID string, importance float64) error {
	key := fmt.Sprintf("%s:%s:%s", r.indexPrefix, indexName, docID)
	err := r.client.HSet(ctx, key, "importance", importance).Err()
	if err != nil {
		return ErrFmt(err)
	}
	return nil
}

// ListAll 列出所有文档 ID
func (r *RedisVectorStore) ListAll(ctx context.Context, indexName string) ([]string, error) {
	pattern := fmt.Sprintf("%s:%s:*", r.indexPrefix, indexName)

	var keys []string
	iter := r.client.Scan(ctx, 0, pattern, 1000).Iterator()
	for iter.Next(ctx) {
		key := iter.Val()
		docID := r.extractIDFromKey(key)
		keys = append(keys, docID)
	}

	if err := iter.Err(); err != nil {
		return nil, ErrFmt(err)
	}

	return keys, nil
}

// DeleteIndex 删除索引
func (r *RedisVectorStore) DeleteIndex(ctx context.Context, indexName string) error {
	fullIndexName := fmt.Sprintf("%s:%s", r.indexPrefix, indexName)
	_, err := r.client.Do(ctx, "FT.DROPINDEX", fullIndexName, "DD").Result()
	if err != nil {
		return ErrFmt(err)
	}
	return nil
}

// Stats 获取索引统计信息
func (r *RedisVectorStore) Stats(ctx context.Context, indexName string) (map[string]interface{}, error) {
	fullIndexName := fmt.Sprintf("%s:%s", r.indexPrefix, indexName)

	result, err := r.client.Do(ctx, "FT.INFO", fullIndexName).Result()
	if err != nil {
		return nil, ErrFmt(err)
	}

	arr, ok := result.([]interface{})
	if !ok {
		return nil, fmt.Errorf("unexpected result type")
	}

	stats := make(map[string]interface{})
	for i := 0; i < len(arr); i += 2 {
		if i+1 >= len(arr) {
			break
		}
		key, _ := arr[i].(string)
		value := arr[i+1]
		stats[key] = value
	}

	return stats, nil
}

// serializeVector 序列化向量为字节数组
func (r *RedisVectorStore) serializeVector(vector []float32) ([]byte, error) {
	if len(vector) != r.dimension {
		return nil, fmt.Errorf("vector dimension mismatch: expected %d, got %d", r.dimension, len(vector))
	}

	bytes := make([]byte, len(vector)*4)
	for i, v := range vector {
		// 使用标准 IEEE 754 浮点数序列化
		bits := math.Float32bits(v)
		bytes[i*4] = byte(bits)
		bytes[i*4+1] = byte(bits >> 8)
		bytes[i*4+2] = byte(bits >> 16)
		bytes[i*4+3] = byte(bits >> 24)
	}

	return bytes, nil
}

// parseSearchResult 解析搜索结果
func (r *RedisVectorStore) parseSearchResult(result interface{}) ([]*VectorDoc, error) {
	arr, ok := result.([]interface{})
	if !ok || len(arr) < 1 {
		return []*VectorDoc{}, nil
	}

	// 第一个元素是结果数量
	count, _ := arr[0].(int64)
	if count == 0 {
		return []*VectorDoc{}, nil
	}

	docs := make([]*VectorDoc, 0, count)

	// 遍历结果（跳过第一个元素）
	for i := 1; i < len(arr); i += 2 {
		if i+1 >= len(arr) {
			break
		}

		key, _ := arr[i].(string)
		fields, ok := arr[i+1].([]interface{})
		if !ok {
			continue
		}

		doc := &VectorDoc{
			ID: r.extractIDFromKey(key),
		}

		// 解析字段
		for j := 0; j < len(fields); j += 2 {
			if j+1 >= len(fields) {
				break
			}

			fieldName, _ := fields[j].(string)
			fieldValue := fields[j+1]

			switch fieldName {
			case "content":
				doc.Content, _ = fieldValue.(string)
			case "keywords":
				keywords, _ := fieldValue.(string)
				if keywords != "" {
					doc.Keywords = strings.Split(keywords, ",")
				}
			case "importance":
				if s, ok := fieldValue.(string); ok {
					doc.Importance, _ = strconv.ParseFloat(s, 64)
				}
			case "created_at":
				if s, ok := fieldValue.(string); ok {
					doc.CreatedAt, _ = strconv.ParseInt(s, 10, 64)
				}
			}
		}

		docs = append(docs, doc)
	}

	return docs, nil
}

// parseSearchResultWithScore 解析带分数的搜索结果
func (r *RedisVectorStore) parseSearchResultWithScore(result interface{}) ([]*VectorSearchResult, error) {
	arr, ok := result.([]interface{})
	if !ok || len(arr) < 1 {
		return []*VectorSearchResult{}, nil
	}

	count, _ := arr[0].(int64)
	if count == 0 {
		return []*VectorSearchResult{}, nil
	}

	results := make([]*VectorSearchResult, 0, count)

	for i := 1; i < len(arr); i += 2 {
		if i+1 >= len(arr) {
			break
		}

		key, _ := arr[i].(string)
		fields, ok := arr[i+1].([]interface{})
		if !ok {
			continue
		}

		doc := &VectorDoc{
			ID: r.extractIDFromKey(key),
		}

		var score float64

		for j := 0; j < len(fields); j += 2 {
			if j+1 >= len(fields) {
				break
			}

			fieldName, _ := fields[j].(string)
			fieldValue := fields[j+1]

			switch fieldName {
			case "content":
				doc.Content, _ = fieldValue.(string)
			case "keywords":
				keywords, _ := fieldValue.(string)
				if keywords != "" {
					doc.Keywords = strings.Split(keywords, ",")
				}
			case "importance":
				if s, ok := fieldValue.(string); ok {
					doc.Importance, _ = strconv.ParseFloat(s, 64)
				}
			case "created_at":
				if s, ok := fieldValue.(string); ok {
					doc.CreatedAt, _ = strconv.ParseInt(s, 10, 64)
				}
			case "score":
				if s, ok := fieldValue.(string); ok {
					score, _ = strconv.ParseFloat(s, 64)
				}
			}
		}

		results = append(results, &VectorSearchResult{
			Doc:   doc,
			Score: score,
		})
	}

	return results, nil
}

// extractIDFromKey 从 Redis key 中提取文档 ID
func (r *RedisVectorStore) extractIDFromKey(key string) string {
	parts := strings.Split(key, ":")
	if len(parts) >= 3 {
		return parts[2]
	}
	return key
}
