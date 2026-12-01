package controller

import (
	"bytes"
	"encoding/binary"
	"testing"

	"github.com/FutureAI-X/futureai-api/model"
	"github.com/FutureAI-X/futureai-api/supplier"
)

func testWAVBytes(dataSize int) []byte {
	buf := new(bytes.Buffer)
	buf.WriteString("RIFF")
	_ = binary.Write(buf, binary.LittleEndian, uint32(36+dataSize))
	buf.WriteString("WAVE")
	buf.WriteString("fmt ")
	_ = binary.Write(buf, binary.LittleEndian, uint32(16))
	_ = binary.Write(buf, binary.LittleEndian, uint16(1))     // PCM
	_ = binary.Write(buf, binary.LittleEndian, uint16(1))     // mono
	_ = binary.Write(buf, binary.LittleEndian, uint32(24000)) // sample rate
	_ = binary.Write(buf, binary.LittleEndian, uint32(48000)) // byte rate
	_ = binary.Write(buf, binary.LittleEndian, uint16(2))     // block align
	_ = binary.Write(buf, binary.LittleEndian, uint16(16))    // bits
	buf.WriteString("data")
	_ = binary.Write(buf, binary.LittleEndian, uint32(dataSize))
	buf.Write(make([]byte, dataSize))
	return buf.Bytes()
}

func TestWAVDurationMS(t *testing.T) {
	data := testWAVBytes(96000) // 2 秒
	got, err := wavDurationMS(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatalf("解析失败: %v", err)
	}
	if got != 2000 {
		t.Errorf("duration = %d, want 2000", got)
	}
}

func TestWAVDurationMSRejectsNonWAV(t *testing.T) {
	if _, err := wavDurationMS(bytes.NewReader([]byte("not a wav file")), 14); err == nil {
		t.Fatal("非 WAV 应报错")
	}
}

func TestComputeAudioBilling(t *testing.T) {
	rule := &model.AudioCreditRule{
		ID:                1,
		BillingMode:       model.AudioBillingModePerCharacter,
		CreditsPer1KChars: 1.5,
		MinCredits:        0.01,
		FreeChars:         10,
	}
	res, err := computeAudioBilling(rule, 110, "cjk_weighted")
	if err != nil {
		t.Fatalf("计费失败: %v", err)
	}
	if res.Total != 0.15 {
		t.Errorf("Total = %v, want 0.15", res.Total)
	}
	if res.Snapshot.BillableChars != 110 || res.Snapshot.CountMode != "cjk_weighted" {
		t.Errorf("Snapshot = %+v", res.Snapshot)
	}
}

func TestTTSFailureText(t *testing.T) {
	cases := []struct {
		name string
		resp supplier.TTSResponse
		code string
	}{
		{"内容审核", supplier.TTSResponse{FailureKind: supplier.FailureRejected, FailureReason: supplier.FailureReasonContentPolicy}, "content_policy_violation"},
		{"超时", supplier.TTSResponse{FailureKind: supplier.FailureRejected, FailureReason: supplier.FailureReasonGenerationTimeout}, "generation_timeout"},
		{"未知", supplier.TTSResponse{FailureKind: supplier.FailureUnknown}, "submit_timeout"},
		{"上游失败", supplier.TTSResponse{FailureKind: supplier.FailureRejected, FailureReason: supplier.FailureReasonUpstreamFailed}, "upstream_failed"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			code, message := ttsFailureText(tc.resp)
			if code != tc.code {
				t.Errorf("code = %q, want %q", code, tc.code)
			}
			if message == "" {
				t.Error("message 不能为空")
			}
		})
	}
}
