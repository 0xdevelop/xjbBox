// Package xjb_api_auth_config defines Auth configuration loaded by config.
package xjb_api_auth_config

import (
	"errors"
	"net/mail"
	"regexp"
	"strings"

	"github.com/0xdevelop/xjbBox/xjb_api_services/xjb_api_auth/xjb_api_auth_bridge"
	"github.com/0xdevelop/xjbBox/xjb_log"
)

var (
	CurrentCfgAuth *XJBAPIAuthConfig
)

// EmailProviderResend 是当前唯一支持的邮件供应商取值。
const EmailProviderResend = "resend"

// 鉴权类型取值；未来新增类型在此常量组扩展并在门禁分发处加分支。
//
//	jwt    —— self-issuer：本服务自签自验、持 session 库表（缺省形态）；
//	bridge —— 身份桥接：令牌由外部 IdP 签发，本服务用 IdP 公钥本地验签，
//	          并在本地管理这批外部令牌（登出吊销——IdP 的 logout 只吊销它那侧的
//	          refresh token，access token 在本地验签下仍有效到自然过期，
//	          这一段只有本服务自己能拦）。
const (
	AuthTypeJWT    = "jwt"
	AuthTypeBridge = "bridge"
)

type XJBAPIAuthConfig struct {
	Enabled      *bool                         `yaml:"enabled" json:"enabled" toml:"enabled" comment:"统一准入门禁开关；缺省 true（fail-closed）；false=门禁放行不提供身份，依赖身份的方法不可用"`
	AuthType     string                        `yaml:"auth_type" json:"auth_type" toml:"auth_type" comment:"鉴权类型；缺省 jwt（自签发），bridge=验外部 IdP 签发的令牌；非法值使全部受保护方法拒绝"`
	APIKeyPrefix string                        `yaml:"api_key_prefix" json:"api_key_prefix" toml:"api_key_prefix" comment:"API key 明文前缀；缺省 key_。小写字母、数字、下划线，以 _ 结尾，最长 12。改动后旧前缀的 key 全部失效"`
	Email        *XJBAPIAuthConfigEmail        `yaml:"email" json:"email" toml:"email" comment:"Email delivery configuration"`
	Verification *XJBAPIAuthConfigVerification `yaml:"verification" json:"verification" toml:"verification" comment:"Verification code policy"`
	Session      *XJBAPIAuthConfigSession      `yaml:"session" json:"session" toml:"session" comment:"JWT and refresh session policy"`
	Bridge       *XJBAPIAuthConfigBridge       `yaml:"bridge" json:"bridge" toml:"bridge" comment:"bridge 形态配置（auth_type=bridge 时必填）"`
}

type XJBAPIAuthConfigBridge struct {
	Issuer            string   `yaml:"issuer" json:"issuer" toml:"issuer" comment:"IdP 标识（记录用途）"`
	AllowedAlgs       []string `yaml:"allowed_algs" json:"allowed_algs" toml:"allowed_algs" comment:"验签算法白名单；缺省 [ES256]；禁 none 与空串（fail-closed，防降级）"`
	PublicKeyPath     string   `yaml:"public_key_path" json:"public_key_path" toml:"public_key_path" comment:"IdP 公钥 PEM 文件路径（PKIX，P-256）；bridge 形态必填"`
	LeewaySeconds     int      `yaml:"leeway_seconds" json:"leeway_seconds" toml:"leeway_seconds" comment:"时钟偏移容忍秒数；缺省 60"`
	RevocationEnabled *bool    `yaml:"revocation_enabled" json:"revocation_enabled" toml:"revocation_enabled" comment:"本地登出吊销开关；缺省 true"`
	// RevocationStore 保存登出记录，由宿主在代码里传入，不来自配置文件。单进程可用 NewMemoryRevocationStore，
	// 多实例部署要用共享存储实现。为空时只验签，登出后的令牌在过期前仍可用。
	RevocationStore         xjb_api_auth_bridge.XJBAPIAuthBridgeRevocationStore `yaml:"-" json:"-" toml:"-"`
	RevocationMaxTTLSeconds int                                                 `yaml:"revocation_max_ttl_seconds" json:"revocation_max_ttl_seconds" toml:"revocation_max_ttl_seconds" comment:"吊销记录保留秒数，应 >= IdP access token 最长寿命；缺省 86400"`
}

type XJBAPIAuthConfigEmail struct {
	Enabled             *bool  `yaml:"enabled,omitempty" json:"enabled,omitempty" toml:"enabled,omitempty" comment:"邮件发送开关；false 不发送；配置未齐全时仅日志提示；完整配置未写开关时发送。验证码 INFO 日志不受此开关影响"`
	Provider            string `yaml:"provider" json:"provider" toml:"provider"`
	APIKey              string `yaml:"api_key" json:"api_key" toml:"api_key"`
	From                string `yaml:"from" json:"from" toml:"from"`
	ReplyTo             string `yaml:"reply_to" json:"reply_to" toml:"reply_to"`
	ProductName         string `yaml:"product_name" json:"product_name" toml:"product_name"`
	VerificationSubject string `yaml:"verification_subject" json:"verification_subject" toml:"verification_subject"`
}

type XJBAPIAuthConfigVerification struct {
	CodeTTLSeconds      int  `yaml:"code_ttl_seconds" json:"code_ttl_seconds" toml:"code_ttl_seconds"`
	MaxAttempts         int  `yaml:"max_attempts" json:"max_attempts" toml:"max_attempts"`
	SendIntervalSeconds *int `yaml:"send_interval_seconds,omitempty" json:"send_interval_seconds,omitempty" toml:"send_interval_seconds,omitempty" comment:"连续请求交付的冷却秒数，正整数"`
	// Legacy migration alias, unrelated to the Resend provider; new defaults emit only SendIntervalSeconds.
	ResendIntervalSeconds *int   `yaml:"resend_interval_seconds,omitempty" json:"resend_interval_seconds,omitempty" toml:"resend_interval_seconds,omitempty" comment:"旧 send_interval_seconds 别名；同时配置时必须相等"`
	HourlySendLimit       int    `yaml:"hourly_send_limit" json:"hourly_send_limit" toml:"hourly_send_limit"`
	CodeHashSecret        string `yaml:"code_hash_secret" json:"code_hash_secret" toml:"code_hash_secret"`
}

type XJBAPIAuthConfigSession struct {
	JWTSigningSecret       string `yaml:"jwt_signing_secret" json:"jwt_signing_secret" toml:"jwt_signing_secret"`
	Issuer                 string `yaml:"issuer" json:"issuer" toml:"issuer"`
	Audience               string `yaml:"audience" json:"audience" toml:"audience"`
	AccessTokenTTLSeconds  int    `yaml:"access_token_ttl_seconds" json:"access_token_ttl_seconds" toml:"access_token_ttl_seconds"`
	RefreshTokenTTLSeconds int    `yaml:"refresh_token_ttl_seconds" json:"refresh_token_ttl_seconds" toml:"refresh_token_ttl_seconds"`
}

// Validate 检查鉴权配置里能在启动前发现的错误，宿主可以在加载配置时调用。启动服务时也会执行。
// 邮件没有配齐只记日志提示，不算错误。
func (config *XJBAPIAuthConfig) Validate() error {
	if _, err := AuthTypeOf(config); err != nil {
		return err
	}
	if err := ValidateVerificationAliases(config); err != nil {
		return err
	}
	if err := ValidateEmailSelection(config); err != nil {
		return err
	}
	return ValidateAPIKeyPrefix(config)
}

// AuthGateEnabled 统一准入门禁是否启用：配置段或 enabled 键缺席一律按启用处理（fail-closed），
// 只有显式 enabled: false 才放行门禁——放行不提供身份，依赖调用方身份的方法照常拒绝。
func AuthGateEnabled() bool {
	if CurrentCfgAuth == nil || CurrentCfgAuth.Enabled == nil {
		return true
	}
	return *CurrentCfgAuth.Enabled
}

// CurrentAuthType 返回当前生效配置的鉴权类型。
func CurrentAuthType() (string, error) {
	return AuthTypeOf(CurrentCfgAuth)
}

// AuthTypeOf 返回配置的鉴权类型：缺省 jwt；非法值返回 error，门禁按 fail-closed 拒绝全部受保护方法。
func AuthTypeOf(config *XJBAPIAuthConfig) (string, error) {
	if config == nil {
		return AuthTypeJWT, nil
	}
	authType := strings.ToLower(strings.TrimSpace(config.AuthType))
	switch authType {
	case "", AuthTypeJWT:
		return AuthTypeJWT, nil
	case AuthTypeBridge:
		return AuthTypeBridge, nil
	default:
		invalidConfigField("auth_cfg.auth_type", "is not a supported auth type")
		return "", errors.New("unsupported auth type")
	}
}

// CurrentBridgeConfig 返回 bridge 形态配置（带缺省值），并做 fail-closed 校验：
// 公钥路径必填；算法白名单禁 none 与空串（防降级）。
func CurrentBridgeConfig() (*XJBAPIAuthConfigBridge, error) {
	if CurrentCfgAuth == nil || CurrentCfgAuth.Bridge == nil {
		invalidConfigField("auth_cfg.bridge", "block is not configured")
		return nil, errors.New("bridge config is not initialized")
	}
	config := *CurrentCfgAuth.Bridge
	if strings.TrimSpace(config.PublicKeyPath) == "" {
		invalidConfigField("auth_cfg.bridge.public_key_path", "is empty")
		return nil, errors.New("bridge config is invalid")
	}
	if len(config.AllowedAlgs) == 0 {
		config.AllowedAlgs = []string{"ES256"}
	}
	for _, alg := range config.AllowedAlgs {
		normalized := strings.ToLower(strings.TrimSpace(alg))
		if normalized == "" || normalized == "none" {
			invalidConfigField("auth_cfg.bridge.allowed_algs", "must not contain none or empty")
			return nil, errors.New("bridge config is invalid")
		}
	}
	if config.LeewaySeconds <= 0 {
		config.LeewaySeconds = 60
	}
	if config.RevocationMaxTTLSeconds <= 0 {
		config.RevocationMaxTTLSeconds = 86400
	}
	return &config, nil
}

// RevocationEnabled bridge 本地吊销是否启用：键缺席按启用处理（fail-closed 方向）。
func RevocationEnabled() bool {
	if CurrentCfgAuth == nil || CurrentCfgAuth.Bridge == nil ||
		CurrentCfgAuth.Bridge.RevocationEnabled == nil {
		return true
	}
	return *CurrentCfgAuth.Bridge.RevocationEnabled
}

const defaultAPIKeyPrefix = "key_"

var apiKeyPrefixPattern = regexp.MustCompile(`^[a-z0-9_]{1,11}_$`)

// ValidateAPIKeyPrefix 拒绝不合规的前缀。前缀用来区分 API key 和 JWT，不能含有 JWT 会出现的点号和大写字母。
func ValidateAPIKeyPrefix(config *XJBAPIAuthConfig) error {
	if config != nil && config.APIKeyPrefix != "" && !apiKeyPrefixPattern.MatchString(config.APIKeyPrefix) {
		return errors.New("auth_cfg.api_key_prefix must be lower-case letters, digits or underscores, end with _ and be at most 12 characters")
	}
	return nil
}

// CurrentAPIKeyPrefix 返回当前 API key 明文前缀。
func CurrentAPIKeyPrefix() string {
	if CurrentCfgAuth == nil || CurrentCfgAuth.APIKeyPrefix == "" {
		return defaultAPIKeyPrefix
	}
	return CurrentCfgAuth.APIKeyPrefix
}

// invalidConfigField 记录指向具体配置键的告警日志，帮助后端快速定位配置问题；敏感值只报字段名不报内容。
func invalidConfigField(configKeyPath string, reason string) {
	xjb_log.LogWarnf("auth config invalid: %s %s", configKeyPath, reason)
}

// EmailDeliveryEnabled 仅在邮件未关闭且必填配置齐全时允许发送。
func EmailDeliveryEnabled() bool {
	if CurrentCfgAuth == nil || CurrentCfgAuth.Email == nil {
		return false
	}
	if CurrentCfgAuth.Email.Enabled != nil && !*CurrentCfgAuth.Email.Enabled {
		return false
	}
	return emailDeliveryMissingField(CurrentCfgAuth.Email) == ""
}

func emailDeliveryMissingField(config *XJBAPIAuthConfigEmail) string {
	for _, field := range []struct{ name, value string }{
		{"provider", config.Provider}, {"api_key", config.APIKey}, {"from", config.From},
		{"product_name", config.ProductName}, {"verification_subject", config.VerificationSubject},
	} {
		if strings.TrimSpace(field.value) == "" {
			return "auth_cfg.email." + field.name
		}
	}
	return ""
}

// ValidateVerificationAliases checks migration conflicts without requiring an email provider at startup.
func ValidateVerificationAliases(cfg *XJBAPIAuthConfig) error {
	if cfg == nil || cfg.Verification == nil {
		return nil
	}
	v := cfg.Verification
	for _, interval := range []*int{v.SendIntervalSeconds, v.ResendIntervalSeconds} {
		if interval != nil && *interval < 1 {
			return errors.New("auth_cfg.verification send interval must be a positive integer")
		}
	}
	if v.SendIntervalSeconds != nil && v.ResendIntervalSeconds != nil && *v.SendIntervalSeconds != *v.ResendIntervalSeconds {
		return errors.New("auth_cfg.verification.send_interval_seconds conflicts with legacy resend_interval_seconds")
	}
	return nil
}

// ValidateEmailSelection 拒绝非法字段；未配齐邮件时仅提示，不阻断配置加载。
func ValidateEmailSelection(cfg *XJBAPIAuthConfig) error {
	if cfg == nil || cfg.Email == nil {
		xjb_log.LogInfof("auth email delivery not configured; verification codes remain available in service INFO logs")
		return nil
	}
	email := cfg.Email
	if email.Provider != "" && email.Provider != EmailProviderResend {
		return errors.New("auth_cfg.email.provider is unsupported")
	}
	if err := validateEmailFieldSyntax(email); err != nil {
		return err
	}
	if email.Enabled != nil && !*email.Enabled {
		return nil
	}
	if missingField := emailDeliveryMissingField(email); missingField != "" {
		xjb_log.LogWarnf("auth email delivery not configured: %s is empty; email will not be sent, verification codes remain available in service INFO logs", missingField)
		return nil
	}
	return ValidateEmailConfig(email)
}

// ValidateEmailConfig is repeated immediately at the provider boundary, even after startup validation.
func ValidateEmailConfig(config *XJBAPIAuthConfigEmail) error {
	if config == nil {
		return errors.New("auth_cfg.email is required for email delivery")
	}
	if config.Enabled != nil && !*config.Enabled {
		return errors.New("auth_cfg.email.enabled is false")
	}
	if config.Provider != EmailProviderResend {
		return errors.New("auth_cfg.email.provider is unsupported")
	}
	if missingField := emailDeliveryMissingField(config); missingField != "" {
		return errors.New(missingField + " is required for email delivery")
	}
	return validateEmailFieldSyntax(config)
}

// Validate supplied field syntax even when sending is disabled; only required presence depends on enabled.
func validateEmailFieldSyntax(config *XJBAPIAuthConfigEmail) error {
	// Bearer credentials cannot contain whitespace/control/non-ASCII characters. Actual authorization is the provider's job.
	for _, ch := range config.APIKey {
		if ch < 33 || ch > 126 {
			return errors.New("auth_cfg.email.api_key has invalid characters")
		}
	}
	if strings.ContainsAny(config.VerificationSubject, "\r\n") {
		return errors.New("auth_cfg.email.verification_subject is invalid")
	}
	for _, field := range []struct{ name, value string }{{"from", config.From}, {"reply_to", config.ReplyTo}} {
		if field.value == "" {
			continue
		}
		if strings.ContainsAny(field.value, "\r\n") {
			return errors.New("auth_cfg.email." + field.name + " is invalid")
		}
		if _, err := mail.ParseAddress(field.value); err != nil {
			return errors.New("auth_cfg.email." + field.name + " is invalid")
		}
	}
	return nil
}

func CurrentVerificationConfig() (*XJBAPIAuthConfigVerification, error) {
	if CurrentCfgAuth == nil || CurrentCfgAuth.Verification == nil {
		invalidConfigField("auth_cfg.verification", "block is not configured")
		return nil, errors.New("verification config is not initialized")
	}
	copyConfig := *CurrentCfgAuth.Verification
	config := &copyConfig
	if config.SendIntervalSeconds != nil && config.ResendIntervalSeconds != nil && *config.SendIntervalSeconds != *config.ResendIntervalSeconds {
		return nil, errors.New("auth_cfg.verification.send_interval_seconds conflicts with legacy resend_interval_seconds")
	}
	if config.SendIntervalSeconds == nil {
		config.SendIntervalSeconds = config.ResendIntervalSeconds
	}
	if config.CodeTTLSeconds < 1 {
		invalidConfigField("auth_cfg.verification.code_ttl_seconds", "must be >= 1")
		return nil, errors.New("verification config is invalid")
	}
	if config.MaxAttempts < 1 {
		invalidConfigField("auth_cfg.verification.max_attempts", "must be >= 1")
		return nil, errors.New("verification config is invalid")
	}
	if config.SendIntervalSeconds == nil || *config.SendIntervalSeconds < 1 {
		invalidConfigField("auth_cfg.verification.send_interval_seconds", "must be >= 1")
		return nil, errors.New("verification config is invalid")
	}
	if config.HourlySendLimit < 1 {
		invalidConfigField("auth_cfg.verification.hourly_send_limit", "must be >= 1")
		return nil, errors.New("verification config is invalid")
	}
	if len(config.CodeHashSecret) < 32 {
		invalidConfigField("auth_cfg.verification.code_hash_secret", "must be at least 32 characters")
		return nil, errors.New("verification config is invalid")
	}
	return config, nil
}

func CurrentSessionConfig() (*XJBAPIAuthConfigSession, error) {
	if CurrentCfgAuth == nil || CurrentCfgAuth.Session == nil {
		invalidConfigField("auth_cfg.session", "block is not configured")
		return nil, errors.New("session config is not initialized")
	}
	config := CurrentCfgAuth.Session
	if len(config.JWTSigningSecret) < 32 {
		invalidConfigField("auth_cfg.session.jwt_signing_secret", "must be at least 32 characters")
		return nil, errors.New("session config is invalid")
	}
	if strings.TrimSpace(config.Issuer) == "" {
		invalidConfigField("auth_cfg.session.issuer", "is empty")
		return nil, errors.New("session config is invalid")
	}
	if strings.TrimSpace(config.Audience) == "" {
		invalidConfigField("auth_cfg.session.audience", "is empty")
		return nil, errors.New("session config is invalid")
	}
	if config.AccessTokenTTLSeconds < 1 {
		invalidConfigField("auth_cfg.session.access_token_ttl_seconds", "must be >= 1")
		return nil, errors.New("session config is invalid")
	}
	if config.RefreshTokenTTLSeconds < config.AccessTokenTTLSeconds {
		invalidConfigField("auth_cfg.session.refresh_token_ttl_seconds", "must be >= access_token_ttl_seconds")
		return nil, errors.New("session config is invalid")
	}
	return config, nil
}
