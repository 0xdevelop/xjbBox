package xjb_cloud_store

import (
	"errors"
	"testing"

	"github.com/0xdevelop/xjbBox/xjb_cloud_store/xjb_cloud_store_common"
)

// 一份各字段齐全的 S3 基准配置，单测里按需置空某字段以验证校验逻辑。
func fullS3Config() xjb_cloud_store_common.XJBCloudStoreConfig {
	return xjb_cloud_store_common.XJBCloudStoreConfig{
		Provider:        xjb_cloud_store_common.XJBCloudStoreProvider_AWS_S3,
		Endpoint:        "https://s3.us-east-1.amazonaws.com",
		Region:          "us-east-1",
		AccessKeyID:     "AKIATEST",
		AccessKeySecret: "secret",
		Bucket:          "test-bucket",
	}
}

// TestNewXJBCloudStore_UnsupportedProvider 未知 / 空 provider 必须显式拒绝，不静默返回 nil。
func TestNewXJBCloudStore_UnsupportedProvider(t *testing.T) {
	for _, p := range []xjb_cloud_store_common.XJBCloudStoreProvider{"", "azure", "gcs"} {
		cfg := fullS3Config()
		cfg.Provider = p
		store, err := NewXJBCloudStore(cfg)
		if !errors.Is(err, xjb_cloud_store_common.ErrXJBCloudStoreProviderUnsupported) {
			t.Fatalf("provider=%q want ErrXJBCloudStoreProviderUnsupported, got err=%v", p, err)
		}
		if store != nil {
			t.Fatalf("provider=%q want nil store on error, got %v", p, store)
		}
	}
}

// TestNewXJBCloudStore_MissingConnInfo 连接信息任一缺失都必须在构造时立即报对应错误，绝不兜底。
func TestNewXJBCloudStore_MissingConnInfo(t *testing.T) {
	tests := []struct {
		name    string
		mutate  func(*xjb_cloud_store_common.XJBCloudStoreConfig)
		wantErr error
	}{
		{"缺 endpoint", func(c *xjb_cloud_store_common.XJBCloudStoreConfig) { c.Endpoint = "" }, xjb_cloud_store_common.ErrXJBCloudStoreEndpointRequired},
		{"缺 access key id", func(c *xjb_cloud_store_common.XJBCloudStoreConfig) { c.AccessKeyID = "" }, xjb_cloud_store_common.ErrXJBCloudStoreAccessKeyIDRequired},
		{"缺 access key secret", func(c *xjb_cloud_store_common.XJBCloudStoreConfig) { c.AccessKeySecret = "" }, xjb_cloud_store_common.ErrXJBCloudStoreAccessKeySecretRequired},
		{"缺 bucket", func(c *xjb_cloud_store_common.XJBCloudStoreConfig) { c.Bucket = "" }, xjb_cloud_store_common.ErrXJBCloudStoreBucketRequired},
		{"S3 缺 region", func(c *xjb_cloud_store_common.XJBCloudStoreConfig) { c.Region = "" }, xjb_cloud_store_common.ErrXJBCloudStoreRegionRequired},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg := fullS3Config()
			tt.mutate(&cfg)
			store, err := NewXJBCloudStore(cfg)
			if !errors.Is(err, tt.wantErr) {
				t.Fatalf("want %v, got %v", tt.wantErr, err)
			}
			if store != nil {
				t.Fatalf("want nil store on error, got %v", store)
			}
		})
	}
}

// TestNewXJBCloudStore_S3OK 完整 S3 配置应构造成功，且句柄报告正确的后端与桶名（构造不发起网络）。
func TestNewXJBCloudStore_S3OK(t *testing.T) {
	store, err := NewXJBCloudStore(fullS3Config())
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got := store.Provider(); got != xjb_cloud_store_common.XJBCloudStoreProvider_AWS_S3 {
		t.Fatalf("provider want aws_s3, got %q", got)
	}
	if got := store.Bucket(); got != "test-bucket" {
		t.Fatalf("bucket want test-bucket, got %q", got)
	}
}

// TestNewXJBCloudStore_OSSOK 完整 OSS 配置应构造成功；OSS 不使用 Region，缺省也不应报错。
func TestNewXJBCloudStore_OSSOK(t *testing.T) {
	cfg := fullS3Config()
	cfg.Provider = xjb_cloud_store_common.XJBCloudStoreProvider_AliYun_Oss
	cfg.Endpoint = "https://oss-cn-hangzhou.aliyuncs.com"
	cfg.Region = "" // OSS 忽略 region
	store, err := NewXJBCloudStore(cfg)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got := store.Provider(); got != xjb_cloud_store_common.XJBCloudStoreProvider_AliYun_Oss {
		t.Fatalf("provider want aliyun_oss, got %q", got)
	}
	if got := store.Bucket(); got != "test-bucket" {
		t.Fatalf("bucket want test-bucket, got %q", got)
	}
}
