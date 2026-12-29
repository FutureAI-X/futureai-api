package storage

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/FutureAI-X/futureai-api/common"
	"github.com/tencentyun/cos-go-sdk-v5"
)

const (
	// 腾讯云 COS 的配置项。桶地址形如
	// https://examplebucket-1250000000.cos.ap-guangzhou.myqcloud.com
	tencentCOSBucketURLEnv = "TENCENT_COS_BUCKET_URL"
	// 可选：上传专用桶地址（如 COS 全球加速域名）。为空时与 BucketURL 共用。
	// 文件记录与签名下载地址始终使用 BucketURL，只有 PUT 上传走这个地址，
	// 用于「服务器在海外、用户在国内」时只对上传流量使用加速，避免下载也产生加速费。
	tencentCOSUploadBucketURLEnv = "TENCENT_COS_UPLOAD_BUCKET_URL"
	tencentCOSSecretIDEnv        = "TENCENT_COS_SECRET_ID"
	tencentCOSSecretKeyEnv       = "TENCENT_COS_SECRET_KEY"

	// defaultPresignTTL 调用方未指定时的预签名有效期
	defaultPresignTTL = 5 * time.Minute
)

// TencentCOSConfig 腾讯云 COS 客户端配置。
type TencentCOSConfig struct {
	BucketURL string
	// UploadBucketURL 可选，仅供上传使用（PUT）。为空时与 BucketURL 相同。
	UploadBucketURL string
	SecretID        string
	SecretKey       string
	// Transport 可选，测试或特殊网络环境可注入；
	// 默认复用进程级出站 Transport，保证连接池共享与 SSRF 防护。
	Transport http.RoundTripper
}

// 编译期确认实现完整
var _ Store = (*TencentCOS)(nil)

// TencentCOS 腾讯云 COS 实现。
type TencentCOS struct {
	bucketURL  string
	bucketName string
	secretID   string
	secretKey  string
	client     *cos.Client
	// uploadClient 上传专用客户端（指向 UploadBucketURL）；未单独配置时与 client 相同。
	uploadClient *cos.Client
}

// NewTencentCOS 创建 COS 客户端。
func NewTencentCOS(cfg TencentCOSConfig) (*TencentCOS, error) {
	bucketURL := strings.TrimRight(strings.TrimSpace(cfg.BucketURL), "/")
	if bucketURL == "" {
		return nil, fmt.Errorf("%w: %s 未配置", ErrNotConfigured, tencentCOSBucketURLEnv)
	}

	u, err := url.Parse(bucketURL)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return nil, fmt.Errorf("%w: %s 不是合法的 http(s) 地址", ErrNotConfigured, tencentCOSBucketURLEnv)
	}

	secretID := strings.TrimSpace(cfg.SecretID)
	secretKey := strings.TrimSpace(cfg.SecretKey)
	if secretID == "" || secretKey == "" {
		return nil, fmt.Errorf("%w: %s / %s 未配置", ErrNotConfigured, tencentCOSSecretIDEnv, tencentCOSSecretKeyEnv)
	}

	// POST Object policy 需要桶名；标准 COS 域名形如
	// <bucket>.cos.<region>.myqcloud.com，取第一个标签即可。
	// 自定义域名时留空，媒体上传的 PresignPost 会明确报错，不影响现有图片功能。
	bucketName := ""
	var ciURL *url.URL
	host := u.Hostname()
	if i := strings.Index(host, ".cos."); i > 0 {
		bucketName = host[:i]
		if parsed, parseErr := url.Parse(strings.Replace(bucketURL, ".cos.", ".ci.", 1)); parseErr == nil {
			ciURL = parsed
		}
	}

	transport := cfg.Transport
	if transport == nil {
		// 复用共享 Transport：SDK 的签名层只包裹 RoundTripper，
		// 底层连接池仍由它管理，避免每次上传都重新握手。
		//
		// 用可信端点客户端而不是通用出站客户端：腾讯云主机会把 COS 桶域名
		// 解析到 169.254.0.0/16 走内网直连，通用客户端的 SSRF 拦截会拒绝它。
		// 桶地址来自环境变量或 files.service_address，不是用户输入。
		transport = common.TrustedEndpointHTTPClient().Transport
	}

	authTransport := &cos.AuthorizationTransport{
		SecretID:  secretID,
		SecretKey: secretKey,
		Transport: transport,
	}
	client := cos.NewClient(&cos.BaseURL{BucketURL: u, CIURL: ciURL}, &http.Client{
		Transport: authTransport,
	})

	uploadClient := client
	if uploadURLStr := strings.TrimRight(strings.TrimSpace(cfg.UploadBucketURL), "/"); uploadURLStr != "" && uploadURLStr != bucketURL {
		uploadURL, err := url.Parse(uploadURLStr)
		if err != nil || (uploadURL.Scheme != "http" && uploadURL.Scheme != "https") || uploadURL.Host == "" {
			return nil, fmt.Errorf("%w: %s 不是合法的 http(s) 地址", ErrNotConfigured, tencentCOSUploadBucketURLEnv)
		}
		// 上传客户端只用于 PUT，不需要桶名 / 万象域名。
		uploadClient = cos.NewClient(&cos.BaseURL{BucketURL: uploadURL}, &http.Client{
			Transport: authTransport,
		})
	}

	return &TencentCOS{
		bucketURL:    bucketURL,
		bucketName:   bucketName,
		secretID:     secretID,
		secretKey:    secretKey,
		client:       client,
		uploadClient: uploadClient,
	}, nil
}

// newTencentCOSFromEnv 从环境变量构造 COS 客户端。
// serviceAddress 优先（读取历史记录时按记录里的桶地址签 URL）；
// 只有写入路径（serviceAddress 为空）才读取上传专用地址。
func newTencentCOSFromEnv(serviceAddress string) (Store, error) {
	bucketURL := strings.TrimSpace(serviceAddress)
	uploadBucketURL := ""
	if bucketURL == "" {
		bucketURL = strings.TrimSpace(os.Getenv(tencentCOSBucketURLEnv))
		uploadBucketURL = strings.TrimSpace(os.Getenv(tencentCOSUploadBucketURLEnv))
	}

	return NewTencentCOS(TencentCOSConfig{
		BucketURL:       bucketURL,
		UploadBucketURL: uploadBucketURL,
		SecretID:        os.Getenv(tencentCOSSecretIDEnv),
		SecretKey:       os.Getenv(tencentCOSSecretKeyEnv),
	})
}

// ServiceType 实现 Store
func (s *TencentCOS) ServiceType() string {
	return ServiceTencentCOS
}

// ServiceAddress 实现 Store
func (s *TencentCOS) ServiceAddress() string {
	return s.bucketURL
}

// Upload 上传对象。
// 不设置单对象 ACL：让对象继承桶策略，避免逐对象 ACL 命中条数限制，
// 也避免把「私有桶」的假设写死在代码里。
func (s *TencentCOS) Upload(ctx context.Context, key string, data []byte, contentType string) error {
	return s.UploadReader(ctx, key, bytes.NewReader(data), int64(len(data)), contentType)
}

// UploadReader 从 reader 流式上传对象。
//
// COS SDK 的 Put 接受 io.Reader；ContentLength 必须给出，否则 SDK 会退化成
// 分块传输或拒绝请求。调用方需保证 size 与实际可读字节数一致。
// 配置了 UploadBucketURL 时走上传专用客户端（如全球加速域名）。
func (s *TencentCOS) UploadReader(ctx context.Context, key string, r io.Reader, size int64, contentType string) error {
	_, err := s.uploadClient.Object.Put(ctx, key, r, &cos.ObjectPutOptions{
		ObjectPutHeaderOptions: &cos.ObjectPutHeaderOptions{
			ContentType:   contentType,
			ContentLength: size,
		},
	})
	if err != nil {
		return fmt.Errorf("COS 上传失败: %w", err)
	}
	return nil
}

// Delete 删除对象。
// 对象不存在（404）视为成功：清理任务可能因为上次请求超时等原因重复删除，
// 把它当失败会让这条记录永远清不掉。
func (s *TencentCOS) Delete(ctx context.Context, key string) error {
	key = strings.TrimLeft(strings.TrimSpace(key), "/")
	if key == "" {
		return fmt.Errorf("缺少 file_key")
	}

	if _, err := s.client.Object.Delete(ctx, key); err != nil {
		if cos.IsNotFoundError(err) {
			return nil
		}
		return fmt.Errorf("COS 删除失败: %w", err)
	}
	return nil
}

// PresignGet 生成临时下载地址。
// 签名在本地完成，不产生额外网络请求；读取接口拿到后立即代理。
func (s *TencentCOS) PresignGet(ctx context.Context, key string, ttl time.Duration) (string, error) {
	if strings.TrimSpace(key) == "" {
		return "", fmt.Errorf("缺少 file_key")
	}
	if ttl <= 0 {
		ttl = defaultPresignTTL
	}

	u, err := s.client.Object.GetPresignedURL(
		ctx, http.MethodGet, key, s.secretID, s.secretKey, ttl, nil,
	)
	if err != nil {
		return "", fmt.Errorf("COS 预签名失败: %w", err)
	}
	return u.String(), nil
}

// ObjectURL 返回对象的规范地址（私有桶下不可匿名访问）。
func (s *TencentCOS) ObjectURL(key string) string {
	return s.bucketURL + "/" + strings.TrimLeft(key, "/")
}
