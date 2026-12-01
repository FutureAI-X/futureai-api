package supplier

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/FutureAI-X/futureai-api/common"
)

func newTestDeepSeek(t *testing.T, handler http.HandlerFunc) (*deepSeek, func()) {
	t.Helper()
	srv := httptest.NewServer(handler)
	common.SetLongOutboundClientForTest(srv.Client())
	cleanup := func() {
		common.SetLongOutboundClientForTest(nil)
		srv.Close()
	}
	return newDeepSeek(Config{BaseURL: srv.URL, APIKey: "test-key"}), cleanup
}

func TestDeepSeekTTSSuccess(t *testing.T) {
	var gotPath, gotAuth string
	var gotBody map[string]interface{}

	d, cleanup := newTestDeepSeek(t, func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		gotAuth = r.Header.Get("Authorization")
		if err := json.NewDecoder(r.Body).Decode(&gotBody); err != nil {
			t.Errorf("解析请求体失败: %v", err)
		}
		w.Header().Set("Content-Type", "audio/wav")
		_, _ = io.WriteString(w, "RIFF....WAVEdata")
	})
	defer cleanup()

	resp := d.TTS(context.Background(), TTSRequest{
		Input:          "你好",
		VendorVoiceID:  "stella",
		Format:         "wav",
		FilterMarkdown: true,
	})
	if resp.Code != "success" {
		t.Fatalf("Code = %q, want success (kind=%q reason=%q)", resp.Code, resp.FailureKind, resp.FailureReason)
	}
	if resp.Audio == nil {
		t.Fatal("Audio 为空")
	}
	body, _ := io.ReadAll(resp.Audio)
	_ = resp.Audio.Close()
	if string(body) != "RIFF....WAVEdata" {
		t.Errorf("音频内容 = %q", body)
	}
	if gotPath != "/v1/tools/tts" {
		t.Errorf("path = %q, want /v1/tools/tts", gotPath)
	}
	if gotAuth != "Bearer test-key" {
		t.Errorf("Authorization = %q", gotAuth)
	}
	if gotBody["text"] != "你好" || gotBody["voice_id"] != "stella" ||
		gotBody["format"] != "wav" || gotBody["filter_markdown"] != true {
		t.Errorf("上游请求体 = %v", gotBody)
	}
}

func TestDeepSeekTTSErrorMapping(t *testing.T) {
	cases := []struct {
		name       string
		status     int
		body       string
		wantReason string
		wantKind   string
	}{
		{
			name:       "内容审核",
			status:     http.StatusBadRequest,
			body:       `{"error":{"message":"Content Exists Risk"}}`,
			wantReason: FailureReasonContentPolicy,
			wantKind:   FailureRejected,
		},
		{
			name:       "参数错误",
			status:     http.StatusBadRequest,
			body:       `{"error":{"message":"bad request"}}`,
			wantReason: FailureReasonInvalidParameter,
			wantKind:   FailureRejected,
		},
		{
			name:       "并发超限",
			status:     http.StatusTooManyRequests,
			body:       `{"error":{"message":"too many requests"}}`,
			wantReason: FailureReasonServiceUnavailable,
			wantKind:   FailureRejected,
		},
		{
			name:       "服务繁忙",
			status:     http.StatusServiceUnavailable,
			body:       `{"error":{"message":"busy"}}`,
			wantReason: FailureReasonServiceUnavailable,
			wantKind:   FailureRejected,
		},
		{
			name:       "合成超时",
			status:     http.StatusGatewayTimeout,
			body:       `{"error":{"message":"timeout"}}`,
			wantReason: FailureReasonGenerationTimeout,
			wantKind:   FailureRejected,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			d, cleanup := newTestDeepSeek(t, func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(tc.status)
				_, _ = io.WriteString(w, tc.body)
			})
			defer cleanup()

			resp := d.TTS(context.Background(), TTSRequest{Input: "x"})
			if resp.Code != "fail" {
				t.Fatalf("Code = %q, want fail", resp.Code)
			}
			if resp.FailureKind != tc.wantKind || resp.FailureReason != tc.wantReason {
				t.Errorf("kind=%q reason=%q, want kind=%q reason=%q",
					resp.FailureKind, resp.FailureReason, tc.wantKind, tc.wantReason)
			}
		})
	}
}

func TestDeepSeekTTSRejectsNonAudioSuccess(t *testing.T) {
	d, cleanup := newTestDeepSeek(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"error":"not audio"}`)
	})
	defer cleanup()

	resp := d.TTS(context.Background(), TTSRequest{Input: "x"})
	if resp.Code != "fail" || resp.FailureKind != FailureRejected {
		t.Fatalf("resp = %+v, want rejected fail", resp)
	}
	if !strings.Contains(fmt.Sprint(resp.Message), "not audio") {
		t.Errorf("Message = %q", resp.Message)
	}
}

func TestDeepSeekTaskQueryStaysProcessing(t *testing.T) {
	d := newDeepSeek(Config{})
	resp := d.TaskQuery(context.Background(), `{"streaming":true}`)
	if resp.Status != "processing" {
		t.Errorf("Status = %q, want processing", resp.Status)
	}
}
