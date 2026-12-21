package httpx

import (
	"bytes"
	"encoding/json"
	"io"
	"mime"
	"reflect"
	"strings"

	"github.com/gin-gonic/gin"
)

// BindJSON 解析 JSON 请求体并填充 dst（要求 dst 为结构体指针）。
//
// 复刻 Spring/Jackson 的三条行为：
//  1. Content-Type 不是 application/json（或 application/*+json）时不读取请求体，返回 ErrUnsupportedMedia（最终 500 通用错误）。
//  2. 请求体为空、非法 JSON、字段类型无法转换、JSON 不是对象时返回 ErrUnreadableBody（400）。
//  3. 数字、布尔赋给字符串字段时按文本转换（Jackson 的宽松转换，如 {"username":123} → "123"）；
//     未知字段忽略；null 视为未提供。
func BindJSON(c *gin.Context, dst any) error {
	ct := c.GetHeader("Content-Type")
	if ct == "" {
		return ErrUnsupportedMedia
	}
	mt, _, err := mime.ParseMediaType(ct)
	if err != nil {
		return ErrUnsupportedMedia
	}
	if mt != "application/json" && !strings.HasSuffix(mt, "+json") {
		return ErrUnsupportedMedia
	}

	body, err := io.ReadAll(c.Request.Body)
	if err != nil {
		return ErrUnreadableBody
	}
	if len(bytes.TrimSpace(body)) == 0 {
		return ErrUnreadableBody
	}

	// 先确认是单个完整 JSON 值；Jackson 反序列化到对象时遇到 null / 数组 / 标量会失败。
	raw, err := decodeSingleValue(body)
	if err != nil {
		return ErrUnreadableBody
	}
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || trimmed[0] != '{' {
		return ErrUnreadableBody
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(trimmed, &fields); err != nil {
		return ErrUnreadableBody
	}

	v := reflect.ValueOf(dst)
	if v.Kind() != reflect.Pointer || v.IsNil() || v.Elem().Kind() != reflect.Struct {
		return ErrUnreadableBody
	}
	sv := v.Elem()
	st := sv.Type()
	for i := 0; i < st.NumField(); i++ {
		f := st.Field(i)
		fv := sv.Field(i)
		if !f.IsExported() {
			continue
		}
		name := f.Name
		if tag, ok := f.Tag.Lookup("json"); ok {
			tagName := strings.Split(tag, ",")[0]
			if tagName == "-" {
				continue
			}
			if tagName != "" {
				name = tagName
			}
		}
		fieldRaw, ok := fields[name]
		if !ok {
			continue
		}
		if bytes.Equal(bytes.TrimSpace(fieldRaw), []byte("null")) {
			continue
		}
		if err := assignJSON(fieldRaw, fv); err != nil {
			return ErrUnreadableBody
		}
	}
	return nil
}

func decodeSingleValue(body []byte) (json.RawMessage, error) {
	dec := json.NewDecoder(bytes.NewReader(body))
	var raw json.RawMessage
	if err := dec.Decode(&raw); err != nil {
		return nil, err
	}
	var extra json.RawMessage
	if err := dec.Decode(&extra); err != io.EOF {
		if err == nil {
			return nil, ErrUnreadableBody
		}
		return nil, err
	}
	return raw, nil
}

// assignJSON 把单个 JSON 值写入字段。字符串字段接受 JSON 字符串或数字/布尔文本。
func assignJSON(raw json.RawMessage, dst reflect.Value) error {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		return ErrUnreadableBody
	}
	switch dst.Kind() {
	case reflect.String:
		s, err := flexibleString(trimmed)
		if err != nil {
			return err
		}
		dst.SetString(s)
		return nil
	case reflect.Pointer:
		elem := reflect.New(dst.Type().Elem())
		if err := assignJSON(trimmed, elem.Elem()); err != nil {
			return err
		}
		dst.Set(elem)
		return nil
	default:
		return json.Unmarshal(trimmed, dst.Addr().Interface())
	}
}

func flexibleString(raw []byte) (string, error) {
	if len(raw) == 0 {
		return "", ErrUnreadableBody
	}
	switch raw[0] {
	case '"':
		var s string
		if err := json.Unmarshal(raw, &s); err != nil {
			return "", err
		}
		return s, nil
	case '{', '[':
		return "", ErrUnreadableBody
	default:
		// 数字 / true / false：Jackson 会把标量文本转成字符串。
		if !json.Valid(raw) {
			return "", ErrUnreadableBody
		}
		return string(raw), nil
	}
}
