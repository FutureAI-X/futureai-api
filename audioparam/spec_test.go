package audioparam

import (
	"strings"
	"testing"
)

const validSpec = `{
  "version": 1,
  "params": [
    {"key":"text","widget":"textarea","required":true,"max_length":10000,"count_mode":"cjk_weighted"},
    {"key":"voice","widget":"voice","required":false,"voice_types":["builtin"],
     "options":["stella","tide"],"default":{"type":"builtin","id":"stella"}}
  ]
}`

func TestParseSpecValid(t *testing.T) {
	spec, err := ParseSpec(validSpec)
	if err != nil {
		t.Fatalf("合法规格不应报错: %v", err)
	}
	if spec.Version != 1 {
		t.Errorf("Version = %d, want 1", spec.Version)
	}
	if spec.CountMode() != "cjk_weighted" {
		t.Errorf("CountMode = %q", spec.CountMode())
	}
	if got := spec.VoiceOptions(); len(got) != 2 || got[0] != "stella" || got[1] != "tide" {
		t.Errorf("VoiceOptions = %v", got)
	}
}

func TestParseSpecRejectsInvalid(t *testing.T) {
	cases := []struct {
		name string
		raw  string
		want string
	}{
		{"缺少 text", `{"params":[{"key":"voice","widget":"voice","voice_types":["builtin"],"options":["stella"]}]}`, "text 参数"},
		{"未知字段", `{"params":[{"key":"text","widget":"textarea","max_length":10,"unknown":1}]}`, "unknown"},
		{"voice 没有 options", `{"params":[{"key":"text","widget":"textarea","max_length":10},{"key":"voice","widget":"voice","voice_types":["builtin"]}]}`, "options"},
		{"默认音色不在枚举", `{"params":[{"key":"text","widget":"textarea","max_length":10},{"key":"voice","widget":"voice","voice_types":["builtin"],"options":["stella"],"default":{"type":"builtin","id":"tide"}}]}`, "不在 options"},
		{"非法计数口径", `{"params":[{"key":"text","widget":"textarea","max_length":10,"count_mode":"bogus"}]}`, "count_mode"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := ParseSpec(tc.raw)
			if err == nil {
				t.Fatalf("应当报错")
			}
			if !strings.Contains(err.Error(), tc.want) {
				t.Errorf("err = %q, want contains %q", err.Error(), tc.want)
			}
		})
	}
}

func TestValidateText(t *testing.T) {
	spec, err := ParseSpec(validSpec)
	if err != nil {
		t.Fatal(err)
	}
	if e := spec.ValidateText("你好 world"); e != nil {
		t.Fatalf("合法文本不应报错: %v", e)
	}
	if e := spec.ValidateText("   "); e == nil || e.Code != "PARAM_REQUIRED" {
		t.Fatalf("空白文本应返回 PARAM_REQUIRED, got %+v", e)
	}
	if got := spec.BillableChars("你好abc"); got != 7 {
		t.Errorf("BillableChars = %d, want 7", got)
	}
}

func TestResolveVoice(t *testing.T) {
	spec, err := ParseSpec(validSpec)
	if err != nil {
		t.Fatal(err)
	}

	got, e := spec.ResolveVoice(nil)
	if e != nil {
		t.Fatalf("省略 voice 应使用默认值: %v", e)
	}
	if got == nil || got.Type != "builtin" || got.ID != "stella" {
		t.Fatalf("默认音色 = %+v", got)
	}

	got, e = spec.ResolveVoice(&VoiceRef{Type: "builtin", ID: "tide"})
	if e != nil || got.ID != "tide" {
		t.Fatalf("合法音色解析失败: got=%+v err=%+v", got, e)
	}

	if _, e = spec.ResolveVoice(&VoiceRef{Type: "builtin", ID: "unknown"}); e == nil || e.Code != "PARAM_UNSUPPORTED_VALUE" {
		t.Fatalf("未知内置音色应报错, got %+v", e)
	}
	if _, e = spec.ResolveVoice(&VoiceRef{Type: "custom", ID: "cv_1"}); e == nil || e.Code != "PARAM_UNSUPPORTED_VALUE" {
		t.Fatalf("未声明 custom 时应报错, got %+v", e)
	}
}
