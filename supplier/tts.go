package supplier

import (
	"context"
	"io"
	"strings"
)

// TTSRequest 是语音合成供应商适配层使用的平台内部请求。
//
// VendorVoiceID 由控制器按模型规格解析后填入；Format 固定为 wav，
// FilterMarkdown 固定为 true。供应商差异全部在适配器内部消化。
type TTSRequest struct {
	Input          string
	VendorVoiceID  string
	Format         string
	FilterMarkdown bool
	VendorModelID  string
}

// TTSResponse 是语音合成的规范化响应。
//
// 成功时 Audio 是一段流式音频，调用方负责读取并关闭；
// 失败时 Audio 为 nil，FailureKind / FailureReason 说明失败性质。
type TTSResponse struct {
	Code string

	// Audio 仅在 Code == "success" 时非空。
	Audio       io.ReadCloser
	ContentType string

	// FailureKind 取值见 FailureRejected / FailureUnknown。
	FailureKind string
	// FailureReason 是供应商归一化后的失败原因，取值见 FailureReason* 常量。
	FailureReason string
	// HTTPStatus 是上游 HTTP 状态码，0 表示请求未拿到响应。
	HTTPStatus int
	// Message 是上游错误摘要，仅用于日志与任务排查，不直接透给调用方。
	Message string
}

// TTSSupplier 语音合成供应商接口。
type TTSSupplier interface {
	TTS(ctx context.Context, req TTSRequest) TTSResponse
}

// TTSCapabilities 是供应商对语音合成能力的声明。
type TTSCapabilities struct {
	// Formats 支持的输出格式，当前平台只使用 wav。
	Formats []string
	// VoiceTypes 支持的音色来源：builtin / custom。
	VoiceTypes []string
	// MaxInputChars 单次文本上限，0 表示未声明。
	MaxInputChars int
	// MaxOutputSeconds 单次音频时长上限，0 表示未声明。
	MaxOutputSeconds int
	// SupportsMarkdownFilter 是否支持上游 Markdown 过滤。
	SupportsMarkdownFilter bool
}

// DefaultTTSCapabilities 返回未声明能力时的默认值。
func DefaultTTSCapabilities() TTSCapabilities {
	return TTSCapabilities{
		Formats:    []string{"wav"},
		VoiceTypes: []string{"builtin"},
	}
}

// TTSCapabilityProvider 由需要声明能力的语音合成供应商实现。
type TTSCapabilityProvider interface {
	TTSCapabilities() TTSCapabilities
}

// NewTTSSupplier 工厂函数，根据供应商名称返回语音合成供应商实现。
func NewTTSSupplier(vendorName string, cfg Config) TTSSupplier {
	switch strings.ToLower(strings.TrimSpace(vendorName)) {
	case "deepseek":
		return newDeepSeek(cfg)
	default:
		return nil
	}
}
