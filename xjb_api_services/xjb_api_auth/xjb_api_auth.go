// Package xjb_api_auth 是准入域的唯一装配入口：校验并启用鉴权配置、给出库表模型、注册鉴权方法、导出身份读取。
// 上层只引用本包，不越级引用下面的子包。
package xjb_api_auth

import (
	"context"
	"errors"
	"time"

	"github.com/0xdevelop/xjbBox/xjb_api_services/xjb_api_auth/xjb_api_auth_api_key"
	"github.com/0xdevelop/xjbBox/xjb_api_services/xjb_api_auth/xjb_api_auth_bridge"
	"github.com/0xdevelop/xjbBox/xjb_api_services/xjb_api_auth/xjb_api_auth_config"
	"github.com/0xdevelop/xjbBox/xjb_api_services/xjb_api_auth/xjb_api_auth_model"
	"github.com/0xdevelop/xjbBox/xjb_api_services/xjb_api_auth/xjb_api_auth_register"
	"github.com/0xdevelop/xjbBox/xjb_api_services/xjb_api_auth/xjb_api_auth_session"
	"github.com/0xdevelop/xjbBox/xjb_api_services/xjb_api_auth/xjb_api_auth_verify_code"
	"github.com/0xdevelop/xjbBox/xjb_api_services/xjb_api_user"
	"github.com/0xdevelop/xjbBox/xjb_log"
)

type (
	XJBAPIAuthConfig                      = xjb_api_auth_config.XJBAPIAuthConfig
	XJBAPIAuthConfigEmail                 = xjb_api_auth_config.XJBAPIAuthConfigEmail
	XJBAPIAuthConfigVerification          = xjb_api_auth_config.XJBAPIAuthConfigVerification
	XJBAPIAuthConfigSession               = xjb_api_auth_config.XJBAPIAuthConfigSession
	XJBAPIAuthConfigBridge                = xjb_api_auth_config.XJBAPIAuthConfigBridge
	XJBAPIAuthCaller                      = xjb_api_auth_session.XJBAPIAuthCaller
	XJBAPIAuthBridgeClaims                = xjb_api_auth_bridge.XJBAPIAuthBridgeClaims
	XJBAPIAuthBridgeRevocationStore       = xjb_api_auth_bridge.XJBAPIAuthBridgeRevocationStore
	XJBAPIAuthBridgeRevocationStoreMemory = xjb_api_auth_bridge.XJBAPIAuthBridgeRevocationStoreMemory
)

const (
	AuthTypeJWT         = xjb_api_auth_config.AuthTypeJWT
	AuthTypeBridge      = xjb_api_auth_config.AuthTypeBridge
	EmailProviderResend = xjb_api_auth_config.EmailProviderResend
	AuthSourceSession   = xjb_api_auth_session.AuthSourceSession
	AuthSourceAPIKey    = xjb_api_auth_session.AuthSourceAPIKey
)

// XJBAPIAuthUser 是交给宿主的业务身份。不含密码哈希和持久化字段。
type XJBAPIAuthUser struct {
	UserID          string
	UserName        string
	NickName        string
	BindEmail       *string
	BindPhone       *string
	EmailVerifiedAt *time.Time
	PhoneVerifiedAt *time.Time
}

// Setup 校验并启用鉴权配置。bridge 形态在这里加载 IdP 公钥，失败即返回，不留到首个请求。
func Setup(config *XJBAPIAuthConfig) error {
	if err := xjb_api_auth_config.ValidateVerificationAliases(config); err != nil {
		return err
	}
	if err := xjb_api_auth_config.ValidateEmailSelection(config); err != nil {
		return err
	}
	xjb_api_auth_config.CurrentCfgAuth = config
	authType, err := xjb_api_auth_config.CurrentAuthType()
	if err != nil {
		return err
	}
	if authType != AuthTypeBridge {
		return nil
	}
	if err = xjb_api_auth_session.InitializeBridge(); err != nil {
		return err
	}
	if xjb_api_auth_config.RevocationEnabled() && !xjb_api_auth_bridge.RevocationConfigured() {
		xjb_log.LogWarnf("bridge 本地吊销未装配(SetupRevocation 未调用): 登出后令牌在过期前仍可用")
	}
	return nil
}

// Reset 清掉当前鉴权配置。
func Reset() {
	xjb_api_auth_config.CurrentCfgAuth = nil
}

// localAccounts 报告当前形态是否使用本地账户。bridge 形态的用户和令牌都归外部 IdP，
// 本地没有用户表、session 和 API key，相应的方法与库表都不装配。
func localAccounts() bool {
	authType, err := xjb_api_auth_config.CurrentAuthType()
	return err == nil && authType == AuthTypeJWT
}

// Models 返回当前鉴权形态需要迁移的库表模型。
func Models() []interface{} {
	if !localAccounts() {
		return nil
	}
	return append(xjb_api_user.Models(),
		&xjb_api_auth_model.XJBAPIAuthVerifyCode{},
		&xjb_api_auth_model.XJBAPIAuthSession{},
		&xjb_api_auth_model.XJBAPIAuthAPIKey{},
	)
}

// LoadAPIMethods 注册当前鉴权形态可用的鉴权方法。
// bridge 形态不注册，宿主可以用 auth.logout 等名字注册自己转发 IdP 的方法。
func LoadAPIMethods() {
	if !localAccounts() {
		return
	}
	xjb_api_auth_verify_code.LoadAPIMethods()
	xjb_api_auth_register.LoadAPIMethods()
	xjb_api_auth_session.LoadAPIMethods()
	xjb_api_auth_api_key.LoadAPIMethods()
}

// Maintain 执行一次准入域的周期清理。
func Maintain(ctx context.Context) error {
	if !localAccounts() {
		return nil
	}
	return xjb_api_auth_verify_code.PurgeExpired(ctx)
}

// AuthenticatedOwnerID 返回当前调用方的用户标识，两种鉴权形态通用。
func AuthenticatedOwnerID(ctx context.Context) (string, error) {
	return xjb_api_auth_session.AuthenticatedOwnerID(ctx)
}

// AuthenticatedCaller 读取当前请求的用户和凭证来源（登录 session 或 API key）。
func AuthenticatedCaller(ctx context.Context) (*XJBAPIAuthCaller, error) {
	return xjb_api_auth_session.AuthenticatedCaller(ctx)
}

// AuthenticatedUser 读取当前请求的本地用户。session 和 API key 调用都有用户；bridge 形态没有本地用户，返回权限错误。
func AuthenticatedUser(ctx context.Context) (*XJBAPIAuthUser, error) {
	user, _, err := xjb_api_auth_session.AuthenticatedUser(ctx)
	if err != nil {
		return nil, err
	}
	return &XJBAPIAuthUser{
		UserID:          user.UserID,
		UserName:        user.UserName,
		NickName:        user.NickName,
		BindEmail:       user.BindEmail,
		BindPhone:       user.BindPhone,
		EmailVerifiedAt: user.EmailVerifiedAt,
		PhoneVerifiedAt: user.PhoneVerifiedAt,
	}, nil
}

// AuthenticatedBridgeClaims 读取 bridge 形态下已验签的外部令牌身份。
func AuthenticatedBridgeClaims(ctx context.Context) (*XJBAPIAuthBridgeClaims, error) {
	return xjb_api_auth_session.AuthenticatedBridgePrincipal(ctx)
}

// SetupRevocation 装配 bridge 形态的本地登出吊销存储，在启动服务前调用。
func SetupRevocation(store XJBAPIAuthBridgeRevocationStore) {
	xjb_api_auth_bridge.SetupRevocation(store)
}

// NewMemoryRevocationStore 返回进程内吊销存储，供单进程或测试使用。
func NewMemoryRevocationStore() *XJBAPIAuthBridgeRevocationStoreMemory {
	return xjb_api_auth_bridge.NewMemoryRevocationStore()
}

// RevokeBridgeUser 让该用户此前签发的外部令牌在本服务全部失效，由宿主的登出方法在 IdP 登出成功后调用。
// 记录保留 revocation_max_ttl_seconds。吊销没有启用或没有装配存储时返回错误，不把未生效的登出当成功。
func RevokeBridgeUser(ctx context.Context, userID string) error {
	if userID == "" {
		return errors.New("bridge user id is required")
	}
	config, err := xjb_api_auth_config.CurrentBridgeConfig()
	if err != nil {
		return err
	}
	if !xjb_api_auth_config.RevocationEnabled() || !xjb_api_auth_bridge.RevocationConfigured() {
		return errors.New("bridge revocation is not enabled or has no store")
	}
	return xjb_api_auth_bridge.RevokeUserTokens(ctx, userID, time.Duration(config.RevocationMaxTTLSeconds)*time.Second)
}
