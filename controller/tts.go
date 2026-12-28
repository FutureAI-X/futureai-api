package controller

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/FutureAI-X/futureai-api/audioparam"
	"github.com/FutureAI-X/futureai-api/common"
	"github.com/FutureAI-X/futureai-api/filestore"
	"github.com/FutureAI-X/futureai-api/model"
	"github.com/FutureAI-X/futureai-api/supplier"
	"github.com/gin-gonic/gin"
)

// ttsPath 语音合成端点路径，必须与 endpoints 表里的记录一致。
const ttsPath = "/v1/audio/tts"

const (
	// ttsSubmitConfirmWindow 等待上游返回音频响应头的窗口。
	// 长文本在首段音频产出前可能等待较久；给 5 分钟，避免把仍在合成的
	// 任务误判为提交超时而退款。
	ttsSubmitConfirmWindow = 5 * time.Minute
	// ttsResultDeadline 语音合成任务的整体截止时间。
	ttsResultDeadline = 40 * time.Minute
	// ttsMaxAudioBytes 单个合成结果上限。30 分钟 24kHz/16-bit/单声道 WAV 约 86MB。
	ttsMaxAudioBytes int64 = 200 << 20
	// ttsAudioConcurrency 同时进行“读取上游音频 + 落盘上传”的任务数。
	ttsAudioConcurrency = 8
)

var ttsAudioSlots = make(chan struct{}, ttsAudioConcurrency)

// ttsGenerateRequest 语音合成端点的公开请求。
//
// 未知字段由 encoding/json 忽略；format 与 filter_markdown 是固定行为，
// 不进入公开契约。
type ttsGenerateRequest struct {
	Model string               `json:"model"`
	Text  string               `json:"text"`
	Voice *audioparam.VoiceRef `json:"voice,omitempty"`
}

// TTSGenerate POST /v1/audio/tts
func TTSGenerate(c *gin.Context) {
	var req ttsGenerateRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"code": "fail", "message": "请求参数无效"})
		return
	}
	if strings.TrimSpace(req.Model) == "" {
		c.JSON(http.StatusBadRequest, gin.H{"code": "fail", "error_code": "PARAM_REQUIRED", "param": "model", "message": "缺少 model 参数"})
		return
	}

	requestSnapshot := marshalRequestBodyFor("TTS", req)

	endpoint, err := model.GetEndpointByPath(ttsPath)
	if err != nil {
		common.SysErrorf("[TTS] 端点不存在: %v", err)
		c.JSON(http.StatusNotFound, gin.H{"code": "fail", "message": "端点不存在"})
		return
	}

	m, err := model.GetModelByName(req.Model)
	if err != nil {
		common.SysErrorf("[TTS] 模型不存在或已禁用: model=%s, err=%v", req.Model, err)
		c.JSON(http.StatusBadRequest, gin.H{"code": "fail", "message": "模型不存在或已禁用"})
		return
	}
	if m.Type != model.ModelTypeTTS {
		c.JSON(http.StatusBadRequest, gin.H{"code": "fail", "message": "该模型不支持语音合成端点"})
		return
	}

	spec, specErr := audioparam.ParseSpec(string(m.ParamSpec))
	if specErr != nil {
		if errors.Is(specErr, audioparam.ErrSpecMissing) {
			common.SysErrorf("[TTS] 模型未配置参数规格: model=%s", req.Model)
			c.JSON(http.StatusServiceUnavailable, gin.H{
				"code":       "fail",
				"error_code": "PARAM_SPEC_MISSING",
				"message":    "该模型参数配置缺失，暂不可用",
			})
			return
		}
		common.SysErrorf("[TTS] 模型参数规格无效: model=%s, err=%v", req.Model, specErr)
		c.JSON(http.StatusServiceUnavailable, gin.H{
			"code":       "fail",
			"error_code": "PARAM_SPEC_INVALID",
			"message":    "该模型参数配置无效，暂不可用",
		})
		return
	}

	if paramErr := spec.ValidateText(req.Text); paramErr != nil {
		writeAudioParamError(c, paramErr)
		return
	}
	voice, paramErr := spec.ResolveVoice(req.Voice)
	if paramErr != nil {
		writeAudioParamError(c, paramErr)
		return
	}
	// 本期只实现内置音色；custom 的接口位保留，但不允许实际调用。
	// 规格没有 voice 参数时 voice 为 nil，表示使用供应商默认音色。
	voiceID := ""
	if voice != nil {
		if voice.Type != "builtin" {
			writeAudioParamError(c, &audioparam.Error{
				Code:    "PARAM_UNSUPPORTED_VALUE",
				Param:   "voice",
				Message: "自定义音色暂未开放",
			})
			return
		}
		voiceID = voice.ID
	}

	modelEndpoints, err := model.GetModelEndpoints(m.ID)
	if err != nil {
		common.SysErrorf("[TTS] 查询端点关联失败: modelID=%d, err=%v", m.ID, err)
		c.JSON(http.StatusInternalServerError, gin.H{"code": "fail", "message": "查询端点关联失败"})
		return
	}
	supported := false
	for _, me := range modelEndpoints {
		if me.EndpointID == endpoint.ID {
			supported = true
			break
		}
	}
	if !supported {
		common.SysErrorf("[TTS] 模型不支持此端点: model=%s, endpoint=%s", req.Model, endpoint.Path)
		c.JSON(http.StatusBadRequest, gin.H{"code": "fail", "message": "该模型不支持语音合成端点"})
		return
	}

	vendorModels, err := model.GetEnabledVendorModelsByModelID(m.ID)
	if err != nil || len(vendorModels) == 0 {
		common.SysErrorf("[TTS] 无可用供应商: model=%s, err=%v", req.Model, err)
		c.JSON(http.StatusServiceUnavailable, gin.H{"code": "fail", "message": "无可用供应商"})
		return
	}
	vendorModel := vendorModels[0]
	vendor, err := model.GetEnabledVendorByID(vendorModel.VendorID)
	if err != nil {
		common.SysErrorf("[TTS] 供应商不可用: vendorID=%d, err=%v", vendorModel.VendorID, err)
		c.JSON(http.StatusServiceUnavailable, gin.H{"code": "fail", "message": "无可用供应商"})
		return
	}

	apiKey, err := common.DecryptSecret(vendor.APIKey)
	if err != nil {
		common.SysErrorf("[TTS] 供应商密钥解密失败: vendor=%s, err=%v", vendor.Name, err)
		c.JSON(http.StatusInternalServerError, gin.H{"code": "fail", "message": "服务暂时不可用，请稍后再试"})
		return
	}

	userID := c.GetInt("user_id")
	if userID <= 0 {
		common.SysErrorf("[TTS] 缺少有效用户身份: userID=%d", userID)
		c.JSON(http.StatusUnauthorized, gin.H{
			"error": gin.H{"message": "无效的 API Key", "type": "authentication_error"},
		})
		return
	}

	s := supplier.NewTTSSupplier(vendor.Name, supplier.Config{
		BaseURL: vendor.BaseURL,
		APIKey:  apiKey,
	})
	if s == nil {
		common.SysErrorf("[TTS] 不支持的语音合成供应商: %s", vendor.Name)
		c.JSON(http.StatusServiceUnavailable, gin.H{"code": "fail", "message": "不支持的供应商类型"})
		return
	}
	caps := supplier.DefaultTTSCapabilities()
	if cp, ok := s.(supplier.TTSCapabilityProvider); ok {
		caps = cp.TTSCapabilities()
	}
	if len(caps.Formats) > 0 && !containsStringValue(caps.Formats, "wav") {
		common.SysErrorf("[TTS] 供应商不支持 wav: vendor=%s", vendor.Name)
		c.JSON(http.StatusServiceUnavailable, gin.H{"code": "fail", "message": "该供应商不支持 WAV 输出"})
		return
	}
	if voiceID != "" && len(caps.VoiceTypes) > 0 && !containsStringValue(caps.VoiceTypes, "builtin") {
		common.SysErrorf("[TTS] 供应商不支持内置音色: vendor=%s", vendor.Name)
		c.JSON(http.StatusServiceUnavailable, gin.H{"code": "fail", "message": "该供应商不支持内置音色"})
		return
	}
	billableChars := spec.BillableChars(req.Text)
	if caps.MaxInputChars > 0 && billableChars > caps.MaxInputChars {
		writeAudioParamError(c, &audioparam.Error{
			Code:    "PARAM_TOO_LONG",
			Param:   "text",
			Message: fmt.Sprintf("text 不能超过 %d 个计费字符", caps.MaxInputChars),
		})
		return
	}

	billingRule, err := model.GetAudioCreditRuleByModelID(m.ID)
	if err != nil {
		common.SysErrorf("[TTS] 计费规则缺失: model=%s, err=%v", req.Model, err)
		c.JSON(http.StatusServiceUnavailable, gin.H{"code": "fail", "message": "该模型未配置计费规则，暂不可用"})
		return
	}
	billing, err := computeAudioBilling(billingRule, billableChars, spec.CountMode())
	if err != nil {
		common.SysErrorf("[TTS] 计费计算失败: model=%s, err=%v", req.Model, err)
		c.JSON(http.StatusInternalServerError, gin.H{"code": "fail", "message": "计费配置无效，暂不可用"})
		return
	}
	billingJSON, err := json.Marshal(billing.Snapshot)
	if err != nil {
		common.SysErrorf("[TTS] 计费快照序列化失败: model=%s, err=%v", req.Model, err)
		c.JSON(http.StatusInternalServerError, gin.H{"code": "fail", "message": "计费配置无效，暂不可用"})
		return
	}

	idemKey, ok := parseIdempotencyKey(c)
	if !ok {
		c.JSON(http.StatusBadRequest, gin.H{"code": "fail", "message": "Idempotency-Key 过长"})
		return
	}
	if idemKey != nil {
		if existing, err := model.GetTaskByUserAndIdempotencyKey(userID, *idemKey); err == nil {
			common.SysLogf("[TTS] 命中幂等键，复用已有任务: userID=%d, taskID=%s", userID, existing.TaskID)
			c.JSON(http.StatusOK, gin.H{"code": "success", "taskId": existing.TaskID})
			return
		}
	}

	now := time.Now()
	submitDeadline := now.Add(ttsSubmitConfirmWindow)
	deadlineAt := now.Add(ttsResultDeadline)
	task := model.Task{
		TaskID:         model.GenerateTaskID(),
		UserID:         userID,
		VendorID:       vendor.ID,
		ModelID:        m.ID,
		EndpointID:     endpoint.ID,
		Status:         model.StatusProcessing,
		Kind:           model.TaskKindAudio,
		SubmitDeadline: &submitDeadline,
		DeadlineAt:     &deadlineAt,
		// DeepSeek 没有任务查询能力，对账循环不需要在 worker 运行期间轮询；
		// 只让任务在截止时间参与最后一次调度，由整体截止逻辑兜底。
		NextPollAt:     &deadlineAt,
		Credits:        billing.Total,
		PreauthCredits: billing.Total,
		SettledCredits: billing.Total,
		CreditsSettled: true,
		AudioBilling:   model.JSONText(billingJSON),
		RequestBody:    requestSnapshot,
		IdempotencyKey: idemKey,
	}

	if err := model.CreateTaskAndDeduct(&task, billing.Total, ttsBillingRemark(billing.Snapshot)); err != nil {
		if idemKey != nil && model.IsDuplicateKeyError(err) {
			if existing, lookupErr := model.GetTaskByUserAndIdempotencyKey(userID, *idemKey); lookupErr == nil {
				common.SysLogf("[TTS] 幂等键并发冲突，复用已有任务: userID=%d, taskID=%s", userID, existing.TaskID)
				c.JSON(http.StatusOK, gin.H{"code": "success", "taskId": existing.TaskID})
				return
			}
		}
		if errors.Is(err, model.ErrInsufficientCredits) {
			common.SysErrorf("[TTS] 积分不足: userID=%d, amount=%.6f", userID, billing.Total)
			c.JSON(http.StatusPaymentRequired, gin.H{"code": "fail", "message": "积分不足"})
			return
		}
		common.SysErrorf("[TTS] 任务创建失败: %v", err)
		c.JSON(http.StatusInternalServerError, gin.H{"code": "fail", "message": "任务创建失败"})
		return
	}

	internalReq := supplier.TTSRequest{
		Input:          req.Text,
		VendorVoiceID:  voiceID,
		Format:         "wav",
		FilterMarkdown: true,
		VendorModelID:  vendorModel.VendorModelID,
	}
	common.SysLogf("[TTS] 任务创建成功: taskId=%s, vendor=%s, model=%s, voice=%s, chars=%d",
		task.TaskID, vendor.Name, req.Model, voiceID, billableChars)
	go runTTSSubmit(task.TaskID, userID, s, internalReq, ttsResultDeadline)

	c.JSON(http.StatusOK, gin.H{"code": "success", "taskId": task.TaskID})
}

func writeAudioParamError(c *gin.Context, err *audioparam.Error) {
	c.JSON(http.StatusBadRequest, gin.H{
		"code":       "fail",
		"error_code": err.Code,
		"param":      err.Param,
		"message":    err.Message,
	})
}

func containsStringValue(list []string, value string) bool {
	for _, item := range list {
		if item == value {
			return true
		}
	}
	return false
}

func acquireTTSAudioSlot(ctx context.Context) (func(), bool) {
	select {
	case ttsAudioSlots <- struct{}{}:
		return func() { <-ttsAudioSlots }, true
	case <-ctx.Done():
		return nil, false
	}
}

// runTTSSubmit 在后台完成一次同步上游的语音合成。
//
// DeepSeek 没有任务查询接口，因此这里必须完成“调用、读取、落盘、完成”全流程。
// 收到 2xx 响应头后先写 vendor_response，避免对账循环把正在下载的任务
// 当成提交超时并退款。
func runTTSSubmit(taskID string, userID int, s supplier.TTSSupplier, req supplier.TTSRequest, timeout time.Duration) {
	defer recoverTTSSubmit(taskID)

	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()

	release, ok := acquireTTSAudioSlot(ctx)
	if !ok {
		model.FailTask(taskID, "query_timeout", "合成任务排队超时，积分已退回", `{"error":"audio concurrency timeout"}`)
		return
	}
	defer release()

	result := s.TTS(ctx, req)
	if result.Code != "success" {
		code, message := ttsFailureText(result)
		query := ttsFailureQuery(result)
		common.SysErrorf("[TTS] 上游失败: taskId=%s, http=%d, kind=%s, reason=%s, message=%s",
			taskID, result.HTTPStatus, result.FailureKind, result.FailureReason, result.Message)
		if err := model.FailTask(taskID, code, message, query); err != nil {
			common.SysErrorf("[TTS] 任务失败落库失败: taskID=%s, err=%v", taskID, err)
		}
		return
	}
	if result.Audio == nil {
		model.FailTask(taskID, "upstream_failed", "上游未返回音频，积分已退回", `{"error":"empty audio"}`)
		return
	}
	defer result.Audio.Close()

	if err := setVendorResponseWithRetry("TTS", taskID, `{"streaming":true,"content_type":"audio/wav"}`); err != nil {
		common.SysErrorf("[TTS] 记录流式响应标记失败，按失败退款: taskID=%s, err=%v", taskID, err)
		model.FailTask(taskID, "internal_error", "内部错误，积分已退回", `{"error":"vendor response write failed"}`)
		return
	}

	tmp, err := os.CreateTemp("", "futureai-tts-*.wav")
	if err != nil {
		common.SysErrorf("[TTS] 创建临时文件失败: taskID=%s, err=%v", taskID, err)
		model.FailTask(taskID, "internal_error", "内部错误，积分已退回", `{"error":"temp file create failed"}`)
		return
	}
	tmpPath := tmp.Name()
	defer func() {
		tmp.Close()
		os.Remove(tmpPath)
	}()

	written, err := io.Copy(tmp, io.LimitReader(result.Audio, ttsMaxAudioBytes+1))
	if err != nil {
		common.SysErrorf("[TTS] 读取音频流失败: taskID=%s, written=%d, err=%v", taskID, written, err)
		model.FailTask(taskID, "upstream_failed", "音频流中断，积分已退回", `{"error":"audio stream interrupted"}`)
		return
	}
	if written == 0 {
		common.SysErrorf("[TTS] 上游返回空音频: taskID=%s", taskID)
		model.FailTask(taskID, "upstream_failed", "上游未返回音频，积分已退回", `{"error":"empty audio"}`)
		return
	}
	if written > ttsMaxAudioBytes {
		common.SysErrorf("[TTS] 音频超过上限: taskID=%s, bytes=%d, limit=%d", taskID, written, ttsMaxAudioBytes)
		model.FailTask(taskID, "upstream_failed", "音频超过平台上限，积分已退回", `{"error":"audio too large"}`)
		return
	}

	durationMS, err := wavDurationMS(tmp, written)
	if err != nil {
		common.SysErrorf("[TTS] 音频格式无效: taskID=%s, err=%v", taskID, err)
		model.FailTask(taskID, "result_unavailable", "上游返回的音频格式无效，积分已退回", `{"error":"invalid wav"}`)
		return
	}

	file, err := filestore.Default().PersistAudioForUser(ctx, tmp, written, "audio/wav", userID)
	if err != nil {
		common.SysErrorf("[TTS] 音频转存失败: taskID=%s, bytes=%d, err=%v", taskID, written, err)
		model.FailTask(taskID, "internal_error", "音频保存失败，积分已退回", `{"error":"audio persist failed"}`)
		return
	}

	query, _ := json.Marshal(map[string]interface{}{
		"content_type": "audio/wav",
		"duration_ms":  durationMS,
		"size_bytes":   written,
		"format":       "wav",
	})
	if err := model.UpdateTaskCompleted(taskID, string(query), []string{file.FileID}); err != nil {
		common.SysErrorf("[TTS] 更新任务完成状态失败: taskID=%s, err=%v", taskID, err)
		return
	}
	common.SysLogf("[TTS] 任务完成: taskId=%s, fileID=%s, bytes=%d, durationMS=%d", taskID, file.FileID, written, durationMS)
}

func recoverTTSSubmit(taskID string) {
	if r := recover(); r != nil {
		common.SysErrorf("[TTS] 后台任务 panic，按失败退款: taskID=%s, err=%v", taskID, r)
		if err := model.FailTask(taskID, "internal_error", "内部错误，积分已退回", `{"error":"internal panic"}`); err != nil {
			common.SysErrorf("[TTS] 退还积分失败: taskID=%s, err=%v", taskID, err)
		}
	}
}

func ttsFailureText(result supplier.TTSResponse) (string, string) {
	switch result.FailureReason {
	case supplier.FailureReasonContentPolicy:
		return "content_policy_violation", "文本未通过内容审核，积分已退回"
	case supplier.FailureReasonInvalidParameter:
		return "invalid_parameter", "请求参数不受支持，积分已退回"
	case supplier.FailureReasonGenerationTimeout:
		return "generation_timeout", "合成超时，积分已退回，请稍后重试"
	case supplier.FailureReasonServiceUnavailable:
		return "service_unavailable", "上游服务繁忙，积分已退回，请稍后重试"
	default:
		if result.FailureKind == supplier.FailureUnknown {
			return "submit_timeout", "合成结果未确认，积分已退回"
		}
		return "upstream_failed", "上游合成失败，积分已退回"
	}
}

func ttsFailureQuery(result supplier.TTSResponse) string {
	data, err := json.Marshal(map[string]interface{}{
		"http_status": result.HTTPStatus,
		"kind":        result.FailureKind,
		"reason":      result.FailureReason,
		"message":     result.Message,
	})
	if err != nil {
		return ""
	}
	return string(data)
}

// wavDurationMS 解析 WAV 头并计算时长。
//
// DeepSeek 返回 24kHz、16-bit、单声道 WAV；这里按 fmt 里的 byteRate 计算，
// data chunk 长度缺失或不可信时回落到文件剩余字节数。
func wavDurationMS(r io.ReadSeeker, size int64) (int64, error) {
	if size < 12 {
		return 0, errors.New("音频过短")
	}
	if _, err := r.Seek(0, io.SeekStart); err != nil {
		return 0, err
	}
	header := make([]byte, 12)
	if _, err := io.ReadFull(r, header); err != nil {
		return 0, err
	}
	if string(header[0:4]) != "RIFF" || string(header[8:12]) != "WAVE" {
		return 0, errors.New("不是 WAV 文件")
	}

	var byteRate int64
	var dataSize int64 = -1
	var dataOffset int64 = -1
	offset := int64(12)

	for offset+8 <= size {
		if _, err := r.Seek(offset, io.SeekStart); err != nil {
			return 0, err
		}
		chunkHeader := make([]byte, 8)
		if _, err := io.ReadFull(r, chunkHeader); err != nil {
			return 0, err
		}
		id := string(chunkHeader[0:4])
		chunkSize := int64(binary.LittleEndian.Uint32(chunkHeader[4:8]))
		body := offset + 8

		switch id {
		case "fmt ":
			if body+16 <= size {
				fmtChunk := make([]byte, 16)
				if _, err := io.ReadFull(r, fmtChunk); err == nil {
					byteRate = int64(binary.LittleEndian.Uint32(fmtChunk[8:12]))
				}
			}
		case "data":
			dataOffset = body
			dataSize = chunkSize
			if dataSize <= 0 || dataSize > size-body {
				dataSize = size - body
			}
			offset = size
			continue
		}

		if chunkSize < 0 || body+chunkSize > size {
			break
		}
		offset = body + chunkSize + (chunkSize & 1)
	}

	if byteRate <= 0 {
		return 0, errors.New("无法解析 WAV 采样率")
	}
	if dataSize <= 0 {
		if dataOffset < 0 {
			return 0, errors.New("WAV 缺少 data 块")
		}
		dataSize = size - dataOffset
	}
	if dataSize <= 0 {
		return 0, errors.New("WAV 数据为空")
	}
	return dataSize * 1000 / byteRate, nil
}
