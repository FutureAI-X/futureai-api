package audioparam

import (
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/text/encoding/simplifiedchinese"
	"golang.org/x/text/transform"
)

// Error 是参数校验失败的错误，结构与 imageparam.Error / videoparam.Error 一致，
// 便于客户端统一处理。
type Error struct {
	Code    string
	Param   string
	Message string
}

func (e *Error) Error() string { return e.Message }

func newError(code, param, format string, args ...any) *Error {
	return &Error{Code: code, Param: param, Message: fmt.Sprintf(format, args...)}
}

// ValidateText 按规格校验文本。
func (s *Spec) ValidateText(text string) *Error {
	p := s.TextParam()
	if p == nil {
		return newError("PARAM_SPEC_INVALID", "text", "参数规格缺少 text 参数")
	}
	if strings.TrimSpace(text) == "" {
		return newError("PARAM_REQUIRED", p.Key, "%s 不能为空", displayName(p))
	}
	n := CountChars(text, p.CountMode)
	if p.MinLength != nil && n < *p.MinLength {
		return newError("PARAM_TOO_SHORT", p.Key, "%s 不能少于 %d 个字符", displayName(p), *p.MinLength)
	}
	if p.MaxLength != nil && n > *p.MaxLength {
		return newError("PARAM_TOO_LONG", p.Key, "%s 不能超过 %d 个字符", displayName(p), *p.MaxLength)
	}
	return nil
}

// BillableChars 返回文本在模型计费口径下的字符数。
func (s *Spec) BillableChars(text string) int {
	p := s.TextParam()
	if p == nil {
		return CountChars(text, DefaultCountMode)
	}
	return CountChars(text, p.CountMode)
}

// ResolveVoice 补默认值并校验音色。
//
// 返回的是副本，调用方可以安全修改；校验失败时返回 *Error。
func (s *Spec) ResolveVoice(ref *VoiceRef) (*VoiceRef, *Error) {
	p := s.VoiceParam()
	if p == nil {
		if ref == nil || (strings.TrimSpace(ref.Type) == "" && strings.TrimSpace(ref.ID) == "") {
			return nil, nil
		}
		return nil, newError("PARAM_UNSUPPORTED_VALUE", "voice", "该模型不支持音色选择")
	}

	if ref == nil || (strings.TrimSpace(ref.Type) == "" && strings.TrimSpace(ref.ID) == "") {
		if p.Default == nil {
			return nil, newError("PARAM_REQUIRED", p.Key, "缺少 voice 参数")
		}
		clone := *p.Default
		return &clone, nil
	}
	if strings.TrimSpace(ref.Type) == "" {
		return nil, newError("PARAM_REQUIRED", p.Key, "voice.type 不能为空")
	}
	if strings.TrimSpace(ref.ID) == "" {
		return nil, newError("PARAM_REQUIRED", p.Key, "voice.id 不能为空")
	}

	normalized, err := normalizeVoiceRef(ref)
	if err != nil {
		return nil, newError("PARAM_UNSUPPORTED_VALUE", p.Key, "%v", err)
	}
	if !containsString(p.VoiceTypes, normalized.Type) {
		return nil, newError("PARAM_UNSUPPORTED_VALUE", p.Key, "该模型不支持 %s 音色", normalized.Type)
	}
	if normalized.Type == "builtin" && !containsString(p.Options, normalized.ID) {
		return nil, newError("PARAM_UNSUPPORTED_VALUE", p.Key, "voice.id 不在模型支持的内置音色中")
	}
	return normalized, nil
}

func displayName(p *Param) string {
	if strings.TrimSpace(p.Label) != "" {
		return p.Label
	}
	return p.Key
}

// CountChars 按指定口径统计字符数。
//
//   - codepoint：Unicode code point，汉字/字母/数字/空格均为 1。
//   - utf16：UTF-16 code unit，与 JavaScript String.length 一致（增补平面字符算 2）。
//   - gbk_bytes：GB18030 编码后的字节数。
//   - cjk_weighted：Han=2、其它=1。
func CountChars(s, mode string) int {
	switch mode {
	case "utf16":
		n := 0
		for _, r := range s {
			if r > 0xFFFF {
				n += 2
			} else {
				n++
			}
		}
		return n
	case "gbk_bytes":
		out, _, err := transform.String(simplifiedchinese.GB18030.NewEncoder(), s)
		if err != nil {
			return countCJKWeighted(s)
		}
		return len(out)
	case "cjk_weighted":
		return countCJKWeighted(s)
	default:
		return utf8.RuneCountInString(s)
	}
}

func countCJKWeighted(s string) int {
	n := 0
	for _, r := range s {
		if unicode.Is(unicode.Han, r) {
			n += 2
		} else {
			n++
		}
	}
	return n
}
