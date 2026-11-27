package utils

import (
	"encoding/json"
	"fmt"
	"reflect"
	"strconv"

	"github.com/bytedance/sonic"
	"github.com/spf13/cast"
)

// sonicNumberDecoder 冻结的 UseNumber 配置:数字解码为 json.Number,与
// 标准库 UseNumber 语义一致(供 Unmarshal 复用避免每次编译配置)。
var sonicNumberDecoder = sonic.Config{UseNumber: true}.Froze()

// Unmarshal JSON 解码(保留 Number 语义)。
// 性能:标准库 Decoder 在设备消息热路径实测约 1.2% CPU,改用 sonic 等价解码。
func Unmarshal(data []byte, v any) error {
	return sonicNumberDecoder.Unmarshal(data, v)
}

func UnmarshalNoErr[inT any](data string) inT {
	var ret inT
	sonic.Unmarshal([]byte(data), &ret)
	return ret
}

func UnmarshalSlices[inT any](datas []string) (ret []*inT, err error) {
	for _, data := range datas {
		var one inT
		err := json.Unmarshal([]byte(data), &one)
		if err != nil {
			return nil, err
		}
		ret = append(ret, &one)
	}
	return
}

func MarshalSlices[inT any](datas []*inT) (ret []string, err error) {
	for _, data := range datas {
		v, err := sonic.Marshal(data)
		if err != nil {
			return nil, err
		}
		ret = append(ret, string(v))
	}
	return
}

func MarshalNoErr(v any) string {
	ret, _ := sonic.Marshal(v)
	return string(ret)
}

// Fmt 将结构以更方便看的方式打印出来
func Fmt(v any) string {
	switch v.(type) {
	case string:
		return v.(string)
	case []byte:
		return string(v.([]byte))
	case error:
		return v.(error).Error()
	case interface{ String() string }:
		return v.(interface{ String() string }).String()
	default:
		val, err := cast.ToStringE(v)
		if err == nil {
			return val
		}
		js, err := sonic.Marshal(v)
		if err != nil {
			return fmt.Sprintf("%#v", v)
		}
		return string(js)
	}
}

// Fmt2 轻量格式化(缓存 key 与日志等高频场景)。
// 性能优化(comqtt-3500 实测热点):原实现 default 分支经 cast.ToStringE——
// 对 struct/map 等缓存 key 的主要类型必然走「构造一条被丢弃的 error」的
// 路径(errorMsg 以 %#v 完整格式化对象),实测占约 2.7% CPU。现改为:
//   - 基础类型与别名(含指针解引用)直接 strconv/原文输出,对齐 cast 语义;
//   - struct/map/slice 直接 sonic.Marshal(与旧路径「cast 失败后 sonic」等价);
//   - nil → ""(与 cast 一致);
//   - sonic 亦失败时的兜底由「误打印 js 字节数组」修正为对 v 的 %v 文本
//     (该分支极罕见,原实现为笔误)。
func Fmt2(v any) string {
	switch t := v.(type) {
	case string:
		return t
	case []byte:
		return string(t)
	case error:
		return t.Error()
	case interface{ String() string }:
		return t.String()
	case nil:
		return ""
	case bool:
		return strconv.FormatBool(t)
	case int:
		return strconv.Itoa(t)
	case int8:
		return strconv.FormatInt(int64(t), 10)
	case int16:
		return strconv.FormatInt(int64(t), 10)
	case int32:
		return strconv.FormatInt(int64(t), 10)
	case int64:
		return strconv.FormatInt(t, 10)
	case uint:
		return strconv.FormatUint(uint64(t), 10)
	case uint8:
		return strconv.FormatUint(uint64(t), 10)
	case uint16:
		return strconv.FormatUint(uint64(t), 10)
	case uint32:
		return strconv.FormatUint(uint64(t), 10)
	case uint64:
		return strconv.FormatUint(t, 10)
	case float32:
		return strconv.FormatFloat(float64(t), 'f', -1, 32)
	case float64:
		return strconv.FormatFloat(t, 'f', -1, 64)
	}
	// 别名类型与指针:对齐 cast 的 resolveAlias/indirect 行为
	rv := reflect.ValueOf(v)
	switch rv.Kind() {
	case reflect.String:
		return rv.String()
	case reflect.Bool:
		return strconv.FormatBool(rv.Bool())
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		return strconv.FormatInt(rv.Int(), 10)
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		return strconv.FormatUint(rv.Uint(), 10)
	case reflect.Float32:
		return strconv.FormatFloat(rv.Float(), 'f', -1, 32)
	case reflect.Float64:
		return strconv.FormatFloat(rv.Float(), 'f', -1, 64)
	case reflect.Pointer, reflect.Interface:
		if rv.IsNil() {
			return ""
		}
		return Fmt2(rv.Elem().Interface())
	}
	js, err := sonic.Marshal(v)
	if err != nil {
		return fmt.Sprintf("%v", v)
	}
	return string(js)
}
