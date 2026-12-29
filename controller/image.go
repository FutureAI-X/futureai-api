package controller

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math/rand"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/FutureAI-X/futureai-api/common"
	"github.com/FutureAI-X/futureai-api/filestore"
	"github.com/FutureAI-X/futureai-api/imageparam"
	"github.com/FutureAI-X/futureai-api/model"
	"github.com/FutureAI-X/futureai-api/storage"
	"github.com/FutureAI-X/futureai-api/supplier"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

// maxIdempotencyKeyLen 幂等键长度上限（与 tasks.idempotency_key 列宽一致）
const maxIdempotencyKeyLen = 128

// ImageGenerate 图像生成端点
// POST /v1/images/generations
func ImageGenerate(c *gin.Context) {
	// 解析请求体。只认标准字段，请求体里的其他字段被 encoding/json 直接忽略，
	// 因此后续流程（计费、快照、供应商调用）都只可能看到标准字段。
	var req supplier.ImageGenerateRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		// 体积超限与格式错误要分开报：前者是调用方该改请求大小，
		// 后者是该改请求内容，混成 400 会让人往错的方向排查。
		if common.IsBodyTooLarge(err) {
			common.SysErrorf("[ImageGenerate] 请求体超过上限: userID=%d", c.GetInt("user_id"))
			c.JSON(http.StatusRequestEntityTooLarge, gin.H{"code": "fail", "message": "请求体过大"})
			return
		}
		common.SysErrorf("[ImageGenerate] 请求体解析失败: %v", err)
		c.JSON(http.StatusBadRequest, gin.H{"code": "fail", "message": "请求体格式错误"})
		return
	}

	modelName := req.Model
	if modelName == "" {
		c.JSON(http.StatusBadRequest, gin.H{"code": "fail", "message": "缺少 model 参数"})
		return
	}

	// 默认值从模型参数规格读取，在查到模型后补齐；快照保留调用方原始请求。
	// 快照必须在把 file_id
	// 解析并覆盖 ImageURLs 之前取好，否则落库的会是带签名的临时地址。
	// 供应商不支持参考图时也会在下面清空字段，因此快照必须在这里取。
	requestSnapshot := marshalRequestBody(req)

	common.SysLogf("[ImageGenerate] 收到请求: model=%s", modelName)

	// 1. 根据端点路径查找端点
	endpoint, err := model.GetEndpointByPath("/v1/images/generations")
	if err != nil {
		common.SysErrorf("[ImageGenerate] 端点不存在: %v", err)
		c.JSON(http.StatusNotFound, gin.H{"code": "fail", "message": "端点不存在"})
		return
	}

	// 2. 根据 model 名称查找模型
	m, err := model.GetModelByName(modelName)
	if err != nil {
		common.SysErrorf("[ImageGenerate] 模型不存在或已禁用: model=%s, err=%v", modelName, err)
		c.JSON(http.StatusBadRequest, gin.H{"code": "fail", "message": "模型不存在或已禁用"})
		return
	}

	if m.Type != model.ModelTypeImage && m.Type != "" {
		c.JSON(http.StatusBadRequest, gin.H{"code": "fail", "message": "该模型不支持图像生成端点"})
		return
	}

	// 2.5 读取模型参数规格。规格缺失或非法直接失败，不回退到旧校验。
	spec, specErr := imageparam.ParseSpec(string(m.ParamSpec))
	if specErr != nil {
		if errors.Is(specErr, imageparam.ErrSpecMissing) {
			common.SysErrorf("[ImageGenerate] 模型未配置参数规格: model=%s", modelName)
			c.JSON(http.StatusServiceUnavailable, gin.H{
				"code":       "fail",
				"error_code": "PARAM_SPEC_MISSING",
				"message":    "该模型参数配置缺失，暂不可用",
			})
			return
		}
		common.SysErrorf("[ImageGenerate] 模型参数规格无效: model=%s, err=%v", modelName, specErr)
		c.JSON(http.StatusServiceUnavailable, gin.H{
			"code":       "fail",
			"error_code": "PARAM_SPEC_INVALID",
			"message":    "该模型参数配置无效，暂不可用",
		})
		return
	}

	// 平台统一使用大写分辨率档位；旧接口对大小写不敏感。
	req.Resolution = strings.ToUpper(strings.TrimSpace(req.Resolution))
	// quality / output_format / complexity / version / speed 的枚举值上游不区分大小写，
	// 平台统一转小写，与 param_spec 中的 options 保持一致。
	req.Quality = strings.ToLower(strings.TrimSpace(req.Quality))
	req.OutputFormat = strings.ToLower(strings.TrimSpace(req.OutputFormat))
	req.Complexity = strings.ToLower(strings.TrimSpace(req.Complexity))
	req.Version = strings.ToLower(strings.TrimSpace(req.Version))
	req.Speed = strings.ToLower(strings.TrimSpace(req.Speed))
	values := imageparam.Values{
		"prompt":        req.Prompt,
		"size":          req.Size,
		"resolution":    req.Resolution,
		"quality":       req.Quality,
		"output_format": req.OutputFormat,
		"complexity":    req.Complexity,
		"version":       req.Version,
		"speed":         req.Speed,
		"image_ids":     req.ImageIDs,
		"image_urls":    req.ImageURLs,
	}
	if paramErr := spec.ApplyDefaults(values); paramErr != nil {
		writeParamError(c, paramErr)
		return
	}
	req.Prompt = stringValue(values["prompt"])
	req.Size = stringValue(values["size"])
	req.Resolution = stringValue(values["resolution"])
	req.Quality = stringValue(values["quality"])
	req.OutputFormat = stringValue(values["output_format"])
	req.Complexity = stringValue(values["complexity"])
	req.Version = stringValue(values["version"])
	req.Speed = stringValue(values["speed"])
	if paramErr := spec.Validate(values); paramErr != nil {
		writeParamError(c, paramErr)
		return
	}
	// 规格没有对应字段时忽略调用方传入的值，避免它进入快照与上游请求。
	// 2.5、gpt-image-2、MOSS 都没有这些字段，客户端误传会被静默丢弃。
	clearUnsupportedImageParams(&req, spec)

	// 3. 验证模型是否支持此端点
	modelEndpoints, err := model.GetModelEndpoints(m.ID)
	if err != nil {
		common.SysErrorf("[ImageGenerate] 查询端点关联失败: modelID=%d, err=%v", m.ID, err)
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
		common.SysErrorf("[ImageGenerate] 模型不支持此端点: model=%s, endpoint=%s", modelName, endpoint.Path)
		c.JSON(http.StatusBadRequest, gin.H{"code": "fail", "message": "该模型不支持图像生成端点"})
		return
	}

	// 4. 查找可用供应商（仅返回「关联启用 且 供应商本身也启用」的项）
	vendorModels, err := model.GetEnabledVendorModelsByModelID(m.ID)
	if err != nil || len(vendorModels) == 0 {
		common.SysErrorf("[ImageGenerate] 无可用供应商: model=%s, err=%v", modelName, err)
		c.JSON(http.StatusServiceUnavailable, gin.H{"code": "fail", "message": "无可用供应商"})
		return
	}

	// 取第一个可用供应商
	vendorModel := vendorModels[0]
	vendor, err := model.GetEnabledVendorByID(vendorModel.VendorID)
	if err != nil {
		common.SysErrorf("[ImageGenerate] 供应商不可用: vendorID=%d, err=%v", vendorModel.VendorID, err)
		c.JSON(http.StatusServiceUnavailable, gin.H{"code": "fail", "message": "无可用供应商"})
		return
	}

	common.SysLogf("[ImageGenerate] 选择供应商: %s (vendorID=%d), 供应商模型ID: %s", vendor.Name, vendor.ID, vendorModel.VendorModelID)

	// 5. 解密 API Key
	apiKey, err := common.DecryptSecret(vendor.APIKey)
	if err != nil {
		// 内部错误仅记日志，不向调用方泄露细节
		common.SysErrorf("[ImageGenerate] 供应商密钥解密失败: vendor=%s, err=%v", vendor.Name, err)
		c.JSON(http.StatusInternalServerError, gin.H{"code": "fail", "message": "服务暂时不可用，请稍后再试"})
		return
	}

	// 6. 确认调用方身份（由 APIAuth 中间件从 API Key 解析）
	userID := c.GetInt("user_id")
	if userID <= 0 {
		common.SysErrorf("[ImageGenerate] 缺少有效用户身份: userID=%d", userID)
		c.JSON(http.StatusUnauthorized, gin.H{
			"error": gin.H{"message": "无效的 API Key", "type": "authentication_error"},
		})
		return
	}

	// 7. 构造供应商客户端并读取能力声明。
	// 提前构造的理由：后台提交、参考图处理、请求校验都需要先知道供应商能力。
	cfg := supplier.Config{
		BaseURL: vendor.BaseURL,
		APIKey:  apiKey,
	}
	s := supplier.NewSupplier(vendor.Name, cfg)
	if s == nil {
		common.SysErrorf("[ImageGenerate] 不支持的供应商类型: %s", vendor.Name)
		// 尚未扣费、未建任务，直接返回即可
		c.JSON(http.StatusInternalServerError, gin.H{"code": "fail", "message": "不支持的供应商类型"})
		return
	}
	caps := supplier.DefaultImageCapabilities()
	if cp, ok := s.(supplier.ImageCapabilityProvider); ok {
		caps = cp.ImageCapabilities()
	}

	// 8. 参考图处理。规格没有 ref_images 或 max_count 为 0 时彻底忽略：
	// 不校验、不解析 file_id、不计参考图费用，也不把字段传给上游。
	refRule := spec.RefImagesRule()
	refsSupported := refRule != nil && refRule.MaxCount > 0
	if !refsSupported {
		if useImageFileIDs(req.ImageIDs) || countRefImages(req.ImageURLs) > 0 {
			common.SysLogf("[ImageGenerate] 模型 %s 不支持参考图，已忽略 image_urls/image_ids: userID=%d",
				modelName, userID)
		}
		req.ImageIDs = nil
		req.ImageURLs = nil
	} else if !caps.SupportsReferenceImages {
		common.SysErrorf("[ImageGenerate] 参数规格支持参考图，但供应商 %s 不支持: model=%s", vendor.Name, modelName)
		c.JSON(http.StatusServiceUnavailable, gin.H{
			"code":       "fail",
			"error_code": "PARAM_SPEC_INVALID",
			"message":    "该模型参数配置无效，暂不可用",
		})
		return
	} else if useImageFileIDs(req.ImageIDs) {
		if err := validateImageFileIDs(req.ImageIDs); err != nil {
			common.SysErrorf("[ImageGenerate] image_ids 校验失败: userID=%d, err=%v", userID, err)
			c.JSON(http.StatusBadRequest, gin.H{"code": "fail", "message": err.Error()})
			return
		}
	}
	useFileIDs := refsSupported && useImageFileIDs(req.ImageIDs)

	// 9. 供应商特有的请求校验。必须在扣费与建任务之前：参数错误不该产生任务行。
	// 供应商模型 ID 要在校验前就位：部分供应商（APIMart Midjourney）按它选择校验分支，
	// 拖到调用上游前才赋值会让校验看到空值，走进错误的模型分支。
	// 该字段 json:"-"，不进入请求快照，提前赋值不影响快照内容。
	req.VendorModelID = vendorModel.VendorModelID
	if validator, ok := s.(supplier.ImageRequestValidator); ok {
		if err := validator.ValidateImageRequest(req); err != nil {
			common.SysErrorf("[ImageGenerate] 请求参数校验失败: model=%s, err=%v", modelName, err)
			c.JSON(http.StatusBadRequest, gin.H{"code": "fail", "message": err.Error()})
			return
		}
	}

	// 10. 计算积分消耗。条件按标准字段匹配：差异化计费规则可能以 model 作为条件，
	// 此处匹配的是调用方传入的模型名，供应商侧模型 ID 不作为计费条件。
	credits, err := resolveCredits(m.ID, m.Type, req, endpoint.Path, refsSupported, s)
	if err != nil {
		common.SysErrorf("[ImageGenerate] 计费规则解析失败: model=%s, err=%v", modelName, err)
		c.JSON(http.StatusServiceUnavailable, gin.H{"code": "fail", "message": "该模型未配置计费规则，暂不可用"})
		return
	}
	if credits.RefImageCount > 0 {
		common.SysLogf("[ImageGenerate] 含参考图附加计费: model=%s, 参考图=%d张, 基础=%.2f, 合计=%.2f",
			modelName, credits.RefImageCount, credits.Base, credits.Total)
	}

	// per_token 的计费快照必须随任务落库：结算按快照计算，管理员在生成期间
	// 改价不应影响已经受理的请求。per_request 任务标记为已结算（不走结算流程）。
	creditsSettled := credits.RuleType != model.CreditRuleTypePerToken
	settledCredits := 0.0
	if creditsSettled {
		settledCredits = credits.Total
	}
	var billingSnapshot model.JSONText
	if credits.RuleType == model.CreditRuleTypePerToken && credits.Snapshot != nil {
		snapshot, err := credits.Snapshot.MarshalJSONText()
		if err != nil {
			common.SysErrorf("[ImageGenerate] 计费快照序列化失败: model=%s, err=%v", modelName, err)
			c.JSON(http.StatusInternalServerError, gin.H{"code": "fail", "message": "计费配置无效，暂不可用"})
			return
		}
		billingSnapshot = snapshot
	}

	// 11. 幂等键。带了这个头的请求在窗口内重复提交只会扣一次费：
	// 上游提交可能耗时较长（普通供应商最长 30s，MOSS 后台生成最长 15min），
	// 而 OpenAI 兼容 SDK 默认会重试，没有这个机制时客户端超时重发就会
	// 重复扣费、重复占用上游额度。
	idemKey, ok := parseIdempotencyKey(c)
	if !ok {
		c.JSON(http.StatusBadRequest, gin.H{"code": "fail", "message": "Idempotency-Key 过长"})
		return
	}
	if idemKey != nil {
		if existing, err := model.GetTaskByUserAndIdempotencyKey(userID, *idemKey); err == nil {
			common.SysLogf("[ImageGenerate] 命中幂等键，复用已有任务: userID=%d, taskID=%s", userID, existing.TaskID)
			c.JSON(http.StatusOK, gin.H{"code": "success", "taskId": existing.TaskID})
			return
		}
	}

	// 12. 解析 image_ids：校验归属/用途/状态/类型/有效期，并生成短期签名 URL。
	//
	// 放在幂等键之后：参考文件过期后客户端重试同一个 Idempotency-Key，
	// 应当返回原任务而不是 410。
	// 放在扣费与建任务之前：文件无效时调用方不该被扣费，也不该留下任务行。
	// 供应商适配层只认 URL，解析结果直接覆盖 ImageURLs；快照已在上面取好。
	if useFileIDs {
		signedURLs, err := resolveImageReferences(c.Request.Context(), userID, req.ImageIDs, refRule)
		if err != nil {
			var paramErr *imageparam.Error
			if errors.As(err, &paramErr) {
				writeParamError(c, paramErr)
				return
			}
			var refErr *imageReferenceError
			if errors.As(err, &refErr) {
				common.SysErrorf("[ImageGenerate] 参考文件校验失败: userID=%d, status=%d, message=%s",
					userID, refErr.status, refErr.message)
				c.JSON(refErr.status, gin.H{"code": "fail", "message": refErr.message})
				return
			}
			common.SysErrorf("[ImageGenerate] 解析参考文件失败: userID=%d, err=%v", userID, err)
			c.JSON(http.StatusServiceUnavailable, gin.H{"code": "fail", "message": "参考文件暂时不可用，请稍后再试"})
			return
		}
		req.ImageURLs = signedURLs
	}

	// 13. 先扣费、后调用上游。
	// 顺序至关重要：若先调用供应商再扣费，零余额用户可以让平台先产生真实成本，
	// 随后扣费失败返回 402，形成「无限免费消耗上游额度」。
	//
	now := time.Now()
	submitDeadline := now.Add(asyncSubmitConfirmWindow)
	deadlineAt := now.Add(imageResultDeadline)
	if caps.BackgroundSubmit {
		// 后台同步生成没有 vendor task_id 之前都算提交阶段；
		// 上游调用本身最长 15 分钟，所以提交和整体截止共用同一窗口。
		submitDeadline = now.Add(backgroundSubmitWindow)
		deadlineAt = now.Add(backgroundSubmitWindow)
	}
	task := model.Task{
		TaskID:          model.GenerateTaskID(),
		UserID:          userID,
		VendorID:        vendor.ID,
		ModelID:         m.ID,
		EndpointID:      endpoint.ID,
		Status:          model.StatusProcessing,
		Kind:            model.TaskKindImage,
		SubmitDeadline:  &submitDeadline,
		DeadlineAt:      &deadlineAt,
		NextPollAt:      &now,
		Credits:         credits.Total,
		PreauthCredits:  credits.Total,
		SettledCredits:  settledCredits,
		CreditsSettled:  creditsSettled,
		BillingSnapshot: billingSnapshot,
		// 落库的是调用方原始请求快照：供应商侧模型 ID 被 json:"-" 排除，
		// 快照在 file_id 解析前取好，保留调用方原始字段而不是签名 URL。
		// 默认值由 param_spec 在运行时补齐，不写回快照。
		RequestBody:    requestSnapshot,
		IdempotencyKey: idemKey,
	}

	if err := model.CreateTaskAndDeduct(&task, credits.Total, credits.Remark()); err != nil {
		// 并发同键：两个请求同时没查到记录、各自去插入，其中一个必然撞唯一索引。
		// 这不是故障，而是幂等机制正在生效——回查已有任务返回即可，
		// 绝不能报错（那会让调用方以为失败而重试，反而制造重复任务）。
		if idemKey != nil && model.IsDuplicateKeyError(err) {
			if existing, lookupErr := model.GetTaskByUserAndIdempotencyKey(userID, *idemKey); lookupErr == nil {
				common.SysLogf("[ImageGenerate] 幂等键并发冲突，复用已有任务: userID=%d, taskID=%s", userID, existing.TaskID)
				c.JSON(http.StatusOK, gin.H{"code": "success", "taskId": existing.TaskID})
				return
			}
		}

		if errors.Is(err, model.ErrInsufficientCredits) {
			common.SysErrorf("[ImageGenerate] 积分不足: userID=%d, amount=%.6f", userID, credits.Total)
			c.JSON(http.StatusPaymentRequired, gin.H{"code": "fail", "message": "积分不足"})
		} else {
			common.SysErrorf("[ImageGenerate] 任务创建失败: %v", err)
			c.JSON(http.StatusInternalServerError, gin.H{"code": "fail", "message": "任务创建失败"})
		}
		return
	}

	// 14. 调用供应商 API。VendorModelID 已在第 9 步校验前赋好并原样传下去：
	// 供应商需要同时知道「调用方请求的是哪个模型」（多个模型可能映射到同一个
	// vendor_model_id，要靠它区分变体）和「该往上游发哪个模型 ID」。
	submitTimeout := supplier.SubmitTimeout
	if caps.SubmitTimeout > 0 {
		submitTimeout = caps.SubmitTimeout
	}

	// 后台提交：handler 立即返回 taskId，长耗时调用交给 goroutine。
	// 这是 MOSS 这类同步接口的唯一可行方式——handler 等 15 分钟会被
	// 网关、服务端 WriteTimeout 和调用方 SDK 任何一层先截断。
	if caps.BackgroundSubmit {
		common.SysLogf("[ImageGenerate] 后台提交任务: taskId=%s, vendor=%s, model=%s, timeout=%s",
			task.TaskID, vendor.Name, modelName, submitTimeout)
		go runBackgroundImageSubmit(task.TaskID, s, req, submitTimeout)
		c.JSON(http.StatusOK, gin.H{"code": "success", "taskId": task.TaskID})
		return
	}

	// 提交用独立带超时的 context，而不是请求的 context：
	// 客户端断开时若直接取消上游调用，我们就再也不知道它有没有建单
	// （task_id 只存在于响应里），会掉进「上游已受理却无从查证」的窗口。
	// 提交最多 30s，让它跑完并把结果落库，状态才是自洽的。
	submitCtx, cancelSubmit := context.WithTimeout(context.Background(), submitTimeout)
	defer cancelSubmit()

	result := s.ImageGenerate(submitCtx, req)

	// 15. 上游明确拒绝受理（4xx、业务失败码、请求没发出去）→ 退款
	if result.Code != "success" && result.FailureKind != supplier.FailureUnknown {
		common.SysErrorf("[ImageGenerate] 供应商明确拒绝: vendor=%s, model=%s, kind=%s",
			vendor.Name, modelName, result.FailureKind)
		if err := model.FailTask(task.TaskID, "vendor_rejected", "上游拒绝受理，积分已退回", `{"error":"vendor rejected"}`); err != nil {
			common.SysErrorf("[ImageGenerate] 退还积分失败: taskID=%s, err=%v", task.TaskID, err)
		}
		c.JSON(http.StatusOK, gin.H{"code": "fail", "message": "供应商调用失败"})
		return
	}

	// 16. 结果不确定（超时、连接中断、响应读不完整）。
	//
	// 任务保持 processing，由 submit_deadline 兜底：超过确认窗口仍没有
	// vendor_response 时，对账循环会置为 failed 并退款。调用方拿到 taskId
	// 后可以继续轮询，最多等一个提交确认窗口。
	if result.FailureKind == supplier.FailureUnknown {
		common.SysErrorf("[ImageGenerate] [SUBMIT_UNKNOWN] 提交结果不确定，进入提交确认窗口: taskID=%s, userID=%d, vendor=%s, model=%s",
			task.TaskID, userID, vendor.Name, modelName)
		c.JSON(http.StatusOK, gin.H{
			"code":    "success",
			"taskId":  task.TaskID,
			"message": "提交结果待确认",
		})
		return
	}

	// 17. 提交成功：记录供应商响应并交给对账循环轮询。
	//
	// 这一步必须在把 taskId 返回给调用方之前成功：vendor_response 是重启后
	// 找回上游任务的唯一线索，写失败而进程随后退出，就再也查不到这个任务了。
	vendorRespJSON, err := json.Marshal(result.Data)
	if err != nil {
		common.SysErrorf("[ImageGenerate] 供应商响应序列化失败: taskID=%s, err=%v", task.TaskID, err)
	}
	if err := setVendorResponseWithRetry("ImageGenerate", task.TaskID, string(vendorRespJSON)); err != nil {
		common.SysErrorf("[ImageGenerate] [SUBMIT_UNKNOWN] 记录供应商响应失败，重启后该任务将无法对账: taskID=%s, err=%v",
			task.TaskID, err)
	}

	common.SysLogf("[ImageGenerate] 任务创建成功: taskId=%s, vendor=%s, model=%s", task.TaskID, vendor.Name, modelName)

	// 18. 立即安排一次轮询；抢不到并发位也无妨——任务保持非终态，
	// 下一轮对账循环会接手。这里**绝不**因为「排不上队」而退款。
	ScheduleTaskPoll(task.TaskID)

	// 19. 返回系统 taskId
	c.JSON(http.StatusOK, gin.H{
		"code":   "success",
		"taskId": task.TaskID,
	})
}

// parseIdempotencyKey 读取 Idempotency-Key 请求头。
// 返回 (nil, true) 表示调用方没带这个头——这是绝大多数请求的情况，不做去重。
func parseIdempotencyKey(c *gin.Context) (*string, bool) {
	raw := strings.TrimSpace(c.GetHeader("Idempotency-Key"))
	if raw == "" {
		return nil, true
	}
	if len(raw) > maxIdempotencyKeyLen {
		return nil, false
	}
	return &raw, true
}

// setVendorResponseWithRetry 记录供应商响应，失败时重试几次。
//
// 值得重试的原因：写失败意味着上游 task_id 只存在于内存里，
// 一旦进程随后退出，这个任务就永远无法对账（上游照常出图计费）。
// 数据库抖动是短暂的，重试能把绝大多数情况救回来。
//
// tag 仅用于日志前缀，区分是哪个端点触发的写入。
func setVendorResponseWithRetry(tag, taskID, vendorResponse string) error {
	var err error
	for attempt := 1; attempt <= 3; attempt++ {
		if err = model.SetTaskVendorResponse(taskID, vendorResponse); err == nil {
			return nil
		}
		common.SysErrorf("[%s] 记录供应商响应失败(第%d次): taskID=%s, err=%v", tag, attempt, taskID, err)
		time.Sleep(time.Duration(attempt) * 200 * time.Millisecond)
	}
	return err
}

// runBackgroundImageSubmit 在后台完成一次同步生图，并推进任务状态。
//
// 与 handler 内的同步提交不同，这里没有 HTTP 响应可返回：
//   - 成功时把结果写入 vendor_response 并交给对账循环转存；
//   - 失败时按产品约定直接退款（call_fail），不再进入 unknown。
//
// 所有模糊失败都打 [MANUAL_RECONCILE]，因为 MOSS 可能实际上已经出图并计费。
func runBackgroundImageSubmit(taskID string, s supplier.Supplier, req supplier.ImageGenerateRequest, timeout time.Duration) {
	defer recoverBackgroundSubmit(taskID)

	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()

	result := s.ImageGenerate(ctx, req)
	if result.Code != "success" {
		errorCode := "vendor_rejected"
		errorMessage := "上游拒绝受理，积分已退回"
		if result.FailureKind == supplier.FailureUnknown {
			errorCode = "submit_timeout"
			errorMessage = "提交结果未确认，积分已退回"
			common.SysErrorf("[ImageGenerate] [MANUAL_RECONCILE] 后台提交结果不确定，按策略退款: taskID=%s", taskID)
		} else {
			common.SysErrorf("[ImageGenerate] 后台提交失败，退款: taskID=%s, kind=%s", taskID, result.FailureKind)
		}
		if err := model.FailTask(taskID, errorCode, errorMessage, `{"error":"vendor rejected"}`); err != nil {
			common.SysErrorf("[ImageGenerate] 退还积分失败: taskID=%s, err=%v", taskID, err)
		}
		return
	}

	vendorRespJSON, err := json.Marshal(result.Data)
	if err != nil {
		// 上游已经出图，不能重试；任务保持 submitting，超时后由对账循环退款。
		common.SysErrorf("[ImageGenerate] [SUBMIT_UNKNOWN] 供应商响应序列化失败: taskID=%s, err=%v", taskID, err)
		return
	}
	if err := setVendorResponseWithRetry("ImageGenerate", taskID, string(vendorRespJSON)); err != nil {
		common.SysErrorf("[ImageGenerate] [SUBMIT_UNKNOWN] 记录供应商响应失败，超时后将退款: taskID=%s, err=%v", taskID, err)
		return
	}

	common.SysLogf("[ImageGenerate] 后台提交成功: taskId=%s", taskID)
	ScheduleTaskPoll(taskID)
}

// recoverBackgroundSubmit 兜住后台 goroutine 里的 panic。
//
// 与轮询 goroutine 一样，gin 的 Recovery 中间件覆盖不到这里；一个后台任务
// 的 panic 不该终止整个进程，更不能让任务永远停在 submitting。
func recoverBackgroundSubmit(taskID string) {
	if r := recover(); r != nil {
		common.SysErrorf("[ImageGenerate] 后台提交 panic，按失败退款: taskID=%s, err=%v", taskID, r)
		if err := model.FailTask(taskID, "internal_error", "内部错误，积分已退回", `{"error":"internal panic"}`); err != nil {
			common.SysErrorf("[ImageGenerate] 退还积分失败: taskID=%s, err=%v", taskID, err)
		}
	}
}

// maxStoredRequestBody 落库的请求体长度上限（字节）。
//
// 定在 1MB 而不是更小的值：调用方基本以 URL 传参考图，正常请求体只有几 KB，
// 这个上限在常规流量下永远不触发，截断只是兜底——万一有人改成 base64 内联，
// tasks 又是留存量最大的表，不封顶会把库撑爆。
const maxStoredRequestBody = 1 << 20

// requestBodyTruncatedMarker 附在截断后的请求体末尾，提示内容不完整
const requestBodyTruncatedMarker = "...[truncated]"

// marshalRequestBody 把图像请求体序列化成可落库的字符串。
func marshalRequestBody(v interface{}) string {
	return marshalRequestBodyFor("ImageGenerate", v)
}

// marshalRequestBodyFor 把请求体序列化成可落库的字符串。
//
// 只用于回溯，因此任何失败都必须降级为「记不下就不记」，绝不能让它影响一次已经扣过费的调用。
// tag 仅用于日志前缀。
func marshalRequestBodyFor(tag string, v interface{}) string {
	data, err := json.Marshal(v)
	if err != nil {
		common.SysErrorf("[%s] 请求体序列化失败，本次不记录: %v", tag, err)
		return ""
	}
	if len(data) <= maxStoredRequestBody {
		return string(data)
	}

	common.SysErrorf("[%s] 请求体 %d 字节超过上限 %d，落库时截断", tag, len(data), maxStoredRequestBody)

	// 直接切字节可能劈开多字节字符，落库后是无效 UTF-8；
	// 这个索引一定在范围内（len(data) > maxStoredRequestBody），回退必然终止。
	cut := maxStoredRequestBody
	for cut > 0 && !utf8.RuneStart(data[cut]) {
		cut--
	}
	return string(data[:cut]) + requestBodyTruncatedMarker
}

// maxRefImagesPerRequest 单次请求计入计费的参考图张数上限。
// 请求体目前没有大小限制，若不封顶，一个上万元素的数组会产生荒谬的扣费
// （并让调用方必然 402）。超出部分不再计费，仅记日志告警。
const maxRefImagesPerRequest = 100

const (
	// imageReferenceSignTTL 给上游的参考图预签名有效期。
	// 文件本身只有 6 小时 TTL，实际有效期还会被剩余时长截断。
	imageReferenceSignTTL = time.Hour
	// imageReferenceMinRemaining 参考文件至少还要保留这么久才允许提交生成。
	imageReferenceMinRemaining = 30 * time.Minute
)

// imageReferenceError 参考文件校验失败，携带对调用方可见的 HTTP 状态码。
type imageReferenceError struct {
	status  int
	message string
}

func (e *imageReferenceError) Error() string { return e.message }

// useImageFileIDs 判断本次请求是否走 file_id 路径。
// 规则：image_ids 非空才生效；空数组或缺省时回退 image_urls。
func useImageFileIDs(ids []string) bool { return len(ids) > 0 }

// validateImageFileIDs 校验 image_ids 的形态。
//
// 必须在计费、幂等查询和任何数据库访问之前调用：参数错误不应产生任务行，
// 也不应让调用方为一次注定失败的请求付钱。
//
// 参考图数量上限属于模型属性，不在这里统一封顶：由供应商侧按 req.Model 的
// 规格（ImageRequestValidator）在扣费前校验，避免某个模型的上限误伤其他模型。
func validateImageFileIDs(ids []string) error {
	for _, id := range ids {
		id = strings.TrimSpace(id)
		if id == "" {
			return errors.New("image_ids 中存在空的 file_id")
		}
		if strings.Contains(id, "://") {
			return errors.New("image_ids 只接受平台 file_id，不接受 URL")
		}
		if !strings.HasPrefix(id, "file_") {
			return fmt.Errorf("image_ids 中存在无效的 file_id: %s", id)
		}
		if len(id) > model.MaxFileIDLen {
			return errors.New("image_ids 中的 file_id 过长")
		}
	}
	return nil
}

// dedupeImageFileIDs 去重并保持首次出现顺序；空串在 validate 阶段已被拒绝。
func dedupeImageFileIDs(ids []string) []string {
	if len(ids) == 0 {
		return nil
	}
	seen := make(map[string]struct{}, len(ids))
	out := make([]string, 0, len(ids))
	for _, id := range ids {
		id = strings.TrimSpace(id)
		if id == "" {
			continue
		}
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		out = append(out, id)
	}
	return out
}

// writeParamError 输出统一的参数错误响应。
func writeParamError(c *gin.Context, err *imageparam.Error) {
	c.JSON(http.StatusBadRequest, gin.H{
		"code":       "fail",
		"error_code": err.Code,
		"param":      err.Param,
		"message":    err.Message,
	})
}

// stringValue 把参数值转成字符串；非字符串按空串处理。
func stringValue(v any) string {
	if s, ok := v.(string); ok {
		return s
	}
	return ""
}

// clearUnsupportedImageParams 清空模型规格没有声明的可选字段。
//
// 平台请求结构体包含所有模型的并集字段，但某个模型是否真正接受取决于它的
// param_spec。规格里没有的字段必须在这里清掉，否则会进入请求快照和上游请求，
// 让调用方误以为配置生效。
func clearUnsupportedImageParams(req *supplier.ImageGenerateRequest, spec *imageparam.Spec) {
	fields := []struct {
		path string
		dest *string
	}{
		{"resolution", &req.Resolution},
		{"quality", &req.Quality},
		{"output_format", &req.OutputFormat},
		{"complexity", &req.Complexity},
		{"version", &req.Version},
		{"speed", &req.Speed},
	}
	for _, field := range fields {
		if !spec.HasPath(field.path) {
			*field.dest = ""
		}
	}
}

// countRefImageIDs 统计 file_id 参考图张数（去重后）。
// 超限请求在 validateImageFileIDs 阶段已返回 400，这里不需要封顶。
func countRefImageIDs(ids []string) int {
	return len(dedupeImageFileIDs(ids))
}

// effectiveRefImageCount 返回本次请求实际生效的参考图张数。
// file_id 字段非空时只数 file_id（URL 被忽略），否则沿用 URL 去重计数。
// 计费口径必须与实际发往上游的字段完全一致，否则会出现「传了但没算」或「算了但没传」。
func effectiveRefImageCount(req supplier.ImageGenerateRequest) int {
	if useImageFileIDs(req.ImageIDs) {
		return countRefImageIDs(req.ImageIDs)
	}
	return countRefImages(req.ImageURLs)
}

// resolveImageReferences 把 image_ids 解析成上游可直接抓取的短期签名 URL。
//
// 允许 purpose=reference（上传的参考图）和 purpose=result（用户自己的生成结果），
// 但必须属于当前用户、已完成处理、未过期，且媒体类型为图片。
// HEIC/HEIF 暂不支持：上游是否兼容未确认，提前拒绝避免扣费后才失败。
func resolveImageReferences(ctx context.Context, userID int, ids []string, rule *imageparam.RefImagesRule) ([]string, error) {
	now := time.Now()
	ids = dedupeImageFileIDs(ids)
	urls := make([]string, 0, len(ids))
	refFiles := make([]imageparam.RefFile, 0, len(ids))

	for _, id := range ids {
		file, err := model.GetFileByFileID(id)
		if err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return nil, &imageReferenceError{http.StatusNotFound, "参考文件不存在或无权使用"}
			}
			return nil, fmt.Errorf("查询参考文件 %s 失败: %w", id, err)
		}

		if file.UserID != userID ||
			(file.Purpose != model.FilePurposeReference && file.Purpose != model.FilePurposeResult) {
			return nil, &imageReferenceError{http.StatusNotFound, "参考文件不存在或无权使用"}
		}
		if file.Status != model.FileStatusReady {
			return nil, &imageReferenceError{http.StatusConflict, "参考文件尚未完成处理"}
		}
		if file.MediaType != model.FileMediaTypeImage {
			return nil, &imageReferenceError{http.StatusBadRequest, "image_ids 中存在类型不匹配的参考文件"}
		}
		switch strings.ToLower(strings.TrimSpace(file.ContentType)) {
		case "image/heic", "image/heif":
			return nil, &imageReferenceError{http.StatusBadRequest,
				"暂不支持 HEIC/HEIF 参考图，请转换为 JPG/PNG/WEBP 后重新上传"}
		}
		if strings.TrimSpace(file.FileKey) == "" {
			return nil, &imageReferenceError{http.StatusServiceUnavailable, "参考文件存储信息不完整"}
		}

		ttl := imageReferenceSignTTL
		if file.ExpiresAt != nil && !file.ExpiresAt.IsZero() {
			remaining := file.ExpiresAt.Sub(now)
			if remaining < imageReferenceMinRemaining {
				return nil, &imageReferenceError{http.StatusGone, "参考文件已过期或即将过期，请重新上传"}
			}
			if remaining < ttl {
				// 留 1 分钟余量，避免签名地址比对象存活更久。
				ttl = remaining - time.Minute
			}
		}
		if ttl <= 0 {
			return nil, &imageReferenceError{http.StatusGone, "参考文件即将过期，请重新上传"}
		}

		store, err := storage.MediaFrom(file.ServiceType, file.ServiceAddress)
		if err != nil {
			common.SysErrorf("[ImageGenerate] 参考文件存储不可用: fileID=%s, err=%v", id, err)
			return nil, &imageReferenceError{http.StatusServiceUnavailable, "参考文件存储暂不可用"}
		}
		signed, err := store.PresignGet(ctx, file.FileKey, ttl)
		if err != nil {
			common.SysErrorf("[ImageGenerate] 参考文件签名失败: fileID=%s, err=%v", id, err)
			return nil, &imageReferenceError{http.StatusServiceUnavailable, "参考文件存储暂不可用"}
		}
		urls = append(urls, signed)
		refFiles = append(refFiles, imageparam.RefFile{
			ID:          id,
			Bytes:       file.Bytes,
			ContentType: file.ContentType,
		})
	}

	if err := imageparam.ValidateRefFiles(rule, refFiles); err != nil {
		return nil, err
	}
	return urls, nil
}

// refImageEndpoints 支持参考图附加计费的端点白名单。
// 刻意用白名单而非「非对话端点」的反向判断：将来若有多模态对话端点复用
// resolveCredits，其请求体同样会带 images / image_urls 这类字段，白名单能防止误加价。
var refImageEndpoints = map[string]bool{
	"/v1/images/generations": true,
	"/v1/images/edits":       true,
}

// isRefImageEndpoint 判断端点是否支持参考图附加计费。
// 新增图片类端点时记得在上面的白名单里登记。
func isRefImageEndpoint(path string) bool {
	return refImageEndpoints[path]
}

// isRefImageModel 判断模型是否属于会为参考图计费的类型。
//
// 空类型也算图像模型：该列有 not null 约束但可存空串，若被直接 SQL 改成空串，
// 按「是图像模型」处理是 fail-closed 的方向——宁可多扣，不漏扣。
func isRefImageModel(t model.ModelType) bool {
	return t == model.ModelTypeImage || t == ""
}

// creditResolution 一次请求的计费结果
type creditResolution struct {
	// Total 本次应扣的总积分；per_token 下为预扣金额
	Total float64

	// Base 其中的基础部分（基础积分或命中的参数组合积分），不含参考图
	Base float64

	// RefImageCount 计入的参考图张数
	RefImageCount int

	// RuleType 本次命中的计费类型；per_token 时 Snapshot 非空
	RuleType model.CreditRuleType

	// Snapshot per_token 的计费快照，结算时按它计算，避免中途改价
	Snapshot *model.TokenBillingSnapshot
}

// Remark 生成扣费备注。CreditLog.Remark 是 varchar(255)，超长在 Postgres 上是
// 硬报错而非截断，所以格式固定且短；张数已封顶 100，长度可控。
//
// 基础积分按最短形式输出（1 → "1"，0.001 → "0.001"）：位数写死会与实际扣费对不上，
// 而这是给人看的审计备注，写了多少就该扣了多少。
func (r creditResolution) Remark() string {
	if r.RuleType == model.CreditRuleTypePerToken {
		return "图像生成任务(Token预扣)"
	}
	if r.RefImageCount <= 0 {
		return "图像生成任务"
	}
	return fmt.Sprintf("图像生成任务(基础%s+参考图%d张)", formatCredits(r.Base), r.RefImageCount)
}

// formatCredits 以最短形式输出积分值（去掉末尾的 0）。
// 输入已由 model.RoundCredits 收敛到业务精度，因此不会打出浮点噪声。
func formatCredits(v float64) string {
	return strconv.FormatFloat(v, 'f', -1, 64)
}

// resolveCredits 按模型的计费规则计算本次请求应扣积分。
// 未配置规则时返回错误（fail-closed）：否则模型漏配规则会变成对所有人免费，
// 而这是运维上极易发生、且不会被察觉的资损。如需免费模型，请显式配置一条 0 积分的规则。
//
// 计费公式：基础积分（或命中的参数组合积分）+ 参考图张数 × 每张参考图积分。
// 参考图部分是叠加而非取代，且需要同时满足两个条件：模型类型是图像生成、
// 且 endpointPath 命中图片端点白名单。
//
// creditParamValuesEqual 比较计费条件值。
//
// size / resolution 大小写不敏感：平台对外统一使用大写分辨率（1K / 2K / 4K），
// 但历史规则可能配置成小写。若按原样比较，升级后这些规则会静默失效、退回基础积分。
func creditParamValuesEqual(name, actual, expected string) bool {
	switch name {
	case "size", "resolution":
		return strings.EqualFold(actual, expected)
	default:
		return actual == expected
	}
}

// 计费口径只认标准字段：调用方发的非标准字段进不了 req，因此既不会命中条件，
// 也不会被算成参考图——价格永远对得上实际发往上游的请求。
func resolveCredits(modelID int, modelType model.ModelType, req supplier.ImageGenerateRequest, endpointPath string, refImagesSupported bool, s supplier.Supplier) (creditResolution, error) {
	creditRule, err := model.GetCreditRuleByModelID(modelID)
	if err != nil || creditRule == nil {
		return creditResolution{}, errors.New("模型未配置计费规则")
	}

	// per_token：提交时先按保守估算预扣，完成后按实际 usage 结算。
	// 该模式忽略参数组合与参考图单价：文本/图片输入/图片输出三段 token
	// 已经覆盖了参考图成本，再按张加价会重复收费。
	if creditRule.RuleType == model.CreditRuleTypePerToken {
		cfg, err := model.ParseTokenBillingConfig(creditRule.TokenConfig)
		if err != nil {
			return creditResolution{}, err
		}
		usage := estimateTokenUsage(s, req, cfg)
		snapshot := model.TokenBillingSnapshot{
			InputTextCreditsPerMTok:   creditRule.InputTextCreditsPerMTok,
			ImageInputCreditsPerMTok:  creditRule.ImageInputCreditsPerMTok,
			ImageOutputCreditsPerMTok: creditRule.ImageOutputCreditsPerMTok,
			EstimatedUsage:            usage,
		}
		estimated := snapshot.CreditsFor(usage)
		preauth := model.RoundCredits(estimated * cfg.PreauthMargin)
		if preauth < estimated {
			preauth = estimated
		}
		snapshot.PreauthCredits = preauth
		common.SysLogf("[TokenPreauth] modelID=%d size=%q text=%d img_in=%d img_out=%d margin=%.2f estimated=%.3f preauth=%.3f",
			modelID, req.Size, usage.TextInputTokens, usage.ImageInputTokens, usage.ImageOutputTokens,
			cfg.PreauthMargin, estimated, preauth)
		return creditResolution{
			Total:    preauth,
			RuleType: model.CreditRuleTypePerToken,
			Snapshot: &snapshot,
		}, nil
	}

	creditsAmount := creditRule.BaseCredits

	// 参数组合差异化定价：某组合的所有条件都命中时使用该组合的积分。
	// 注意条件只支持字符串值的标准字段，数组值（如参考图）永远匹配不上。
	params := req.CreditParams()
	for _, item := range creditRule.Items {
		matched := len(item.Conditions) > 0
		for _, cond := range item.Conditions {
			if !creditParamValuesEqual(cond.ParamPath, params[cond.ParamPath], cond.ParamValue) {
				matched = false
				break
			}
		}
		if matched {
			creditsAmount = item.Credits
			break
		}
	}

	baseAmount := creditsAmount

	// 参考图附加计费。必须放在下面的负数守卫之前——否则一条被改成负数的单价
	// 会绕过校验，变成反向给用户送积分。
	//
	// 闸门是「类型」与「端点」两者的与：只有图像模型 + 图片端点才加价。
	// 保留端点条件不是冗余——它是纯放松的反面：若只按类型判定，一个配了参考图
	// 计费、类型却是 text 的模型会静默不加价（没有报错、没有日志，只是扣得少），
	// 而端点白名单同时挡住了「将来多模态对话端点复用本函数被误加价」。
	refImageCount := 0
	if creditRule.RefImageCredits > 0 && isRefImageModel(modelType) {
		if !refImagesSupported {
			// 供应商不支持参考图时，控制器已经把参考图字段清空；这里再显式跳过，
			// 避免「收了参考图的钱却静默忽略」。配了单价却收不到钱属于误配，必须可见。
			common.SysErrorf("[resolveCredits] 供应商不支持参考图，本次跳过参考图计费: modelID=%d, 每张=%.2f",
				modelID, creditRule.RefImageCredits)
		} else if isRefImageEndpoint(endpointPath) {
			// 只数本次实际生效的字段：image_ids 非空时 URL 被忽略，
			// 不能把调用方额外塞进来的 URL 也算成钱。
			refImageCount = effectiveRefImageCount(req)
			creditsAmount += float64(refImageCount) * creditRule.RefImageCredits
		} else {
			// 配了参考图计费却收不到钱：这是误配，必须可见
			common.SysErrorf("[resolveCredits] 模型类型为图像生成且已配置参考图计费，但端点 %s 不在白名单内，本次未计费: modelID=%d, 每张=%.2f",
				endpointPath, modelID, creditRule.RefImageCredits)
		}
	}

	if creditsAmount < 0 {
		return creditResolution{}, errors.New("计费规则中的积分为负数")
	}

	// 收敛到业务精度：0.001*3 这类累加会产出 0.0030000000000000005。
	// 不收敛的话内存值与落库值不一致，对账时会被当成差异。
	return creditResolution{
		Total:         model.RoundCredits(creditsAmount),
		Base:          model.RoundCredits(baseAmount),
		RefImageCount: refImageCount,
		RuleType:      model.CreditRuleTypePerRequest,
	}, nil
}

// estimateTokenUsage 生成提交时的预扣估算。
//
// 优先用供应商自己的估算实现（它最清楚是否走编辑接口、Prompt 是否增强），
// 没有实现时回落到规则里的通用估算参数。预扣必须偏保守：实际 usage 高于
// 估算时结算会把余额补扣，甚至扣成负数。
func estimateTokenUsage(s supplier.Supplier, req supplier.ImageGenerateRequest, cfg model.TokenBillingConfig) model.BillingUsage {
	if estimator, ok := s.(supplier.TokenUsageEstimator); ok {
		u := estimator.EstimateImageUsage(req)
		return model.BillingUsage{
			TextInputTokens:   u.TextInputTokens,
			ImageInputTokens:  u.ImageInputTokens,
			ImageOutputTokens: u.ImageOutputTokens,
		}
	}

	refCount := req.ReferenceCount()
	return model.BillingUsage{
		TextInputTokens:   cfg.TextTokensFor(req.Prompt, refCount > 0),
		ImageInputTokens:  refCount * cfg.RefImageTokens,
		ImageOutputTokens: cfg.OutputTokensFor(req.Size, req.Resolution),
	}
}

// countRefImages 统计参考图张数。
//
// 按「去重后的 URL」计数：同一张图在数组里出现多次只算一张，
// 否则调用方复制一遍 URL 就会被多扣一次。
// 类型由标准结构体保证是 []string，不再需要按取值形态分支判断。
func countRefImages(imageURLs []string) int {
	seen := make(map[string]bool, len(imageURLs))
	for _, u := range imageURLs {
		// 空串是「占位但没填」，不算一张图
		if u != "" {
			seen[u] = true
		}
	}

	if len(seen) > maxRefImagesPerRequest {
		common.SysErrorf("[countRefImages] 参考图张数 %d 超过上限 %d，超出部分不计费", len(seen), maxRefImagesPerRequest)
		return maxRefImagesPerRequest
	}
	return len(seen)
}

// taskErrorPayload 生成任务失败时对外返回的 error 对象。
func taskErrorPayload(task *model.Task) gin.H {
	code := strings.TrimSpace(task.ErrorCode)
	message := strings.TrimSpace(task.ErrorMessage)
	if code == "" {
		code = "task_failed"
	}
	if message == "" {
		message = "任务失败，积分已退回"
	}
	return gin.H{"code": code, "message": message}
}

// GetTask 查询任务状态
// GET /v1/tasks/:task_id
func GetTask(c *gin.Context) {
	taskID := c.Param("task_id")
	if taskID == "" {
		c.JSON(http.StatusBadRequest, gin.H{"taskId": "", "status": "fail", "message": "缺少 task_id"})
		return
	}

	task, err := model.GetTaskByTaskID(taskID)
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{"taskId": taskID, "status": "fail", "message": "任务不存在"})
		return
	}

	// 校验任务归属：仅允许查询本人的任务。
	// 刻意不保留 userID > 0 的「跳过校验」分支——历史数据中存在 user_id=0 的任务，
	// 一旦放行，任何持有 API Key 的人都能读取这些任务。
	userID := c.GetInt("user_id")
	if userID <= 0 {
		c.JSON(http.StatusUnauthorized, gin.H{
			"error": gin.H{"message": "无效的 API Key", "type": "authentication_error"},
		})
		return
	}
	if task.UserID != userID {
		c.JSON(http.StatusForbidden, gin.H{"taskId": taskID, "status": "fail", "message": "无权查看此任务"})
		return
	}

	kind := taskKind(task)

	// processing：结果区不返回任何数据，但下发轮询提示。
	if task.Status == model.StatusProcessing {
		payload := gin.H{
			"taskId":        task.TaskID,
			"status":        model.StatusProcessing,
			"kind":          kind,
			"data":          nil,
			"error":         nil,
			"poll_after_ms": taskPollAfterMS(task),
		}
		if task.DeadlineAt != nil {
			payload["deadline_at"] = task.DeadlineAt.UTC().Format(time.RFC3339)
		}
		if task.Progress > 0 {
			payload["progress"] = task.Progress
		}
		c.JSON(http.StatusOK, payload)
		return
	}

	// failed：错误原因放顶层 error，data 固定为 null。
	if task.Status == model.StatusFailed {
		c.JSON(http.StatusOK, gin.H{
			"taskId": task.TaskID,
			"status": model.StatusFailed,
			"kind":   kind,
			"data":   nil,
			"error":  taskErrorPayload(task),
		})
		return
	}

	// 未迁移的旧状态按 processing 返回，避免把未知状态当成终态。
	if task.Status != model.StatusCompleted {
		c.JSON(http.StatusOK, gin.H{
			"taskId":        task.TaskID,
			"status":        model.StatusProcessing,
			"kind":          kind,
			"data":          nil,
			"error":         nil,
			"poll_after_ms": taskPollAfterMS(task),
		})
		return
	}

	if isVideoTask(task) {
		// 视频结果优先返回平台对象存储的签名地址；未转存（或转存失败但
		// 供应商不要求强制转存）时回落到上游地址。
		data := videoTaskDataMap(task.QueryResponse)
		if data == nil {
			data = map[string]interface{}{}
		}
		if task.FileID != "" {
			if signedURL, expiresAt, ok := signedResultFileURL(c.Request.Context(), task.FileID); ok {
				data = applyResultFileURL(data, signedURL, expiresAt)
			} else {
				data = applyPublicFileURL(data, task.FileID)
			}
		}
		var payload interface{}
		if len(data) > 0 {
			payload = data
		}
		c.JSON(http.StatusOK, gin.H{
			"taskId":  task.TaskID,
			"status":  model.StatusCompleted,
			"kind":    kind,
			"file_id": task.FileID,
			"data":    payload,
			"error":   nil,
		})
		return
	}

	// 解析 query_response 作为 data
	var data map[string]interface{}
	if task.QueryResponse != "" {
		json.Unmarshal([]byte(task.QueryResponse), &data)
	}

	// 优先返回存储桶签名地址，客户端直连对象存储下载；
	// 签名失败或记录不支持时回落到应用代理地址，保证旧行为仍可用。
	fileIDs := task.ResultFileIDList()
	if len(fileIDs) > 1 {
		data = applyResultFileURLs(c.Request.Context(), data, fileIDs)
	} else if signedURL, expiresAt, ok := signedResultFileURL(c.Request.Context(), task.FileID); ok {
		data = applyResultFileURL(data, signedURL, expiresAt)
	} else {
		data = applyPublicFileURL(data, task.FileID)
	}

	payload := gin.H{
		"taskId":  task.TaskID,
		"status":  model.StatusCompleted,
		"kind":    kind,
		"file_id": task.FileID,
		"data":    data,
		"error":   nil,
	}
	if len(fileIDs) > 1 {
		payload["file_ids"] = fileIDs
	}
	c.JSON(http.StatusOK, payload)
}

// videoTaskDataMap 从视频任务的 query_response 中提取对外可见的最小结果。
//
// 完成时返回 url（由调用方替换为对象存储签名地址）；失败/取消时返回上游错误。
// resolution、duration、usage 等元数据刻意不对外返回——它们只留在
// query_response 里供管理端排查。没有可返回内容时返回 nil。
func videoTaskDataMap(queryResponse string) map[string]interface{} {
	if queryResponse == "" {
		return nil
	}

	var stored map[string]interface{}
	if err := json.Unmarshal([]byte(queryResponse), &stored); err != nil {
		return nil
	}

	if rawURL, ok := stored["url"].(string); ok && strings.TrimSpace(rawURL) != "" {
		return map[string]interface{}{"url": rawURL}
	}
	if errInfo, ok := stored["error"]; ok && errInfo != nil {
		return map[string]interface{}{"error": errInfo}
	}
	return nil
}

// isVideoTask 判断任务是否属于视频生成端点。
//
// 视频结果可能已转存到对象存储（APIMart），也可能是上游的限时地址
// （Metaso 等未声明 PersistResult 的供应商）；GetTask 两者都要兼容。
// 端点仍被模型引用时不允许删除（见 DeleteEndpoint），正常情况下查得到。
func isVideoTask(task *model.Task) bool {
	if task == nil {
		return false
	}
	// 新任务直接看 kind，不再每次查端点表。
	if task.Kind != "" {
		return task.Kind == model.TaskKindVideo
	}
	// 兜底：历史行未回填 kind 时仍按端点路径推断。
	if task.EndpointID <= 0 {
		return false
	}
	ep, err := model.GetEndpointByID(task.EndpointID)
	if err != nil {
		common.SysErrorf("[GetTask] 查询端点失败，按图片任务处理: taskID=%s, endpointID=%d, err=%v",
			task.TaskID, task.EndpointID, err)
		return false
	}
	return ep.Path == videoGenerationsPath
}

// applyResultFileURL 用存储桶签名地址填充任务响应。
//
//   - 原上游地址原样移到 url_vendor；
//   - url 改为对象存储的签名下载地址；
//   - url_expires_at 标明签名地址的失效时间，客户端应在过期后重新查询任务。
//
// 只影响响应，不回写 query_response：库里始终保留上游原始结果。
func applyResultFileURL(data map[string]interface{}, signedURL string, expiresAt time.Time) map[string]interface{} {
	if data == nil {
		data = map[string]interface{}{}
	}
	if vendorURL, ok := data["url"]; ok {
		data["url_vendor"] = vendorURL
	}
	data["url"] = signedURL
	data["url_expires_at"] = expiresAt.UTC().Format(time.RFC3339)
	return data
}

// applyPublicFileURL 是签名地址不可用时的回落路径，调整任务响应中的 url 字段。
//
//   - 原上游地址原样移到 url_vendor；
//   - url 改为本服务的公开读取代理地址 {PUBLIC_BASE_URL}/v1/images/get/{file_id}；
//   - 没有 file_id（转存失败或尚未转存），或对外地址未配置时，
//     url 保持原值，与 url_vendor 相同。
//
// 只影响响应，不回写 query_response：库里始终保留上游原始结果。
func applyPublicFileURL(data map[string]interface{}, fileID string) map[string]interface{} {
	publicURL := publicFileURL(fileID)
	if data == nil {
		if publicURL == "" {
			return nil
		}
		data = map[string]interface{}{}
	}

	if vendorURL, ok := data["url"]; ok {
		data["url_vendor"] = vendorURL
	}
	if publicURL != "" {
		data["url"] = publicURL
	}

	return data
}

// applyResultFileURLs 为多结果任务填充签名地址数组（Midjourney 一次 4 张）。
//
// 每个槽位独立处理：有 file_id 时优先存储桶签名地址，签名不可用回落到公开读取代理；
// 转存失败（file_id 为空）的槽位回落到 query_response 中对应的上游原始地址。
// data.url 仍为第 1 个地址（向下兼容），url_expires_at 取所有签名里最早的失效时间。
func applyResultFileURLs(ctx context.Context, data map[string]interface{}, fileIDs []string) map[string]interface{} {
	if data == nil {
		data = map[string]interface{}{}
	}
	vendorURLs := resultURLsFromData(data)
	resolved := make([]string, len(fileIDs))
	var earliest time.Time
	hasSigned := false

	for i, fileID := range fileIDs {
		fileID = strings.TrimSpace(fileID)
		if fileID != "" {
			if signedURL, expiresAt, ok := signedResultFileURL(ctx, fileID); ok {
				resolved[i] = signedURL
				hasSigned = true
				if earliest.IsZero() || expiresAt.Before(earliest) {
					earliest = expiresAt
				}
				continue
			}
			if publicURL := publicFileURL(fileID); publicURL != "" {
				resolved[i] = publicURL
				continue
			}
		}
		if i < len(vendorURLs) {
			resolved[i] = vendorURLs[i]
		}
	}

	if len(vendorURLs) > 0 {
		data["urls_vendor"] = vendorURLs
		data["url_vendor"] = vendorURLs[0]
	}
	data["urls"] = resolved
	if len(resolved) > 0 {
		data["url"] = resolved[0]
	}
	if hasSigned {
		data["url_expires_at"] = earliest.UTC().Format(time.RFC3339)
	} else {
		delete(data, "url_expires_at")
	}
	return data
}

// ── 任务对账（轮询上游状态）──
//
// 为什么是「一个定时对账循环」而不是「每个任务一个常驻 goroutine」：
//
// 后者的每一步都要靠并发上限兜底，而上限一旦占满就面临两难——要么阻塞调用方，
// 要么放弃这个任务。原实现选择了后者：直接退款并把任务置为失败。但那时上游
// 往往已经受理并计费，于是变成「平台付钱、用户免费」，且单个用户就能靠持续
// 提交慢任务占满全部槽位，把整个平台的图像生成变成「永远秒退」。
//
// 对定时循环而言这个两难根本不存在：这一轮排不上就等下一轮，任务始终留在
// 非终态，既不退款也不丢弃。goroutine 数量也不再随任务数增长。

const (
	// reconcileInterval 对账间隔；必须不大于最小轮询档位
	// （音频 0-1 分钟档是 2 秒）。每轮只取到期任务，代价与任务数无关。
	reconcileInterval = 2 * time.Second

	// asyncSubmitConfirmWindow 异步提交的快速确认窗口。
	// 超过这个时间仍没有 vendor_response，判定提交未成功并退款。
	asyncSubmitConfirmWindow = 60 * time.Second

	// imageResultDeadline 图片任务的结果确认截止时间。
	imageResultDeadline = 60 * time.Minute

	// backgroundSubmitWindow 后台同步生成（MOSS）的截止时间。
	// 上游同步调用本身最长 15 分钟，留 30 秒内部余量避免和写入结果竞争。
	backgroundSubmitWindow = 15*time.Minute + 30*time.Second

	// videoSubmitConfirmWindow / videoResultDeadline 视频任务的时间上限。
	videoSubmitConfirmWindow = 60 * time.Second
	videoResultDeadline      = 180 * time.Minute

	// pollLease 一次上游查询的租约：查询超时 + 余量。
	// 查询期间 next_poll_at 被推到租约到期，其它实例不会重复查同一任务。
	pollLease = supplier.QueryTimeout + 10*time.Second

	// 上游查询状态。任务状态只有 processing/completed/failed，
	// 这些常量只用于解析供应商返回的原始状态。
	upstreamStatusCompleted = "completed"
	upstreamStatusFailed    = "failed"
	upstreamStatusCancelled = "cancelled"
	upstreamStatusCallFail  = "call_fail"
)

// reconcileBatchSize / maxConcurrentQueries / maxVendorConcurrentQueries 是
// 服务端安全阀，可通过环境变量调整。都在 RunTaskReconciler 启动时读取一次，
// 避免包初始化早于 .env 加载。
var (
	reconcileBatchSize         = 1000
	maxConcurrentQueries       = 100
	maxVendorConcurrentQueries = 30
)

// querySem 限制同时在飞的上游查询数
var querySem = make(chan struct{}, maxConcurrentQueries)

// vendorQuerySems 每个供应商的并发查询上限，避免一个上游被打爆。
var (
	vendorQuerySemMu sync.Mutex
	vendorQuerySems  = map[int]chan struct{}{}
)

// loadReconcileConfig 读取对账容量配置。
// getenv 在启动时调用，此时 .env 已由 main 加载。
func loadReconcileConfig() {
	reconcileBatchSize = common.GetEnvOrDefault("RECONCILE_BATCH_SIZE", reconcileBatchSize)
	maxConcurrentQueries = common.GetEnvOrDefault("MAX_CONCURRENT_QUERIES", maxConcurrentQueries)
	maxVendorConcurrentQueries = common.GetEnvOrDefault("MAX_VENDOR_CONCURRENT_QUERIES", maxVendorConcurrentQueries)
	if maxConcurrentQueries <= 0 {
		maxConcurrentQueries = 100
	}
	if maxVendorConcurrentQueries <= 0 {
		maxVendorConcurrentQueries = 30
	}
	if reconcileBatchSize < maxConcurrentQueries {
		reconcileBatchSize = maxConcurrentQueries
	}
	querySem = make(chan struct{}, maxConcurrentQueries)
	vendorQuerySemMu.Lock()
	vendorQuerySems = map[int]chan struct{}{}
	vendorQuerySemMu.Unlock()
	common.SysLogf("[Reconcile] 容量配置: batch=%d, 全局并发=%d, 单供应商并发=%d",
		reconcileBatchSize, maxConcurrentQueries, maxVendorConcurrentQueries)
}

// acquireVendorSlot 获取一个供应商查询位；满时返回 false，由下一轮继续。
func acquireVendorSlot(vendorID int) (func(), bool) {
	vendorQuerySemMu.Lock()
	sem, ok := vendorQuerySems[vendorID]
	if !ok {
		sem = make(chan struct{}, maxVendorConcurrentQueries)
		vendorQuerySems[vendorID] = sem
	}
	vendorQuerySemMu.Unlock()

	select {
	case sem <- struct{}{}:
		return func() { <-sem }, true
	default:
		return nil, false
	}
}

// taskKind 返回任务类型；历史行未回填时按图片处理。
func taskKind(task *model.Task) string {
	if task == nil || strings.TrimSpace(task.Kind) == "" {
		return model.TaskKindImage
	}
	return task.Kind
}

// taskPollInterval 按任务类型与年龄返回轮询间隔（未加抖动）。
//
// 图片：0-3m 5s，3-10m 10s，>10m 15s
// 视频：0-3m 10s，3-10m 20s，>10m 30s
// 音频：0-1m 2s，1-5m 5s，>5m 15s
func taskPollInterval(kind string, age time.Duration) time.Duration {
	switch kind {
	case model.TaskKindVideo:
		switch {
		case age < 3*time.Minute:
			return 10 * time.Second
		case age < 10*time.Minute:
			return 20 * time.Second
		default:
			return 30 * time.Second
		}
	case model.TaskKindAudio:
		switch {
		case age < time.Minute:
			return 2 * time.Second
		case age < 5*time.Minute:
			return 5 * time.Second
		default:
			return 15 * time.Second
		}
	default:
		switch {
		case age < 3*time.Minute:
			return 5 * time.Second
		case age < 10*time.Minute:
			return 10 * time.Second
		default:
			return 15 * time.Second
		}
	}
}

// jitterInterval 加 ±10% 抖动，避免大量任务在同一秒集中查询上游。
func jitterInterval(interval time.Duration) time.Duration {
	return time.Duration(float64(interval) * (0.9 + rand.Float64()*0.2))
}

// scheduleNextPoll 记录一次正常查询后的下一次轮询时间。
func scheduleNextPoll(task model.Task, progress int) {
	age := time.Since(task.CreatedAt)
	next := time.Now().Add(jitterInterval(taskPollInterval(taskKind(&task), age)))
	if err := model.SetTaskPollState(task.TaskID, next, 0, progress); err != nil {
		common.SysErrorf("[Reconcile] 更新下次轮询时间失败: taskID=%s, err=%v", task.TaskID, err)
	}
}

// scheduleRetryAfterFailure 查询失败后指数退避，上限 60 秒。
// 查询失败不代表任务失败，只影响下次查询时间。
func scheduleRetryAfterFailure(task model.Task) {
	failures := task.PollFailures + 1
	if failures > 3 {
		failures = 3
	}
	base := taskPollInterval(taskKind(&task), time.Since(task.CreatedAt))
	delay := base * time.Duration(1<<uint(failures))
	if delay > 60*time.Second {
		delay = 60 * time.Second
	}
	next := time.Now().Add(jitterInterval(delay))
	if err := model.SetTaskPollState(task.TaskID, next, failures, 0); err != nil {
		common.SysErrorf("[Reconcile] 更新失败退避时间失败: taskID=%s, err=%v", task.TaskID, err)
	}
}

// taskPollAfterMS 返回对外下发的轮询间隔（毫秒，未加抖动）。
func taskPollAfterMS(task *model.Task) int64 {
	return int64(taskPollInterval(taskKind(task), time.Since(task.CreatedAt)) / time.Millisecond)
}

// inFlightPolls 本进程正在查询的任务，避免同一任务被并发查询
var inFlightPolls sync.Map

// claimPoll 尝试认领一个任务的查询权；已被认领则返回 false
func claimPoll(taskID string) bool {
	_, loaded := inFlightPolls.LoadOrStore(taskID, struct{}{})
	return !loaded
}

// releasePoll 释放查询权
func releasePoll(taskID string) {
	inFlightPolls.Delete(taskID)
}

// recoverPollPanic 兜住轮询 goroutine 里的 panic。
//
// 没有它，后台 goroutine 里任何一个 panic 都会直接终止整个进程：
// gin 的 CustomRecovery 只包住 HTTP handler，对 goroutine 完全无效。
// 一个后台任务的 bug 不该让全站用户的服务中断。
func recoverPollPanic(taskID string) {
	if r := recover(); r != nil {
		common.SysErrorf("[Reconcile] 轮询 panic 已捕获，任务保持非终态待下一轮: taskID=%s, err=%v", taskID, r)
	}
}

// ScheduleTaskPoll 立即安排一次上游查询。
//
// 抢不到并发位时**什么都不做**：任务保持非终态，下一轮对账循环会接手。
// 这里绝不能因为「排不上队」而退款——排不上队是我们自己的容量问题，
// 不是上游没有受理。
func ScheduleTaskPoll(taskID string) {
	task, err := model.GetTaskByTaskID(taskID)
	if err != nil {
		common.SysErrorf("[Reconcile] 读取任务失败，交由下一轮对账: taskID=%s, err=%v", taskID, err)
		return
	}
	if model.IsTerminalStatus(task.Status) || task.VendorResponse == "" {
		return
	}

	select {
	case querySem <- struct{}{}:
	default:
		return // 并发位已满，交给对账循环
	}

	releaseVendor, ok := acquireVendorSlot(task.VendorID)
	if !ok {
		<-querySem
		return // 该供应商并发已满，交给对账循环
	}

	if !claimPoll(taskID) {
		releaseVendor()
		<-querySem
		return
	}

	// 数据库租约：多实例部署时同一任务只会被一个实例查询。
	claimed, err := model.ClaimTaskForPoll(taskID, pollLease)
	if err != nil {
		common.SysErrorf("[Reconcile] 抢占任务失败，交由下一轮对账: taskID=%s, err=%v", taskID, err)
		releaseVendor()
		<-querySem
		releasePoll(taskID)
		return
	}
	if !claimed {
		releaseVendor()
		<-querySem
		releasePoll(taskID)
		return
	}

	go func() {
		defer releaseVendor()
		defer func() { <-querySem }()
		defer releasePoll(taskID)
		defer recoverPollPanic(taskID)
		pollOnce(*task, newVendorCredentialCache())
	}()
}

// RunTaskReconciler 启动任务对账循环，直到 ctx 被取消。
//
// 它同时承担了原来「启动时恢复未完成任务」的职责，且做得更完整：
// 原实现只在进程启动时扫一次，处理函数在扣费与安排轮询之间 panic，
// 任务就会永远停在非终态、积分挂着不退；定时循环没有这个盲区。
func RunTaskReconciler(ctx context.Context) {
	// 容量配置在启动时读取一次：包初始化早于 .env 加载，不能写成包级表达式。
	loadReconcileConfig()

	common.SysLogf("[Reconcile] 任务对账循环已启动（间隔 %s，并发 %d）",
		reconcileInterval, maxConcurrentQueries)

	// 启动时先跑一轮，把上个进程遗留的非终态任务接过来
	reconcileOnce()

	ticker := time.NewTicker(reconcileInterval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			common.SysLogf("[Reconcile] 任务对账循环已停止")
			return
		case <-ticker.C:
			reconcileOnce()
		}
	}
}

// reconcileOnce 执行一轮对账。
func reconcileOnce() {
	now := time.Now()

	// 1) 提交确认超时：没有 vendor_response，判定提交未成功并退款。
	stale, err := model.GetStaleSubmitTasks(now, reconcileBatchSize)
	if err != nil {
		common.SysErrorf("[Reconcile] 查询超时提交任务失败: %v", err)
	} else {
		for _, t := range stale {
			common.SysErrorf("[Reconcile] 任务超过提交确认窗口且无供应商响应，判定提交未成功并退款: taskID=%s", t.TaskID)
			if err := model.FailStaleSubmitTask(t.TaskID, "submit_timeout", "提交确认超时，积分已退回"); err != nil {
				common.SysErrorf("[Reconcile] 退款失败: taskID=%s, err=%v", t.TaskID, err)
			}
		}
	}

	// 2) 有 vendor_response 的任务：查一次上游。截止时间已到的任务也在这里
	//    做最后一次查询，避免“刚完成却被直接判失败”的竞态。
	tasks, err := model.GetTasksAwaitingPoll(now, reconcileBatchSize)
	if err != nil {
		common.SysErrorf("[Reconcile] 查询待轮询任务失败: %v", err)
	} else {
		creds := newVendorCredentialCache()
		var wg sync.WaitGroup

	loop:
		for _, t := range tasks {
			if !claimPoll(t.TaskID) {
				continue // 已在本进程的查询中
			}

			select {
			case querySem <- struct{}{}:
			default:
				// 并发位已满：本轮到此为止，剩余任务下一轮继续。
				releasePoll(t.TaskID)
				break loop
			}

			// 单供应商并发上限：满了就跳过该任务，下一轮继续，
			// 不阻塞其它供应商的查询。
			releaseVendor, vendorOK := acquireVendorSlot(t.VendorID)
			if !vendorOK {
				<-querySem
				releasePoll(t.TaskID)
				continue
			}

			// 数据库租约：多实例部署时不重复查询同一任务。
			claimed, claimErr := model.ClaimTaskForPoll(t.TaskID, pollLease)
			if claimErr != nil {
				common.SysErrorf("[Reconcile] 抢占任务失败: taskID=%s, err=%v", t.TaskID, claimErr)
				releaseVendor()
				<-querySem
				releasePoll(t.TaskID)
				continue
			}
			if !claimed {
				releaseVendor()
				<-querySem
				releasePoll(t.TaskID)
				continue
			}

			wg.Add(1)
			go func(t model.Task) {
				defer wg.Done()
				defer releaseVendor()
				defer func() { <-querySem }()
				defer releasePoll(t.TaskID)
				defer recoverPollPanic(t.TaskID)
				pollOnce(t, creds)
			}(t)
		}

		wg.Wait()
	}

	// 3) 整体截止时间已到仍未完成：失败并退款。
	expired, err := model.GetExpiredTasks(now, reconcileBatchSize)
	if err != nil {
		common.SysErrorf("[Reconcile] 查询超时任务失败: %v", err)
		return
	}
	for _, t := range expired {
		common.SysErrorf("[Reconcile] 任务超过截止时间仍未完成，退款并终结: taskID=%s, 创建于=%s",
			t.TaskID, t.CreatedAt.Format(time.RFC3339))
		if err := model.FailTask(t.TaskID, "query_timeout", "任务超时未完成，积分已退回", ""); err != nil {
			common.SysErrorf("[Reconcile] 退款失败: taskID=%s, err=%v", t.TaskID, err)
		}
	}
}

// resultKeys 上游用来承载成图 / 成片结果的字段名。
//
// 只认这些「结果字段」，而不是「map 里有没有任何非空值」：后者会被
// revised_prompt 之类的元数据字段骗过，把「其实没有产出」误判成已交付。
// 视频供应商把 task.content.url 规范化为 url，同样落在这里。
var resultKeys = []string{"url", "b64_json", "image_url", "images", "data"}

// hasDeliverableResult 判断上游的 completed 结果里是否真的有产出。
//
// 上游会返回 status=completed 而结果为空（内容审核拦截、上游自身故障）。
// 这不能当成成功：completed 是终态，且不在任何一条对账查询里，
// 一旦置成 completed，用户拿不到结果、积分也永远不会退——钱就一直扣着。
func hasDeliverableResult(data map[string]interface{}) bool {
	for _, key := range resultKeys {
		v, ok := data[key]
		if !ok {
			continue
		}
		switch val := v.(type) {
		case string:
			if strings.TrimSpace(val) != "" {
				return true
			}
		case nil:
			// 键存在但为 null：视为没有内容
		default:
			// 数组 / 对象等：非 nil 即认为有内容
			return true
		}
	}
	return false
}

// persistCompletedAsset 把上游结果转存到对象存储，返回 files.file_id。
//
// userID 用于登记结果归属，使生成结果可以作为后续视频生成的参考输入复用。
// 图片与视频走不同的体积上限与内容识别；kind 为空按图片处理。
//
// 返回错误由调用方决定后果：普通供应商失败只记日志、任务照常完成
// （原始上游 URL 仍保留在 query_response 的 data.url 中）；MOSS 这类
// 要求结果资产必须可下载的供应商则按失败退款；APIMart 视频要求必须转存成功。
func persistCompletedAsset(taskID string, userID int, kind string, data map[string]interface{}) (string, error) {
	rawURL, _ := data["url"].(string)
	rawURL = strings.TrimSpace(rawURL)
	if rawURL == "" {
		// 仅返回 b64_json 的结果不在此处理，保持原有行为
		return "", nil
	}

	var file *model.File
	var err error
	if kind == supplier.ResultKindVideo {
		file, err = filestore.Default().PersistVideoURLForUser(context.Background(), rawURL, userID)
	} else {
		file, err = filestore.Default().PersistURLForUser(context.Background(), rawURL, userID)
	}
	if err != nil {
		common.SysErrorf("[Reconcile] 结果转存失败: taskID=%s, kind=%s, err=%v", taskID, kind, err)
		return "", err
	}

	common.SysLogf("[Reconcile] 结果已转存: taskID=%s, kind=%s, fileID=%s", taskID, kind, file.FileID)
	return file.FileID, nil
}

// resultURLsFromData 按顺序取出上游结果地址：优先 urls 数组（多结果），
// 没有时回退到单结果 url 字段。
func resultURLsFromData(data map[string]interface{}) []string {
	if raw, ok := data["urls"]; ok {
		switch v := raw.(type) {
		case []string:
			if len(v) > 0 {
				return v
			}
		case []interface{}:
			out := make([]string, 0, len(v))
			for _, item := range v {
				if s, ok := item.(string); ok {
					out = append(out, s)
				}
			}
			if len(out) > 0 {
				return out
			}
		}
	}
	if u, ok := data["url"].(string); ok && strings.TrimSpace(u) != "" {
		return []string{strings.TrimSpace(u)}
	}
	return nil
}

// persistCompletedAssets 转存上游结果，返回与结果顺序对齐的 file_id 数组。
//
// 单结果（含视频）沿用 persistCompletedAsset 的单资产路径；
// 多结果（Midjourney 一次 4 张）逐张转存，单张失败只记录并保留空槽位，
// 调用方会在查询响应中让该槽位回落到上游原始地址。
func persistCompletedAssets(taskID string, userID int, kind string, data map[string]interface{}) ([]string, error) {
	urls := resultURLsFromData(data)
	if len(urls) == 0 {
		return nil, nil
	}
	if kind == supplier.ResultKindVideo || len(urls) == 1 {
		fileID, err := persistCompletedAsset(taskID, userID, kind, data)
		if err != nil {
			return nil, err
		}
		if fileID == "" {
			return nil, nil
		}
		return []string{fileID}, nil
	}

	fileIDs := make([]string, len(urls))
	var firstErr error
	for i, rawURL := range urls {
		rawURL = strings.TrimSpace(rawURL)
		if rawURL == "" {
			continue
		}
		file, err := filestore.Default().PersistURLForUser(context.Background(), rawURL, userID)
		if err != nil {
			common.SysErrorf("[Reconcile] 结果第 %d 张转存失败: taskID=%s, err=%v", i, taskID, err)
			if firstErr == nil {
				firstErr = err
			}
			continue
		}
		fileIDs[i] = file.FileID
		common.SysLogf("[Reconcile] 结果第 %d 张已转存: taskID=%s, fileID=%s", i, taskID, file.FileID)
	}
	return fileIDs, firstErr
}

// failureReasonText 把供应商归一化的失败原因转成用户可见的错误码与文案。
// ok 为 false 时调用方使用默认文案。
//
// 文案集中在控制器而不是供应商：供应商只负责把上游错误分类，平台统一措辞，
// 避免不同供应商把英文原文或内部术语直接透给调用方。
func failureReasonText(reason string) (code, message string, ok bool) {
	switch reason {
	case supplier.FailureReasonContentPolicy:
		return "content_policy_violation", "内容审核未通过，请修改提示词或参考图后重试，积分已退回", true
	case supplier.FailureReasonInvalidParameter:
		return "invalid_parameter", "生成参数不受支持，请调整后重试，积分已退回", true
	case supplier.FailureReasonInvalidMedia:
		return "invalid_media", "参考图格式或内容无效，积分已退回", true
	case supplier.FailureReasonMediaUnreachable:
		return "media_unreachable", "参考图无法访问，请重新上传后重试，积分已退回", true
	case supplier.FailureReasonGenerationTimeout:
		return "generation_timeout", "生成超时，积分已退回，请稍后重试", true
	case supplier.FailureReasonServiceUnavailable:
		return "service_unavailable", "上游服务繁忙，积分已退回，请稍后重试", true
	case supplier.FailureReasonUpstreamFailed:
		return "upstream_failed", "上游生成失败，积分已退回", true
	default:
		return "", "", false
	}
}

// pollOnce 查询一次上游任务状态并据此推进状态机。
func pollOnce(task model.Task, creds *vendorCredentialCache) {
	s, ok := creds.supplierFor(task.VendorID)
	if !ok {
		// 供应商不可用（被删、密钥解不开）不是任务失败，保持非终态等超龄兜底
		common.SysErrorf("[Reconcile] 供应商不可用，本轮跳过: taskID=%s, vendorID=%d", task.TaskID, task.VendorID)
		return
	}

	ctx, cancel := context.WithTimeout(context.Background(), supplier.QueryTimeout)
	defer cancel()

	result := s.TaskQuery(ctx, task.VendorResponse)

	switch result.Status {
	case upstreamStatusCompleted:
		// 上游说完成了，但结果里没有可用产出：按「上游没有产出」处理并退款。
		// 不这么做的话任务会停在终态 completed —— 用户没有结果，钱却已经扣掉，
		// 且没有任何后续流程会再碰它。
		if !hasDeliverableResult(result.Data) {
			common.SysErrorf("[Reconcile] 上游报告 completed 但未返回结果，按失败退款: taskID=%s", task.TaskID)
			if err := model.FailTask(task.TaskID, "result_unavailable", "上游未返回结果，积分已退回", `{"error":"upstream completed without result"}`); err != nil {
				common.SysErrorf("[Reconcile] 更新任务状态失败: taskID=%s, err=%v", task.TaskID, err)
			}
			break
		}

		dataJSON, err := json.Marshal(result.Data)
		if err != nil {
			common.SysErrorf("[Reconcile] 结果序列化失败: taskID=%s, err=%v", task.TaskID, err)
		}

		// 图片结果转存是尽力而为：失败只记日志，任务照常完成。
		// 视频默认不转存；供应商显式声明 PersistResult 时转存（APIMart）。
		// SkipResultPersist 的供应商（MiniMax H3）直接返回上游 URL。
		var fileIDs []string
		shouldPersist := !result.SkipResultPersist &&
			(result.Kind != supplier.ResultKindVideo || result.PersistResult)
		if shouldPersist {
			var persistErr error
			fileIDs, persistErr = persistCompletedAssets(task.TaskID, task.UserID, result.Kind, result.Data)
			// 要求结果资产必须可下载的供应商（MOSS）先重试两次：
			// CDN 瞬时抖动不该直接变成一次退款。404 这类确定性失败重试也无妨，
			// 最多多花约 3 秒。
			if result.RequireResultFetch && errors.Is(persistErr, filestore.ErrSourceUnavailable) {
				for attempt := 1; attempt <= 2 && errors.Is(persistErr, filestore.ErrSourceUnavailable); attempt++ {
					time.Sleep(time.Duration(attempt) * time.Second)
					fileIDs, persistErr = persistCompletedAssets(task.TaskID, task.UserID, result.Kind, result.Data)
				}
			}
			if persistErr != nil {
				// 某些供应商（MOSS）的结果地址可能指向不存在的资产。这类失败必须
				// 退款，否则用户拿到一个取不到图的 completed 任务，钱却已经扣了。
				if result.RequireResultFetch && errors.Is(persistErr, filestore.ErrSourceUnavailable) {
					common.SysErrorf("[Reconcile] 上游结果资产不可用，按失败退款: taskID=%s, err=%v", task.TaskID, persistErr)
					if err := model.FailTask(task.TaskID, "result_unavailable", "上游结果不可用，积分已退回", `{"error":"result asset unavailable"}`); err != nil {
						common.SysErrorf("[Reconcile] 更新任务状态失败: taskID=%s, err=%v", task.TaskID, err)
					}
					break
				}
				// 存储侧故障或视频转存失败：任务仍按完成处理，原始上游 URL
				// 仍在 data.url 中（视频会回落到 APIMart 地址）。
				common.SysErrorf("[Reconcile] 转存失败，任务仍按完成处理: taskID=%s, err=%v", task.TaskID, persistErr)
			}
		}

		// per_token 任务按实际 usage 结算；per_request 走原有完成路径。
		snapshot, hasSnapshot, snapErr := model.ParseTokenBillingSnapshot(task.BillingSnapshot)
		switch {
		case snapErr != nil:
			// 快照损坏属于内部异常：不能按 0 结算（那会把预扣全退），
			// 保留预扣完成并打人工对账标记。
			common.SysErrorf("[Reconcile] [MANUAL_RECONCILE] 计费快照无效，保留预扣完成: taskID=%s, err=%v", task.TaskID, snapErr)
			if err := model.CompleteTaskWithPreauth(task.TaskID, string(dataJSON), fileIDs); err != nil {
				common.SysErrorf("[Reconcile] 更新任务状态失败: taskID=%s, err=%v", task.TaskID, err)
			}
		case hasSnapshot:
			if result.Usage == nil || result.Usage.IsZero() {
				// 上游成功但没有 usage：保留预扣，避免把整笔预扣退掉。
				common.SysErrorf("[Reconcile] [TOKEN_USAGE_MISSING] 上游未返回 usage，保留预扣完成: taskID=%s", task.TaskID)
				if err := model.CompleteTaskWithPreauth(task.TaskID, string(dataJSON), fileIDs); err != nil {
					common.SysErrorf("[Reconcile] 更新任务状态失败: taskID=%s, err=%v", task.TaskID, err)
				}
				break
			}
			usage := model.BillingUsage{
				TextInputTokens:   result.Usage.TextInputTokens,
				ImageInputTokens:  result.Usage.ImageInputTokens,
				ImageOutputTokens: result.Usage.ImageOutputTokens,
			}
			common.SysLogf("[TokenSettle] taskID=%s estimated(text=%d,in=%d,out=%d) actual(text=%d,in=%d,out=%d) preauth=%.3f actual_credits=%.3f",
				task.TaskID,
				snapshot.EstimatedUsage.TextInputTokens, snapshot.EstimatedUsage.ImageInputTokens, snapshot.EstimatedUsage.ImageOutputTokens,
				usage.TextInputTokens, usage.ImageInputTokens, usage.ImageOutputTokens,
				snapshot.PreauthCredits, snapshot.CreditsFor(usage))
			if err := model.CompleteTaskWithTokenSettlement(task.TaskID, string(dataJSON), fileIDs, usage, snapshot); err != nil {
				common.SysErrorf("[Reconcile] Token 结算失败，下轮重试: taskID=%s, err=%v", task.TaskID, err)
			} else {
				common.SysLogf("[Reconcile] 任务完成并按实际 token 结算: taskID=%s, fileIDs=%v, credits=%.3f",
					task.TaskID, fileIDs, snapshot.CreditsFor(usage))
			}
		default:
			if err := model.UpdateTaskCompleted(task.TaskID, string(dataJSON), fileIDs); err != nil {
				common.SysErrorf("[Reconcile] 更新任务状态失败: taskID=%s, err=%v", task.TaskID, err)
			} else {
				common.SysLogf("[Reconcile] 任务完成: taskID=%s, fileIDs=%v", task.TaskID, fileIDs)
			}
		}

	case upstreamStatusFailed, upstreamStatusCancelled:
		// 上游明确告诉我们任务失败/被取消 → 统一置为 failed 并退款。
		// 把上游错误信息写入 query_response，便于事后回溯（图片供应商通常为空）。
		queryResp := ""
		if len(result.Data) > 0 {
			if b, err := json.Marshal(result.Data); err == nil {
				queryResp = string(b)
			}
		}
		errorCode := "upstream_failed"
		errorMessage := "任务失败，积分已退回"
		if result.Status == upstreamStatusCancelled {
			// 取消是调用方主动终止，优先于上游给出的具体原因
			errorCode = "cancelled"
			errorMessage = "任务已取消，积分已退回"
		} else if code, message, ok := failureReasonText(result.FailureReason); ok {
			errorCode = code
			errorMessage = message
		}
		if err := model.FailTask(task.TaskID, errorCode, errorMessage, queryResp); err != nil {
			common.SysErrorf("[Reconcile] 更新任务状态失败: taskID=%s, err=%v", task.TaskID, err)
		} else {
			common.SysLogf("[Reconcile] 任务终止并退款: taskID=%s, status=%s", task.TaskID, result.Status)
		}

	case upstreamStatusCallFail:
		// 查询本身失败，任务状态仍然未知——不得退款，等下一轮重试；
		// 用指数退避而不是按固定节奏继续打上游，避免上游故障时形成重试风暴。
		// 如果已经超过 deadline_at，本轮末尾的 expired 清扫会统一处理。
		common.SysErrorf("[Reconcile] 查询失败，任务保持 processing 待下一轮: taskID=%s", task.TaskID)
		scheduleRetryAfterFailure(task)

	default:
		// 上游仍在生成：按任务类型与年龄安排下一次查询。
		scheduleNextPoll(task, result.Progress)
	}
}

// ── 供应商凭据缓存 ──

// vendorCredentialCache 单轮对账内的供应商凭据缓存。
// 一轮里几十个任务常常属于同一个供应商，逐个查库并解密密钥纯属浪费。
type vendorCredentialCache struct {
	mu      sync.Mutex
	entries map[int]*cachedSupplier
}

type cachedSupplier struct {
	s  supplier.TaskQuerier
	ok bool
}

func newVendorCredentialCache() *vendorCredentialCache {
	return &vendorCredentialCache{entries: make(map[int]*cachedSupplier)}
}

func (c *vendorCredentialCache) supplierFor(vendorID int) (supplier.TaskQuerier, bool) {
	c.mu.Lock()
	if e, found := c.entries[vendorID]; found {
		c.mu.Unlock()
		return e.s, e.ok
	}
	c.mu.Unlock()

	s, ok := loadSupplier(vendorID)

	c.mu.Lock()
	c.entries[vendorID] = &cachedSupplier{s: s, ok: ok}
	c.mu.Unlock()

	return s, ok
}

// loadSupplier 查库并构造供应商客户端。
// 供应商实现只持有不可变的配置，共用同一个进程级 HTTP 客户端，因此并发安全。
//
// 对账循环只需要 TaskQuery 能力（图像与视频任务共用同一套状态机），
// 因此这里用窄接口，而不是要求供应商实现图像生成。
func loadSupplier(vendorID int) (supplier.TaskQuerier, bool) {
	vendor, err := model.GetVendorByID(vendorID)
	if err != nil {
		common.SysErrorf("[Reconcile] 供应商不存在: vendorID=%d, err=%v", vendorID, err)
		return nil, false
	}

	apiKey, err := common.DecryptSecret(vendor.APIKey)
	if err != nil {
		common.SysErrorf("[Reconcile] 供应商密钥解密失败: vendor=%s, err=%v", vendor.Name, err)
		return nil, false
	}

	s := supplier.NewTaskQuerier(vendor.Name, supplier.Config{BaseURL: vendor.BaseURL, APIKey: apiKey})
	if s == nil {
		common.SysErrorf("[Reconcile] 不支持的供应商类型: %s", vendor.Name)
		return nil, false
	}
	return s, true
}
