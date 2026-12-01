package controller

import (
	"fmt"

	"github.com/FutureAI-X/futureai-api/model"
)

// audioBillingSnapshot 语音合成任务的计费快照。
//
// 费率与字符数是提交时的拷贝，管理员之后改价或删除规则都不影响已建任务的审计口径。
type audioBillingSnapshot struct {
	Version           int     `json:"version"`
	RuleID            int     `json:"rule_id"`
	BillingMode       string  `json:"billing_mode"`
	CountMode         string  `json:"count_mode"`
	BillableChars     int     `json:"billable_chars"`
	FreeChars         int     `json:"free_chars"`
	CreditsPer1KChars float64 `json:"credits_per_1k_chars"`
	MinCredits        float64 `json:"min_credits"`
	Total             float64 `json:"total"`
}

// audioBillingResult 一次语音合成请求的计费结果。
type audioBillingResult struct {
	Total    float64
	Snapshot audioBillingSnapshot
}

// computeAudioBilling 按规则、计费字符数与计数口径计算总费用。
func computeAudioBilling(rule *model.AudioCreditRule, billableChars int, countMode string) (audioBillingResult, error) {
	if rule == nil {
		return audioBillingResult{}, fmt.Errorf("音频计费规则为空")
	}
	if rule.BillingMode != "" && rule.BillingMode != model.AudioBillingModePerCharacter {
		return audioBillingResult{}, fmt.Errorf("不支持的音频计费模式 %s", rule.BillingMode)
	}
	total := model.ComputeAudioCredits(rule, billableChars)
	return audioBillingResult{
		Total: total,
		Snapshot: audioBillingSnapshot{
			Version:           1,
			RuleID:            rule.ID,
			BillingMode:       model.AudioBillingModePerCharacter,
			CountMode:         countMode,
			BillableChars:     billableChars,
			FreeChars:         rule.FreeChars,
			CreditsPer1KChars: rule.CreditsPer1KChars,
			MinCredits:        rule.MinCredits,
			Total:             total,
		},
	}, nil
}

// ttsBillingRemark 生成积分日志的备注。
func ttsBillingRemark(snapshot audioBillingSnapshot) string {
	return fmt.Sprintf("语音合成任务(%d字符,每千%.3f,合计%.3f)",
		snapshot.BillableChars,
		snapshot.CreditsPer1KChars,
		snapshot.Total,
	)
}
