package model

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"gorm.io/gorm"
)

// 音频计费模式。
const (
	// AudioBillingModePerCharacter 按计费字符数收费。
	AudioBillingModePerCharacter = "per_character"
)

// AudioCreditRule 语音合成模型的计费规则（每个模型一条）。
//
// 语音合成按输入文本的计费字符数收费，无法复用图片的 CreditRule
// （按次 / 参数组合）或视频的 VideoCreditRule（按秒、按分辨率分档）。
type AudioCreditRule struct {
	ID int `json:"id" gorm:"primaryKey"`

	// ModelID 关联的模型 ID，唯一。
	ModelID int `json:"model_id" gorm:"uniqueIndex;not null"`

	Description string `json:"description,omitempty" gorm:"type:text"`
	Status      int    `json:"status" gorm:"not null;default:1"`

	// BillingMode 当前只有 per_character。
	BillingMode string `json:"billing_mode" gorm:"size:32;not null;default:'per_character'"`

	// CreditsPer1KChars 每一千个计费字符消耗的积分。
	CreditsPer1KChars float64 `json:"credits_per_1k_chars" gorm:"type:numeric(20,10);not null;default:0"`

	// MinCredits 单次请求最低积分；0 表示不设最低。
	MinCredits float64 `json:"min_credits" gorm:"type:numeric(20,10);not null;default:0"`

	// FreeChars 每次请求免费的前 N 个计费字符；0 表示不免费。
	FreeChars int `json:"free_chars" gorm:"not null;default:0"`

	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

// TableName 指定表名。
func (AudioCreditRule) TableName() string {
	return "audio_credit_rules"
}

// AudioCreditError 是音频计费规则校验失败的错误，调用方可直接展示给管理员。
type AudioCreditError struct {
	Message string
}

func (e *AudioCreditError) Error() string { return e.Message }

func audioCreditErrorf(format string, args ...interface{}) error {
	return &AudioCreditError{Message: fmt.Sprintf(format, args...)}
}

// ValidateAudioCreditRule 校验规则本身的不变量。
//
// 只做与数据库无关的检查；模型是否存在、类型是否为 audio 由控制器负责。
func ValidateAudioCreditRule(rule *AudioCreditRule) error {
	if rule == nil {
		return audioCreditErrorf("音频计费规则不能为空")
	}
	if rule.BillingMode == "" {
		rule.BillingMode = AudioBillingModePerCharacter
	}
	if rule.BillingMode != AudioBillingModePerCharacter {
		return audioCreditErrorf("不支持的音频计费模式 %s", rule.BillingMode)
	}
	if rule.Status == 0 {
		rule.Status = 1
	}
	if rule.Status != 1 && rule.Status != 2 {
		return audioCreditErrorf("规则状态无效")
	}
	if rule.FreeChars < 0 {
		return audioCreditErrorf("免费字符数不能为负数")
	}
	if len([]rune(rule.Description)) > 255 {
		return audioCreditErrorf("说明不能超过 255 个字符")
	}
	for _, item := range []struct {
		name  string
		value float64
	}{
		{"每千字符积分", rule.CreditsPer1KChars},
		{"最低积分", rule.MinCredits},
	} {
		if item.value < 0 {
			return audioCreditErrorf("%s不能为负数", item.name)
		}
		if !ValidCreditPrecision(item.value) {
			return audioCreditErrorf("%s最多支持%d位小数", item.name, CreditPrecision)
		}
	}
	return nil
}

// GetAudioCreditRuleByModelID 获取模型启用的音频计费规则。
// 计费是 fail-closed 的：没有启用规则时返回 gorm.ErrRecordNotFound。
func GetAudioCreditRuleByModelID(modelID int) (*AudioCreditRule, error) {
	var rule AudioCreditRule
	if err := DB.Where("model_id = ? AND status = ?", modelID, 1).First(&rule).Error; err != nil {
		return nil, err
	}
	return &rule, nil
}

// GetAudioCreditRuleByModelIDForAdmin 获取模型的音频计费规则（不限状态）。
func GetAudioCreditRuleByModelIDForAdmin(modelID int) (*AudioCreditRule, error) {
	var rule AudioCreditRule
	if err := DB.Where("model_id = ?", modelID).First(&rule).Error; err != nil {
		return nil, err
	}
	return &rule, nil
}

// GetEnabledAudioCreditRules 获取所有启用的音频计费规则，供公开定价接口使用。
func GetEnabledAudioCreditRules() ([]AudioCreditRule, error) {
	var rules []AudioCreditRule
	err := DB.Where("status = ?", 1).Find(&rules).Error
	return rules, err
}

// SaveAudioCreditRule 按 model_id 创建或全量更新音频计费规则。
func SaveAudioCreditRule(rule *AudioCreditRule) error {
	if rule == nil {
		return errors.New("音频计费规则不能为空")
	}
	return DB.Transaction(func(tx *gorm.DB) error {
		var existing AudioCreditRule
		err := tx.Where("model_id = ?", rule.ModelID).First(&existing).Error
		switch {
		case err == nil:
			rule.ID = existing.ID
			return tx.Model(&AudioCreditRule{}).Where("id = ?", existing.ID).Updates(map[string]interface{}{
				"description":          strings.TrimSpace(rule.Description),
				"status":               rule.Status,
				"billing_mode":         rule.BillingMode,
				"credits_per_1k_chars": rule.CreditsPer1KChars,
				"min_credits":          rule.MinCredits,
				"free_chars":           rule.FreeChars,
			}).Error
		case errors.Is(err, gorm.ErrRecordNotFound):
			rule.ID = 0
			return tx.Create(rule).Error
		default:
			return err
		}
	})
}

// ComputeAudioCredits 按计费规则与字符数计算积分。
//
// 先扣除免费字符，再按每千字符单价线性计算；结果收敛到业务精度。
// 计费字符为 0 时不收取最低积分。
func ComputeAudioCredits(rule *AudioCreditRule, billableChars int) float64 {
	if rule == nil || billableChars <= 0 {
		return 0
	}
	billable := billableChars - rule.FreeChars
	if billable <= 0 {
		return 0
	}
	credits := float64(billable) * rule.CreditsPer1KChars / 1000
	if credits < rule.MinCredits {
		credits = rule.MinCredits
	}
	return RoundCredits(credits)
}
