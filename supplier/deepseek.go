package supplier

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"

	"github.com/FutureAI-X/futureai-api/common"
)

// deepSeek DeepSeek 供应商实现（当前承载语音合成）。
//
// DeepSeek 的 TTS 是同步流式接口：一次 POST 直接返回音频流，没有任务 ID。
// 平台任务由控制器在后台读取完整音频后自行完成，不依赖任务查询。
type deepSeek struct {
	cfg Config
}

var (
	_ TTSSupplier           = (*deepSeek)(nil)
	_ TTSCapabilityProvider = (*deepSeek)(nil)
	_ TaskQuerier           = (*deepSeek)(nil)
)

func newDeepSeek(cfg Config) *deepSeek {
	return &deepSeek{cfg: cfg}
}

// TTSCapabilities 声明 DeepSeek 语音合成能力。
func (d *deepSeek) TTSCapabilities() TTSCapabilities {
	return TTSCapabilities{
		Formats:                []string{"wav"},
		VoiceTypes:             []string{"builtin"},
		MaxInputChars:          10000,
		MaxOutputSeconds:       1800,
		SupportsMarkdownFilter: true,
	}
}

type deepSeekTTSRequest struct {
	Text           string `json:"text"`
	VoiceID        string `json:"voice_id,omitempty"`
	Format         string `json:"format,omitempty"`
	FilterMarkdown bool   `json:"filter_markdown"`
}

// ttsURL 返回 DeepSeek TTS 的完整地址。
// 管理端 BaseURL 可能是 https://api.deepseek.com 或带 /v1 的地址。
func (d *deepSeek) ttsURL() string {
	base := strings.TrimRight(strings.TrimSpace(d.cfg.BaseURL), "/")
	if base == "" {
		base = "https://api.deepseek.com"
	}
	if strings.HasSuffix(base, "/v1/tools/tts") || strings.HasSuffix(base, "/tools/tts") {
		return base
	}
	if strings.HasSuffix(base, "/v1") {
		return base + "/tools/tts"
	}
	return base + "/v1/tools/tts"
}

// TTS 调用 DeepSeek 语音合成接口。
func (d *deepSeek) TTS(ctx context.Context, req TTSRequest) TTSResponse {
	failRejected := func(status int, reason, message string) TTSResponse {
		return TTSResponse{
			Code:          "fail",
			FailureKind:   FailureRejected,
			FailureReason: reason,
			HTTPStatus:    status,
			Message:       message,
		}
	}
	failUnknown := func(message string) TTSResponse {
		return TTSResponse{
			Code:          "fail",
			FailureKind:   FailureUnknown,
			FailureReason: FailureReasonServiceUnavailable,
			Message:       message,
		}
	}

	body := deepSeekTTSRequest{
		Text:           req.Input,
		VoiceID:        req.VendorVoiceID,
		Format:         req.Format,
		FilterMarkdown: req.FilterMarkdown,
	}
	bodyBytes, err := json.Marshal(body)
	if err != nil {
		return failRejected(0, FailureReasonInvalidParameter, "请求体序列化失败")
	}

	url := d.ttsURL()
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(bodyBytes))
	if err != nil {
		return failRejected(0, FailureReasonInvalidParameter, "构建请求失败")
	}
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("Authorization", "Bearer "+d.cfg.APIKey)

	common.SysLogf("[DeepSeek] 发起语音合成请求: POST %s", url)
	resp, err := common.LongOutboundHTTPClient().Do(httpReq)
	if err != nil {
		common.SysErrorf("[DeepSeek] 请求发送失败(结果不确定): %v", err)
		return failUnknown(err.Error())
	}

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		defer resp.Body.Close()
		bodyText := readLimitedString(resp.Body, 64<<10)
		common.SysErrorf("[DeepSeek] HTTP 状态异常: %d, 响应: %s", resp.StatusCode, truncateText(bodyText, 500))
		lower := strings.ToLower(bodyText)
		switch {
		case resp.StatusCode == http.StatusBadRequest && (strings.Contains(lower, "content exists risk") ||
			strings.Contains(lower, "content_filter") || strings.Contains(lower, "content policy")):
			return failRejected(resp.StatusCode, FailureReasonContentPolicy, bodyText)
		case resp.StatusCode == http.StatusTooManyRequests:
			return failRejected(resp.StatusCode, FailureReasonServiceUnavailable, bodyText)
		case resp.StatusCode == http.StatusServiceUnavailable:
			return failRejected(resp.StatusCode, FailureReasonServiceUnavailable, bodyText)
		case resp.StatusCode == http.StatusGatewayTimeout:
			return failRejected(resp.StatusCode, FailureReasonGenerationTimeout, bodyText)
		case resp.StatusCode >= 400 && resp.StatusCode < 500:
			return failRejected(resp.StatusCode, FailureReasonInvalidParameter, bodyText)
		case resp.StatusCode >= 500:
			return failRejected(resp.StatusCode, FailureReasonUpstreamFailed, bodyText)
		default:
			return failRejected(resp.StatusCode, FailureReasonUpstreamFailed, bodyText)
		}
	}

	contentType := strings.ToLower(strings.TrimSpace(resp.Header.Get("Content-Type")))
	if !strings.HasPrefix(contentType, "audio/") && !strings.HasPrefix(contentType, "application/octet-stream") {
		defer resp.Body.Close()
		bodyText := readLimitedString(resp.Body, 64<<10)
		common.SysErrorf("[DeepSeek] 成功状态但响应不是音频: content_type=%q, body=%s", contentType, truncateText(bodyText, 500))
		return failRejected(resp.StatusCode, FailureReasonUpstreamFailed,
			"上游返回的不是音频: "+truncateText(bodyText, 500))
	}
	if !strings.HasPrefix(contentType, "audio/") {
		contentType = "audio/wav"
	}

	return TTSResponse{
		Code:        "success",
		Audio:       resp.Body,
		ContentType: contentType,
		HTTPStatus:  resp.StatusCode,
	}
}

// TaskQuery 对 DeepSeek 没有意义：它不提供任务查询接口。
//
// 平台在后台读取音频流，真正完成由 worker 直接写入任务；
// 这里的处理中状态只用于 worker 崩溃后让对账循环保持任务到截止时间，
// 避免把“正在下载”误判成“上游失败”。
func (d *deepSeek) TaskQuery(ctx context.Context, vendorResponse string) TaskQueryResponse {
	return TaskQueryResponse{Status: "processing"}
}

func readLimitedString(r io.Reader, limit int64) string {
	data, _ := io.ReadAll(io.LimitReader(r, limit))
	return strings.TrimSpace(string(data))
}

func truncateText(s string, limit int) string {
	if len(s) <= limit {
		return s
	}
	return s[:limit] + "...[truncated]"
}
