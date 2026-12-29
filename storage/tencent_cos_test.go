package storage

import (
	"context"
	"errors"
	"hash/crc64"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"
)

func newTestCOS(t *testing.T, bucketURL string, transport http.RoundTripper) *TencentCOS {
	t.Helper()
	store, err := NewTencentCOS(TencentCOSConfig{
		BucketURL: bucketURL,
		SecretID:  "test-secret-id",
		SecretKey: "test-secret-key",
		Transport: transport,
	})
	if err != nil {
		t.Fatalf("创建 COS 客户端失败: %v", err)
	}
	return store
}

func TestTencentCOSUpload(t *testing.T) {
	png := []byte{0x89, 'P', 'N', 'G', 0x0D, 0x0A, 0x1A, 0x0A, 1, 2, 3}

	var (
		gotMethod string
		gotPath   string
		gotType   string
		gotBody   []byte
		gotAuth   string
	)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotMethod = r.Method
		gotPath = r.URL.Path
		gotType = r.Header.Get("Content-Type")
		gotAuth = r.Header.Get("Authorization")
		gotBody, _ = io.ReadAll(r.Body)

		// SDK 会在 2xx 响应上校验 x-cos-hash-crc64ecma，
		// 假服务端必须返回与上传内容一致的 CRC64-ECMA。
		hash := crc64.New(crc64.MakeTable(crc64.ECMA))
		_, _ = hash.Write(gotBody)
		w.Header().Set("x-cos-hash-crc64ecma", strconv.FormatUint(hash.Sum64(), 10))
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	store := newTestCOS(t, srv.URL, srv.Client().Transport)
	if err := store.Upload(context.Background(), "png/file_abc.png", png, "image/png"); err != nil {
		t.Fatalf("上传失败: %v", err)
	}

	if gotMethod != http.MethodPut {
		t.Errorf("方法 = %s, want PUT", gotMethod)
	}
	if gotPath != "/png/file_abc.png" {
		t.Errorf("路径 = %s, want /png/file_abc.png", gotPath)
	}
	if gotType != "image/png" {
		t.Errorf("Content-Type = %s, want image/png", gotType)
	}
	if string(gotBody) != string(png) {
		t.Errorf("上传内容与源数据不一致: %q", gotBody)
	}
	if gotAuth == "" {
		t.Error("请求缺少 Authorization，签名层未生效")
	}
}

func TestTencentCOSUploadPropagatesError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusForbidden)
		_, _ = w.Write([]byte(`<Error><Code>AccessDenied</Code></Error>`))
	}))
	defer srv.Close()

	store := newTestCOS(t, srv.URL, srv.Client().Transport)
	err := store.Upload(context.Background(), "png/file_abc.png", []byte{1}, "image/png")
	if err == nil {
		t.Fatal("上游返回 403 时应返回错误")
	}
}

func TestTencentCOSDelete(t *testing.T) {
	var (
		gotMethod string
		gotPath   string
		gotAuth   string
	)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotMethod = r.Method
		gotPath = r.URL.Path
		gotAuth = r.Header.Get("Authorization")
		w.WriteHeader(http.StatusNoContent)
	}))
	defer srv.Close()

	store := newTestCOS(t, srv.URL, srv.Client().Transport)
	if err := store.Delete(context.Background(), "/png/file_abc.png"); err != nil {
		t.Fatalf("删除失败: %v", err)
	}

	if gotMethod != http.MethodDelete {
		t.Errorf("方法 = %s, want DELETE", gotMethod)
	}
	if gotPath != "/png/file_abc.png" {
		t.Errorf("路径 = %s, want /png/file_abc.png", gotPath)
	}
	if gotAuth == "" {
		t.Error("请求缺少 Authorization，签名层未生效")
	}
}

func TestTencentCOSDeleteNotFoundIsSuccess(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNotFound)
		_, _ = w.Write([]byte(`<Error><Code>NoSuchKey</Code><Message>not found</Message></Error>`))
	}))
	defer srv.Close()

	store := newTestCOS(t, srv.URL, srv.Client().Transport)
	if err := store.Delete(context.Background(), "png/missing.png"); err != nil {
		t.Errorf("对象不存在应视为删除成功，实际返回: %v", err)
	}
}

func TestTencentCOSDeletePropagatesError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusForbidden)
		_, _ = w.Write([]byte(`<Error><Code>AccessDenied</Code></Error>`))
	}))
	defer srv.Close()

	store := newTestCOS(t, srv.URL, srv.Client().Transport)
	if err := store.Delete(context.Background(), "png/file_abc.png"); err == nil {
		t.Error("上游返回 403 时应返回错误")
	}
}

func TestTencentCOSDeleteRejectsEmptyKey(t *testing.T) {
	store := newTestCOS(t, "https://examplebucket-1250000000.cos.ap-guangzhou.myqcloud.com", nil)
	if err := store.Delete(context.Background(), "  "); err == nil {
		t.Error("空 key 应返回错误")
	}
}

func TestTencentCOSPresignGet(t *testing.T) {
	store := newTestCOS(t, "https://examplebucket-1250000000.cos.ap-guangzhou.myqcloud.com", nil)

	raw, err := store.PresignGet(context.Background(), "png/file_abc.png", 5*time.Minute)
	if err != nil {
		t.Fatalf("预签名失败: %v", err)
	}

	u, err := url.Parse(raw)
	if err != nil {
		t.Fatalf("预签名地址无法解析: %v", err)
	}
	if u.Scheme != "https" || u.Host != "examplebucket-1250000000.cos.ap-guangzhou.myqcloud.com" {
		t.Errorf("预签名地址主机异常: %s", raw)
	}
	if u.Path != "/png/file_abc.png" {
		t.Errorf("预签名路径 = %s, want /png/file_abc.png", u.Path)
	}

	q := u.Query()
	for _, key := range []string{"q-sign-algorithm", "q-signature", "q-key-time"} {
		if q.Get(key) == "" {
			t.Errorf("预签名参数缺少 %s: %s", key, raw)
		}
	}
}

func TestTencentCOSPresignGetRejectsEmptyKey(t *testing.T) {
	store := newTestCOS(t, "https://examplebucket-1250000000.cos.ap-guangzhou.myqcloud.com", nil)
	if _, err := store.PresignGet(context.Background(), "  ", time.Minute); err == nil {
		t.Error("空 file_key 应返回错误")
	}
}

func TestTencentCOSObjectURL(t *testing.T) {
	store := newTestCOS(t, "https://examplebucket-1250000000.cos.ap-guangzhou.myqcloud.com/", nil)

	want := "https://examplebucket-1250000000.cos.ap-guangzhou.myqcloud.com/png/file_abc.png"
	if got := store.ObjectURL("/png/file_abc.png"); got != want {
		t.Errorf("ObjectURL() = %q, want %q", got, want)
	}
	if store.ServiceType() != ServiceTencentCOS {
		t.Errorf("ServiceType() = %q", store.ServiceType())
	}
}

func TestNewTencentCOSValidation(t *testing.T) {
	cases := map[string]TencentCOSConfig{
		"缺少桶地址":        {SecretID: "id", SecretKey: "key"},
		"非法桶地址":        {BucketURL: "ftp://example.com", SecretID: "id", SecretKey: "key"},
		"非法上传桶地址":      {BucketURL: "https://example.com", UploadBucketURL: "ftp://bad.example.com", SecretID: "id", SecretKey: "key"},
		"缺少 SecretID":  {BucketURL: "https://example.com", SecretKey: "key"},
		"缺少 SecretKey": {BucketURL: "https://example.com", SecretID: "id"},
	}
	for name, cfg := range cases {
		t.Run(name, func(t *testing.T) {
			if _, err := NewTencentCOS(cfg); err == nil {
				t.Error("非法配置应返回错误")
			}
		})
	}
}

// 配置上传专用域名时：PUT 走上传域名，记录地址与签名下载仍用标准域名。
func TestTencentCOSUploadUsesUploadBucketURL(t *testing.T) {
	standardHits, uploadHits := 0, 0
	newServer := func(hits *int, status int, withCRC bool) *httptest.Server {
		return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			*hits++
			if withCRC {
				body, _ := io.ReadAll(r.Body)
				hash := crc64.New(crc64.MakeTable(crc64.ECMA))
				_, _ = hash.Write(body)
				w.Header().Set("x-cos-hash-crc64ecma", strconv.FormatUint(hash.Sum64(), 10))
			}
			w.WriteHeader(status)
		}))
	}
	standard := newServer(&standardHits, http.StatusInternalServerError, false)
	defer standard.Close()
	upload := newServer(&uploadHits, http.StatusOK, true)
	defer upload.Close()

	store, err := NewTencentCOS(TencentCOSConfig{
		BucketURL:       standard.URL,
		UploadBucketURL: upload.URL,
		SecretID:        "id",
		SecretKey:       "key",
		Transport:       http.DefaultTransport,
	})
	if err != nil {
		t.Fatalf("NewTencentCOS: %v", err)
	}

	if err := store.Upload(context.Background(), "result/image/file_abc.png", []byte{1, 2, 3}, "image/png"); err != nil {
		t.Fatalf("上传失败: %v", err)
	}
	if uploadHits != 1 || standardHits != 0 {
		t.Errorf("上传命中次数 = 上传域名 %d / 标准域名 %d, want 1 / 0", uploadHits, standardHits)
	}
	if store.ServiceAddress() != standard.URL {
		t.Errorf("ServiceAddress() = %q, want 标准域名 %q", store.ServiceAddress(), standard.URL)
	}

	signed, err := store.PresignGet(context.Background(), "result/image/file_abc.png", time.Minute)
	if err != nil {
		t.Fatalf("PresignGet: %v", err)
	}
	u, _ := url.Parse(signed)
	if u.Host != strings.TrimPrefix(standard.URL, "http://") {
		t.Errorf("签名地址主机 = %q, want 标准域名主机", u.Host)
	}
}

// 只有写入路径（serviceAddress 为空）才读取上传专用环境变量；
// 按历史记录里的 serviceAddress 重建存储时不应再带上传域名。
func TestFromEnvReadsUploadBucketURLOnlyForWrites(t *testing.T) {
	standard := "https://examplebucket-1250000000.cos.ap-chengdu.myqcloud.com"
	upload := "https://examplebucket-1250000000.cos.accelerate.myqcloud.com"
	t.Setenv(tencentCOSBucketURLEnv, standard)
	t.Setenv(tencentCOSUploadBucketURLEnv, upload)
	t.Setenv(tencentCOSSecretIDEnv, "id")
	t.Setenv(tencentCOSSecretKeyEnv, "key")

	store, err := FromEnv(ServiceTencentCOS, "")
	if err != nil {
		t.Fatalf("FromEnv: %v", err)
	}
	cosStore := store.(*TencentCOS)
	if cosStore.ServiceAddress() != standard {
		t.Errorf("ServiceAddress() = %q, want %q", cosStore.ServiceAddress(), standard)
	}
	if cosStore.uploadClient == cosStore.client {
		t.Error("配置上传域名时 uploadClient 应与 client 分离")
	}

	// 读取历史记录：传入记录里的标准地址 → 上传域名不生效
	readStore, err := FromEnv(ServiceTencentCOS, standard)
	if err != nil {
		t.Fatalf("FromEnv(record): %v", err)
	}
	readCOS := readStore.(*TencentCOS)
	if readCOS.uploadClient != readCOS.client {
		t.Error("按记录地址重建时不应使用上传专用域名")
	}
}

func TestFromEnv(t *testing.T) {
	t.Setenv(tencentCOSBucketURLEnv, "https://examplebucket-1250000000.cos.ap-guangzhou.myqcloud.com")
	t.Setenv(tencentCOSSecretIDEnv, "id")
	t.Setenv(tencentCOSSecretKeyEnv, "key")

	store, err := FromEnv(ServiceTencentCOS, "")
	if err != nil {
		t.Fatalf("FromEnv 失败: %v", err)
	}
	if store.ServiceType() != ServiceTencentCOS {
		t.Errorf("ServiceType() = %q", store.ServiceType())
	}

	// serviceAddress 优先于环境变量
	store, err = FromEnv(ServiceTencentCOS, "https://other-1250000000.cos.ap-beijing.myqcloud.com")
	if err != nil {
		t.Fatalf("FromEnv 失败: %v", err)
	}
	if store.ServiceAddress() != "https://other-1250000000.cos.ap-beijing.myqcloud.com" {
		t.Errorf("ServiceAddress() = %q", store.ServiceAddress())
	}
}

func TestFromEnvMissingSecret(t *testing.T) {
	t.Setenv(tencentCOSBucketURLEnv, "https://examplebucket-1250000000.cos.ap-guangzhou.myqcloud.com")
	t.Setenv(tencentCOSSecretIDEnv, "id")
	t.Setenv(tencentCOSSecretKeyEnv, "")

	_, err := FromEnv(ServiceTencentCOS, "")
	if !errors.Is(err, ErrNotConfigured) {
		t.Errorf("err = %v, want ErrNotConfigured", err)
	}
}

func TestFromEnvUnsupportedService(t *testing.T) {
	_, err := FromEnv("SOME_OTHER_STORAGE", "")
	if !errors.Is(err, ErrNotSupported) {
		t.Errorf("err = %v, want ErrNotSupported", err)
	}
}

func TestFromEnvServiceTypeIsCaseInsensitive(t *testing.T) {
	t.Setenv(tencentCOSSecretIDEnv, "id")
	t.Setenv(tencentCOSSecretKeyEnv, "key")

	store, err := FromEnv(strings.ToLower(ServiceTencentCOS), "https://examplebucket-1250000000.cos.ap-guangzhou.myqcloud.com")
	if err != nil {
		t.Fatalf("小写服务类型应被接受: %v", err)
	}
	if store.ServiceType() != ServiceTencentCOS {
		t.Errorf("ServiceType() = %q", store.ServiceType())
	}
}
