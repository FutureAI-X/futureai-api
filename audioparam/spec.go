// Package audioparam 解析并校验语音合成模型的参数规格（models.param_spec）。
//
// 当前只支持 textarea 与 voice 两种控件。条件、动态值、emit、命名校验器
// 等扩展字段会在解析时被拒绝，避免配置看起来生效、实际运行时被忽略。
package audioparam

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"regexp"
	"strings"
)

const (
	// MaxSpecBytes 单条规格的大小上限。
	MaxSpecBytes = 64 << 10
	// MaxParams 单条规格的参数数量上限。
	MaxParams = 16
	// MaxOptions 单个参数的选项数量上限。
	MaxOptions = 100

	// DefaultCountMode 字符计数的默认口径：按 Unicode code point 计数。
	DefaultCountMode = "codepoint"
)

// ErrSpecMissing 表示模型尚未配置语音合成参数规格。
var ErrSpecMissing = errors.New("audio param spec missing")

// VoiceRef 是请求与规格中共用的音色引用。
//
// Type 为 builtin 时，ID 是模型规格 options 中的内置音色 ID；
// Type 为 custom 时，ID 是平台自定义音色 ID。
type VoiceRef struct {
	Type string `json:"type"`
	ID   string `json:"id"`
}

// Spec 是 models.param_spec 在语音合成模型上的结构。
type Spec struct {
	Version int     `json:"version,omitempty"`
	Params  []Param `json:"params"`
}

// Param 是单个参数的定义。
type Param struct {
	Key      string `json:"key"`
	Path     string `json:"path,omitempty"`
	Widget   string `json:"widget"`
	Label    string `json:"label,omitempty"`
	Hint     string `json:"hint,omitempty"`
	Group    string `json:"group,omitempty"`
	Required bool   `json:"required,omitempty"`

	// ── textarea ──
	MinLength *int   `json:"min_length,omitempty"`
	MaxLength *int   `json:"max_length,omitempty"`
	CountMode string `json:"count_mode,omitempty"`

	// ── voice ──
	// Options 只描述内置音色；自定义音色 ID 不进入 options。
	Options    []string  `json:"options,omitempty"`
	VoiceTypes []string  `json:"voice_types,omitempty"`
	Default    *VoiceRef `json:"default,omitempty"`
}

var (
	keyPattern = regexp.MustCompile(`^[a-z][a-z0-9_]{0,63}$`)

	allowedWidgets = map[string]bool{
		"textarea": true,
		"voice":    true,
	}
	allowedPaths = map[string]bool{
		"text":  true,
		"voice": true,
	}
	allowedVoiceTypes = map[string]bool{
		"builtin": true,
		"custom":  true,
	}
	allowedCountModes = map[string]bool{
		"codepoint":    true,
		"utf16":        true,
		"gbk_bytes":    true,
		"cjk_weighted": true,
	}
	allowedGroups = map[string]bool{
		"basic":     true,
		"reference": true,
		"advanced":  true,
	}
)

// ParseSpec 解析并执行元校验。raw 为空或 null 时返回 ErrSpecMissing。
func ParseSpec(raw string) (*Spec, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || trimmed == "null" {
		return nil, ErrSpecMissing
	}
	if len(trimmed) > MaxSpecBytes {
		return nil, fmt.Errorf("参数规格不能超过 %d 字节", MaxSpecBytes)
	}

	dec := json.NewDecoder(bytes.NewReader([]byte(trimmed)))
	dec.DisallowUnknownFields()

	var spec Spec
	if err := dec.Decode(&spec); err != nil {
		return nil, fmt.Errorf("解析参数规格失败: %w", err)
	}
	if err := dec.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		return nil, errors.New("参数规格只能是单个 JSON 对象")
	}
	if err := spec.validate(); err != nil {
		return nil, err
	}
	return &spec, nil
}

// validate 校验规格本身的不变量，并就地归一化默认值。
func (s *Spec) validate() error {
	if s.Version == 0 {
		s.Version = 1
	}
	if s.Version != 1 {
		return fmt.Errorf("不支持的参数规格版本 %d", s.Version)
	}
	if len(s.Params) == 0 {
		return errors.New("参数规格至少需要一个参数")
	}
	if len(s.Params) > MaxParams {
		return fmt.Errorf("参数规格不能超过 %d 个参数", MaxParams)
	}

	seenKeys := make(map[string]struct{}, len(s.Params))
	seenPaths := make(map[string]struct{}, len(s.Params))
	textCount := 0
	voiceCount := 0

	for i := range s.Params {
		p := &s.Params[i]
		if !keyPattern.MatchString(p.Key) {
			return fmt.Errorf("第 %d 个参数的 key %q 不合法", i+1, p.Key)
		}
		if p.Path == "" {
			p.Path = p.Key
		}
		if !allowedPaths[p.Path] {
			return fmt.Errorf("参数 %s 的 path %q 不受支持", p.Key, p.Path)
		}
		if !allowedWidgets[p.Widget] {
			return fmt.Errorf("参数 %s 的 widget %q 不受支持", p.Key, p.Widget)
		}
		if p.Group != "" && !allowedGroups[p.Group] {
			return fmt.Errorf("参数 %s 的 group %q 不受支持", p.Key, p.Group)
		}
		if _, ok := seenKeys[p.Key]; ok {
			return fmt.Errorf("参数 key %s 重复", p.Key)
		}
		seenKeys[p.Key] = struct{}{}
		if _, ok := seenPaths[p.Path]; ok {
			return fmt.Errorf("参数 path %s 重复", p.Path)
		}
		seenPaths[p.Path] = struct{}{}

		switch p.Widget {
		case "textarea":
			textCount++
			if p.Path != "text" {
				return fmt.Errorf("textarea 的 path 必须是 text")
			}
			if err := validateTextSpec(p); err != nil {
				return err
			}
		case "voice":
			voiceCount++
			if p.Path != "voice" {
				return fmt.Errorf("voice 的 path 必须是 voice")
			}
			if err := validateVoiceSpec(p); err != nil {
				return err
			}
		}
	}

	if textCount != 1 {
		return errors.New("参数规格必须且只能包含一个 text 参数")
	}
	if voiceCount > 1 {
		return errors.New("参数规格最多只能包含一个 voice 参数")
	}
	return nil
}

func validateTextSpec(p *Param) error {
	if p.MaxLength == nil || *p.MaxLength <= 0 {
		return fmt.Errorf("参数 %s 必须设置正数 max_length", p.Key)
	}
	if p.MinLength != nil && *p.MinLength < 0 {
		return fmt.Errorf("参数 %s 的 min_length 不能为负数", p.Key)
	}
	if p.MinLength != nil && *p.MinLength > *p.MaxLength {
		return fmt.Errorf("参数 %s 的 min_length 不能大于 max_length", p.Key)
	}
	if p.CountMode == "" {
		p.CountMode = DefaultCountMode
	}
	if !allowedCountModes[p.CountMode] {
		return fmt.Errorf("参数 %s 的 count_mode 只能是 codepoint / utf16 / gbk_bytes / cjk_weighted", p.Key)
	}
	if len(p.Options) > 0 || len(p.VoiceTypes) > 0 || p.Default != nil {
		return fmt.Errorf("参数 %s 不支持 options / voice_types / default", p.Key)
	}
	return nil
}

func validateVoiceSpec(p *Param) error {
	if p.Required {
		return fmt.Errorf("参数 %s 不能设为必填；省略时使用 default", p.Key)
	}
	if p.MinLength != nil || p.MaxLength != nil || p.CountMode != "" {
		return fmt.Errorf("参数 %s 不支持 min_length / max_length / count_mode", p.Key)
	}
	if len(p.VoiceTypes) == 0 {
		return fmt.Errorf("参数 %s 必须声明 voice_types", p.Key)
	}
	if len(p.VoiceTypes) > 2 {
		return fmt.Errorf("参数 %s 的 voice_types 不能超过 2 个", p.Key)
	}
	seenTypes := make(map[string]struct{}, len(p.VoiceTypes))
	hasBuiltin := false
	for _, t := range p.VoiceTypes {
		if !allowedVoiceTypes[t] {
			return fmt.Errorf("参数 %s 的 voice_types 只能取 builtin / custom", p.Key)
		}
		if _, ok := seenTypes[t]; ok {
			return fmt.Errorf("参数 %s 的 voice_types 重复", p.Key)
		}
		seenTypes[t] = struct{}{}
		if t == "builtin" {
			hasBuiltin = true
		}
	}
	if hasBuiltin {
		if len(p.Options) == 0 {
			return fmt.Errorf("参数 %s 声明 builtin 时必须提供 options", p.Key)
		}
		if len(p.Options) > MaxOptions {
			return fmt.Errorf("参数 %s 的 options 不能超过 %d 个", p.Key, MaxOptions)
		}
		seenOptions := make(map[string]struct{}, len(p.Options))
		for _, opt := range p.Options {
			opt = strings.TrimSpace(opt)
			if opt == "" {
				return fmt.Errorf("参数 %s 的 options 不能包含空值", p.Key)
			}
			if _, ok := seenOptions[opt]; ok {
				return fmt.Errorf("参数 %s 的 options 包含重复值 %s", p.Key, opt)
			}
			seenOptions[opt] = struct{}{}
		}
	} else if len(p.Options) > 0 {
		return fmt.Errorf("参数 %s 未声明 builtin，不能配置 options", p.Key)
	}

	if p.Default != nil {
		ref, err := normalizeVoiceRef(p.Default)
		if err != nil {
			return fmt.Errorf("参数 %s 的默认音色无效: %w", p.Key, err)
		}
		if _, ok := seenTypes[ref.Type]; !ok {
			return fmt.Errorf("参数 %s 的默认音色类型 %s 不在 voice_types 中", p.Key, ref.Type)
		}
		if ref.Type == "builtin" && !containsString(p.Options, ref.ID) {
			return fmt.Errorf("参数 %s 的默认音色 %s 不在 options 中", p.Key, ref.ID)
		}
		p.Default = ref
	}
	return nil
}

func normalizeVoiceRef(ref *VoiceRef) (*VoiceRef, error) {
	if ref == nil {
		return nil, errors.New("音色不能为空")
	}
	typ := strings.ToLower(strings.TrimSpace(ref.Type))
	id := strings.TrimSpace(ref.ID)
	if typ == "" || id == "" {
		return nil, errors.New("音色必须同时包含 type 与 id")
	}
	if !allowedVoiceTypes[typ] {
		return nil, fmt.Errorf("不支持的音色类型 %q", ref.Type)
	}
	return &VoiceRef{Type: typ, ID: id}, nil
}

func containsString(list []string, value string) bool {
	for _, item := range list {
		if item == value {
			return true
		}
	}
	return false
}

// TextParam 返回 text 参数。
func (s *Spec) TextParam() *Param {
	if s == nil {
		return nil
	}
	for i := range s.Params {
		if s.Params[i].Path == "text" {
			return &s.Params[i]
		}
	}
	return nil
}

// VoiceParam 返回 voice 参数；未配置时返回 nil。
func (s *Spec) VoiceParam() *Param {
	if s == nil {
		return nil
	}
	for i := range s.Params {
		if s.Params[i].Path == "voice" {
			return &s.Params[i]
		}
	}
	return nil
}

// CountMode 返回 text 参数的字符计数口径。
func (s *Spec) CountMode() string {
	p := s.TextParam()
	if p == nil || p.CountMode == "" {
		return DefaultCountMode
	}
	return p.CountMode
}

// VoiceOptions 返回内置音色选项的副本。
func (s *Spec) VoiceOptions() []string {
	p := s.VoiceParam()
	if p == nil {
		return nil
	}
	return append([]string(nil), p.Options...)
}
