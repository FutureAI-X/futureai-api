package controller

import (
	"encoding/json"
	"net/http"
	"strconv"
	"strings"

	"github.com/FutureAI-X/futureai-api/common"
	"github.com/FutureAI-X/futureai-api/model"
	"github.com/FutureAI-X/futureai-api/supplier"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

// creditPrecisionHint 「最多支持 N 位小数」的提示文案。
// 位数从常量拼出来，否则改了 CreditPrecision 之后提示还在说旧位数。
var creditPrecisionHint = strconv.Itoa(model.CreditPrecision)

// AdminGetCreditRule 获取模型的积分规则
func AdminGetCreditRule(c *gin.Context) {
	modelID, err := strconv.Atoi(c.Param("id"))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "无效的模型ID"})
		return
	}

	rule, err := model.GetCreditRuleByModelID(modelID)
	if err != nil {
		// 没有找到规则返回空
		c.JSON(http.StatusOK, gin.H{"success": true, "data": nil})
		return
	}

	c.JSON(http.StatusOK, gin.H{"success": true, "data": rule})
}

// AdminSaveCreditRuleRequest 保存积分规则请求
type AdminSaveCreditRuleRequest struct {
	RuleType    string                  `json:"rule_type" binding:"required"`
	BaseCredits float64                 `json:"base_credits"`
	Description string                  `json:"description"`
	Items       []CreditRuleItemRequest `json:"items"`

	// 参考图附加计费。刻意用指针：0 是合法值（表示不计费），而下面的更新逻辑是
	// 白名单式全量写入，若用值类型，任何省略该字段的请求（旧缓存前端、curl、
	// 其它 API 客户端）都会把已配置的单价静默清零。
	RefImageCredits *float64 `json:"ref_image_credits"`

	// per_token 三段单价（积分 / 百万 token）。同样用指针，省略表示不修改。
	InputTextCreditsPerMTok   *float64 `json:"input_text_credits_per_mtok"`
	ImageInputCreditsPerMTok  *float64 `json:"image_input_credits_per_mtok"`
	ImageOutputCreditsPerMTok *float64 `json:"image_output_credits_per_mtok"`

	// TokenConfig 预扣估算参数，原样落库；省略表示不修改。
	TokenConfig json.RawMessage `json:"token_config"`
}

// CreditRuleItemRequest 参数组合映射项请求（一组 AND 条件 → 积分）
type CreditRuleItemRequest struct {
	Credits    float64                      `json:"credits"`
	Conditions []CreditRuleConditionRequest `json:"conditions"`
}

// CreditRuleConditionRequest 参数映射条件请求
type CreditRuleConditionRequest struct {
	ParamPath  string `json:"param_path" binding:"required"`
	ParamValue string `json:"param_value" binding:"required"`
}

// AdminSaveCreditRule 保存积分规则（创建或更新）
func AdminSaveCreditRule(c *gin.Context) {
	modelID, err := strconv.Atoi(c.Param("id"))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "无效的模型ID"})
		return
	}

	var req AdminSaveCreditRuleRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "请填写完整信息"})
		return
	}

	// 验证规则类型
	validTypes := map[string]bool{
		string(model.CreditRuleTypePerRequest): true,
		string(model.CreditRuleTypePerToken):   true,
	}
	if !validTypes[req.RuleType] {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "规则类型无效，仅支持 per_request 或 per_token"})
		return
	}
	perToken := req.RuleType == string(model.CreditRuleTypePerToken)

	// per_token 只按三段 token 计费，没有固定附加积分。
	// 显式拒绝非 0 值，避免管理端或 API 客户端误以为它会生效。
	if perToken && req.BaseCredits != 0 {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "per_token 只按 token 计费，不支持基础积分，请填 0"})
		return
	}

	// 验证基础积分。0 表示免费模型，是受支持的配置。
	if req.BaseCredits < 0 {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "基础积分不能为负数"})
		return
	}

	// 验证小数位数不超过业务精度
	if !model.ValidCreditPrecision(req.BaseCredits) {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "基础积分最多支持" + creditPrecisionHint + "位小数"})
		return
	}

	// 验证参考图附加计费（可选字段，省略表示不修改，因此用指针判断）
	if req.RefImageCredits != nil {
		// 允许为 0，表示不计费。
		if *req.RefImageCredits < 0 {
			c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "每张参考图积分不能为负数"})
			return
		}
		if !model.ValidCreditPrecision(*req.RefImageCredits) {
			c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "每张参考图积分最多支持" + creditPrecisionHint + "位小数"})
			return
		}
		if perToken && *req.RefImageCredits > 0 {
			c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "per_token 已按图片输入 token 计费，每张参考图积分必须为 0"})
			return
		}
	}

	// per_token 三段单价校验。
	for _, item := range []struct {
		name  string
		value *float64
	}{
		{"文本输入单价", req.InputTextCreditsPerMTok},
		{"图片输入单价", req.ImageInputCreditsPerMTok},
		{"图片输出单价", req.ImageOutputCreditsPerMTok},
	} {
		if item.value == nil {
			continue
		}
		if *item.value < 0 {
			c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": item.name + "不能为负数"})
			return
		}
		if !model.ValidCreditPrecision(*item.value) {
			c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": item.name + "最多支持" + creditPrecisionHint + "位小数"})
			return
		}
	}

	// per_token 的估算参数：空值表示使用默认值。
	if len(req.TokenConfig) > 0 && strings.TrimSpace(string(req.TokenConfig)) != "null" {
		if _, err := model.ParseTokenBillingConfig(model.JSONText(req.TokenConfig)); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": err.Error()})
			return
		}
	}

	// per_token 忽略参数组合；显式拒绝，避免管理员配了却永远不生效。
	if perToken && len(req.Items) > 0 {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "per_token 不支持参数组合计费，请清空参数组合映射"})
		return
	}

	// 验证模型是否存在
	m, err := model.GetModelByID(modelID)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "模型不存在"})
		return
	}
	// 视频模型使用独立的 video-credit-rule 接口。允许在这里保存图片规则不会生效，
	// 只会让管理员误以为已经配置了计费，因此显式拒绝。
	if m.Type == model.ModelTypeVideo {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "视频模型请使用视频计费规则接口"})
		return
	}
	if m.Type == model.ModelTypeTTS {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "语音合成模型请使用音频计费规则接口"})
		return
	}
	if m.Type == model.ModelTypeASR {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "语音识别模型的计费规则暂未实现"})
		return
	}

	// 验证参数组合映射项
	for i, item := range req.Items {
		if item.Credits <= 0 {
			c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "第 " + strconv.Itoa(i+1) + " 项的积分必须大于 0"})
			return
		}
		if !model.ValidCreditPrecision(item.Credits) {
			c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "第 " + strconv.Itoa(i+1) + " 项的积分最多支持" + creditPrecisionHint + "位小数"})
			return
		}
		// 至少 1 个条件，无上限
		if len(item.Conditions) == 0 {
			c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "第 " + strconv.Itoa(i+1) + " 项至少需要 1 个参数条件"})
			return
		}
		for j, cond := range item.Conditions {
			if cond.ParamPath == "" || cond.ParamValue == "" {
				c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "第 " + strconv.Itoa(i+1) + " 项的第 " + strconv.Itoa(j+1) + " 个条件参数路径和参数值不能为空"})
				return
			}
			// 参数路径必须是标准请求字段。其余名字永远匹配不上（计费只认标准字段），
			// 配错了不会有任何报错、只会静默退回基础积分计费，必须在保存时就挡住。
			if !supplier.IsCreditParamName(cond.ParamPath) {
				c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "第 " + strconv.Itoa(i+1) + " 项的第 " + strconv.Itoa(j+1) +
					" 个条件的参数路径「" + cond.ParamPath + "」不是标准请求字段，可选：" + strings.Join(supplier.CreditParamNames(), ", ")})
				return
			}
		}
	}

	// 查找现有规则
	existingRule, _ := model.GetCreditRuleByModelID(modelID)

	if existingRule != nil {
		// 更新现有规则
		baseCredits := req.BaseCredits
		if perToken {
			// 从 per_request 切换过来时清掉历史固定积分。
			baseCredits = 0
		}
		updates := map[string]interface{}{
			"rule_type":    req.RuleType,
			"base_credits": baseCredits,
			"description":  req.Description,
		}
		// 仅在请求显式携带时才覆盖：省略字段的调用方不应把已配置的值清零
		if req.RefImageCredits != nil {
			updates["ref_image_credits"] = *req.RefImageCredits
		}
		if req.InputTextCreditsPerMTok != nil {
			updates["input_text_credits_per_mtok"] = *req.InputTextCreditsPerMTok
		}
		if req.ImageInputCreditsPerMTok != nil {
			updates["image_input_credits_per_mtok"] = *req.ImageInputCreditsPerMTok
		}
		if req.ImageOutputCreditsPerMTok != nil {
			updates["image_output_credits_per_mtok"] = *req.ImageOutputCreditsPerMTok
		}
		if len(req.TokenConfig) > 0 && strings.TrimSpace(string(req.TokenConfig)) != "null" {
			updates["token_config"] = gorm.Expr("?::jsonb", string(req.TokenConfig))
		}
		if err := model.UpdateCreditRule(existingRule.ID, updates); err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": "更新积分规则失败"})
			return
		}

		// 替换参数组合映射
		items := buildCreditRuleItems(req.Items)
		if err := model.ReplaceCreditRuleItems(existingRule.ID, items); err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": "更新参数映射失败"})
			return
		}

		c.JSON(http.StatusOK, gin.H{"success": true, "message": "积分规则更新成功"})
	} else {
		// 创建新规则
		rule := &model.CreditRule{
			ModelID:     modelID,
			RuleType:    model.CreditRuleType(req.RuleType),
			BaseCredits: req.BaseCredits,
			Description: req.Description,
			Status:      1,
		}
		if perToken {
			rule.BaseCredits = 0
		}
		if req.RefImageCredits != nil {
			rule.RefImageCredits = *req.RefImageCredits
		}
		if req.InputTextCreditsPerMTok != nil {
			rule.InputTextCreditsPerMTok = *req.InputTextCreditsPerMTok
		}
		if req.ImageInputCreditsPerMTok != nil {
			rule.ImageInputCreditsPerMTok = *req.ImageInputCreditsPerMTok
		}
		if req.ImageOutputCreditsPerMTok != nil {
			rule.ImageOutputCreditsPerMTok = *req.ImageOutputCreditsPerMTok
		}
		if len(req.TokenConfig) > 0 && strings.TrimSpace(string(req.TokenConfig)) != "null" {
			rule.TokenConfig = model.JSONText(req.TokenConfig)
		}

		// 构建参数组合映射
		rule.Items = buildCreditRuleItems(req.Items)

		if err := model.CreateCreditRule(rule); err != nil {
			common.SysErrorf("[AdminSaveCreditRule] 创建积分规则失败: modelID=%d, err=%v", modelID, err)
			c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": "创建积分规则失败"})
			return
		}

		c.JSON(http.StatusOK, gin.H{"success": true, "message": "积分规则创建成功"})
	}
}

// buildCreditRuleItems 将请求的组合映射转换为模型切片
func buildCreditRuleItems(items []CreditRuleItemRequest) []model.CreditRuleItem {
	result := make([]model.CreditRuleItem, len(items))
	for i, item := range items {
		result[i] = model.CreditRuleItem{
			Credits: item.Credits,
		}
		conds := make([]model.CreditRuleCondition, len(item.Conditions))
		for j, cond := range item.Conditions {
			conds[j] = model.CreditRuleCondition{
				ParamPath:  cond.ParamPath,
				ParamValue: cond.ParamValue,
			}
		}
		result[i].Conditions = conds
	}
	return result
}

// AdminDeleteCreditRule 删除积分规则
func AdminDeleteCreditRule(c *gin.Context) {
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "无效的规则ID"})
		return
	}

	if err := model.DeleteCreditRule(id); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": "删除积分规则失败"})
		return
	}

	c.JSON(http.StatusOK, gin.H{"success": true, "message": "积分规则已删除"})
}

// AdminDeleteModelCreditRule 删除模型的积分规则
func AdminDeleteModelCreditRule(c *gin.Context) {
	modelID, err := strconv.Atoi(c.Param("id"))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "无效的模型ID"})
		return
	}

	if err := model.DeleteCreditRuleByModelID(modelID); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": "删除积分规则失败"})
		return
	}

	c.JSON(http.StatusOK, gin.H{"success": true, "message": "积分规则已删除"})
}

// AdminUpdateCreditRuleStatus 更新积分规则状态
func AdminUpdateCreditRuleStatus(c *gin.Context) {
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "无效的规则ID"})
		return
	}

	var req struct {
		Status int `json:"status" binding:"required"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "状态值无效"})
		return
	}

	if req.Status != 1 && req.Status != 2 {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "状态值必须为 1(启用) 或 2(禁用)"})
		return
	}

	if err := model.UpdateCreditRule(id, map[string]interface{}{"status": req.Status}); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": "更新状态失败"})
		return
	}

	c.JSON(http.StatusOK, gin.H{"success": true, "message": "状态已更新"})
}
