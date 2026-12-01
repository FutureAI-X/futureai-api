package controller

import (
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/FutureAI-X/futureai-api/common"
	"github.com/FutureAI-X/futureai-api/model"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

// AdminGetAudioCreditRule 获取模型的音频计费规则（不限状态，供编辑回显）。
func AdminGetAudioCreditRule(c *gin.Context) {
	modelID, err := strconv.Atoi(c.Param("id"))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "无效的模型ID"})
		return
	}

	rule, err := model.GetAudioCreditRuleByModelIDForAdmin(modelID)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			c.JSON(http.StatusOK, gin.H{"success": true, "data": nil})
			return
		}
		common.SysErrorf("[AdminGetAudioCreditRule] 查询失败: modelID=%d, err=%v", modelID, err)
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": "获取音频计费规则失败"})
		return
	}

	c.JSON(http.StatusOK, gin.H{"success": true, "data": rule})
}

// AdminSaveAudioCreditRuleRequest 保存音频计费规则的请求。
type AdminSaveAudioCreditRuleRequest struct {
	Description       string  `json:"description"`
	Status            int     `json:"status"`
	BillingMode       string  `json:"billing_mode"`
	CreditsPer1KChars float64 `json:"credits_per_1k_chars"`
	MinCredits        float64 `json:"min_credits"`
	FreeChars         int     `json:"free_chars"`
}

// AdminSaveAudioCreditRule 保存音频计费规则（创建或全量更新）。
func AdminSaveAudioCreditRule(c *gin.Context) {
	modelID, err := strconv.Atoi(c.Param("id"))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "无效的模型ID"})
		return
	}

	var req AdminSaveAudioCreditRuleRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "请填写完整信息"})
		return
	}

	m, err := model.GetModelByID(modelID)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "模型不存在"})
		return
	}
	if m.Type != model.ModelTypeTTS {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "只有语音合成模型可以配置音频计费规则"})
		return
	}

	billingMode := strings.TrimSpace(req.BillingMode)
	if billingMode == "" {
		billingMode = model.AudioBillingModePerCharacter
	}
	rule := &model.AudioCreditRule{
		ModelID:           modelID,
		Description:       strings.TrimSpace(req.Description),
		Status:            req.Status,
		BillingMode:       billingMode,
		CreditsPer1KChars: req.CreditsPer1KChars,
		MinCredits:        req.MinCredits,
		FreeChars:         req.FreeChars,
	}
	if rule.Status == 0 {
		rule.Status = 1
	}
	if err := model.ValidateAudioCreditRule(rule); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": err.Error()})
		return
	}

	if err := model.SaveAudioCreditRule(rule); err != nil {
		common.SysErrorf("[AdminSaveAudioCreditRule] 保存失败: modelID=%d, err=%v", modelID, err)
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": "保存音频计费规则失败"})
		return
	}

	c.JSON(http.StatusOK, gin.H{"success": true, "message": "音频计费规则保存成功", "data": rule})
}
