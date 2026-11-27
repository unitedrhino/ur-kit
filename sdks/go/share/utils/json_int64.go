// 文件说明：精确解析数字或十进制字符串形式的 JSON 整数，兼容旧客户端且避免大整数丢精度。
package utils

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strconv"
)

// ParseJSONInt64 将 JSON 数字或十进制字符串解析为 int64，拒绝小数、指数、空值与越界值。
func ParseJSONInt64(raw json.RawMessage) (int64, error) {
	value := bytes.TrimSpace(raw)
	if len(value) == 0 {
		return 0, fmt.Errorf("empty JSON integer")
	}

	if value[0] == '"' {
		var text string
		if err := json.Unmarshal(value, &text); err != nil {
			return 0, fmt.Errorf("decode quoted JSON integer: %w", err)
		}
		if text == "" {
			return 0, fmt.Errorf("empty quoted JSON integer")
		}
		value = []byte(text)
	}

	for i, char := range value {
		if char >= '0' && char <= '9' {
			continue
		}
		if char == '-' && i == 0 && len(value) > 1 {
			continue
		}
		return 0, fmt.Errorf("JSON integer must use base-10 integer notation")
	}

	parsed, err := strconv.ParseInt(string(value), 10, 64)
	if err != nil {
		return 0, fmt.Errorf("parse JSON integer: %w", err)
	}
	return parsed, nil
}

// ParseJSONInt64Slice 解析数字与十进制字符串混合的 JSON 整数数组，保持每项的完整精度。
func ParseJSONInt64Slice(raw json.RawMessage) ([]int64, error) {
	if bytes.Equal(bytes.TrimSpace(raw), []byte("null")) {
		return nil, nil
	}

	var values []json.RawMessage
	if err := json.Unmarshal(raw, &values); err != nil {
		return nil, fmt.Errorf("decode JSON integer array: %w", err)
	}

	parsed := make([]int64, 0, len(values))
	for index, value := range values {
		item, err := ParseJSONInt64(value)
		if err != nil {
			return nil, fmt.Errorf("parse JSON integer array item %d: %w", index, err)
		}
		parsed = append(parsed, item)
	}
	return parsed, nil
}
