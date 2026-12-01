package model

import "testing"

func TestValidateAudioCreditRule(t *testing.T) {
	rule := &AudioCreditRule{
		ModelID:           1,
		BillingMode:       AudioBillingModePerCharacter,
		CreditsPer1KChars: 1.5,
		MinCredits:        0.01,
		FreeChars:         10,
		Status:            1,
	}
	if err := ValidateAudioCreditRule(rule); err != nil {
		t.Fatalf("合法规则不应报错: %v", err)
	}

	cases := []struct {
		name   string
		mutate func(*AudioCreditRule)
	}{
		{"负单价", func(r *AudioCreditRule) { r.CreditsPer1KChars = -1 }},
		{"负最低积分", func(r *AudioCreditRule) { r.MinCredits = -1 }},
		{"负免费字符", func(r *AudioCreditRule) { r.FreeChars = -1 }},
		{"非法模式", func(r *AudioCreditRule) { r.BillingMode = "per_second" }},
		{"单价精度", func(r *AudioCreditRule) { r.CreditsPer1KChars = 0.0001 }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r := *rule
			tc.mutate(&r)
			if err := ValidateAudioCreditRule(&r); err == nil {
				t.Fatal("应当报错")
			}
		})
	}
}

func TestComputeAudioCredits(t *testing.T) {
	rule := &AudioCreditRule{
		BillingMode:       AudioBillingModePerCharacter,
		CreditsPer1KChars: 1.5,
		MinCredits:        0.01,
		FreeChars:         10,
	}
	if got := ComputeAudioCredits(rule, 0); got != 0 {
		t.Errorf("空文本积分 = %v, want 0", got)
	}
	if got := ComputeAudioCredits(rule, 10); got != 0 {
		t.Errorf("全部命中免费字符时积分 = %v, want 0", got)
	}
	if got := ComputeAudioCredits(rule, 110); got != 0.15 {
		t.Errorf("110 字符积分 = %v, want 0.15", got)
	}
	// 不足最低积分时按最低积分收取。
	if got := ComputeAudioCredits(rule, 11); got != 0.01 {
		t.Errorf("11 字符积分 = %v, want 0.01", got)
	}
}
