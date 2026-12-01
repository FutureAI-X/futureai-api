package model

import "testing"

func TestValidateAudioCreditRule(t *testing.T) {
	rule := &AudioCreditRule{
		ModelID:            1,
		BillingMode:        AudioBillingModePerCharacter,
		CreditsPer10KChars: 15,
		Status:             1,
	}
	if err := ValidateAudioCreditRule(rule); err != nil {
		t.Fatalf("合法规则不应报错: %v", err)
	}

	cases := []struct {
		name   string
		mutate func(*AudioCreditRule)
	}{
		{"负单价", func(r *AudioCreditRule) { r.CreditsPer10KChars = -1 }},
		{"非法模式", func(r *AudioCreditRule) { r.BillingMode = "per_second" }},
		{"单价精度", func(r *AudioCreditRule) { r.CreditsPer10KChars = 0.0001 }},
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
		BillingMode:        AudioBillingModePerCharacter,
		CreditsPer10KChars: 15,
	}
	if got := ComputeAudioCredits(rule, 0); got != 0 {
		t.Errorf("空文本积分 = %v, want 0", got)
	}
	if got := ComputeAudioCredits(rule, 100); got != 0.15 {
		t.Errorf("100 字符积分 = %v, want 0.15", got)
	}
	if got := ComputeAudioCredits(rule, 1000); got != 1.5 {
		t.Errorf("1000 字符积分 = %v, want 1.5", got)
	}
	if got := ComputeAudioCredits(rule, 1); got != 0.002 {
		t.Errorf("1 字符积分 = %v, want 0.002", got)
	}
}
