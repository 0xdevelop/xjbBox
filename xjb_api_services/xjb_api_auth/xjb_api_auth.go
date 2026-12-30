// Package xjb_api_auth 是准入域的唯一装配入口：校验并启用鉴权配置、给出库表模型、注册鉴权方法、导出身份读取。
// 上层只引用本包，不越级引用下面的子包。
package xjb_api_auth

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/0xdevelop/xjbBox/xjb_api_services/xjb_api_auth/xjb_api_auth_api_key"
	"github.com/0xdevelop/xjbBox/xjb_api_services/xjb_api_auth/xjb_api_auth_bridge"
	"github.com/0xdevelop/xjbBox/xjb_api_services/xjb_api_auth/xjb_api_auth_config"
	"github.com/0xdevelop/xjbBox/xjb_api_services/xjb_api_auth/xjb_api_auth_model"
	"github.com/0xdevelop/xjbBox/xjb_api_services/xjb_api_auth/xjb_api_auth_profile"
	"github.com/0xdevelop/xjbBox/xjb_api_services/xjb_api_auth/xjb_api_auth_register"
	"github.com/0xdevelop/xjbBox/xjb_api_services/xjb_api_auth/xjb_api_auth_session"
	"github.com/0xdevelop/xjbBox/xjb_api_services/xjb_api_auth/xjb_api_auth_verify_code"
	"github.com/0xdevelop/xjbBox/xjb_api_services/xjb_api_method"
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
	XJBAPIAuthUser                        = xjb_api_auth_session.XJBAPIAuthUser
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
	AuthSourceBridge    = xjb_api_auth_session.AuthSourceBridge
	AuthSourceAsyncTask = xjb_api_auth_session.AuthSourceAsyncTask
)

// Setup 校验并启用鉴权配置。bridge 形态在这里加载 IdP 公钥，失败即返回，不留到首个请求。
func Setup(config *XJBAPIAuthConfig) error {
	if err := xjb_api_auth_config.ValidateVerificationAliases(config); err != nil {
		return err
	}
	if err := xjb_api_auth_config.ValidateEmailSelection(config); err != nil {
		return err
	}
	if err := xjb_api_auth_config.ValidateAPIKeyPrefix(config); err != nil {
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
	xjb_api_auth_bridge.SetupRevocation(config.Bridge.RevocationStore)
	if xjb_api_auth_config.RevocationEnabled() && !xjb_api_auth_bridge.RevocationConfigured() {
		xjb_log.LogWarnf("bridge.RevocationStore 未设置：登出后的令牌在过期前仍可用")
	}
	return nil
}

// Reset 清掉当前鉴权配置。
func Reset() {
	xjb_api_auth_bridge.SetupRevocation(nil)
	xjb_api_auth_config.CurrentCfgAuth = nil
}

// localAccounts 报告配置是否使用本地账户。bridge 形态的用户和令牌都归外部 IdP，
// 本地没有用户表、session 和 API key，相应的方法与库表都不装配。
func localAccounts(config *XJBAPIAuthConfig) bool {
	authType, err := xjb_api_auth_config.AuthTypeOf(config)
	return err == nil && authType == AuthTypeJWT
}

// Models 返回该鉴权配置需要迁移的库表模型。
func Models(config *XJBAPIAuthConfig) []interface{} {
	if !localAccounts(config) {
		return nil
	}
	return append(xjb_api_user.Models(),
		&xjb_api_auth_model.XJBAPIAuthVerifyCode{},
		&xjb_api_auth_model.XJBAPIAuthSession{},
		&xjb_api_auth_model.XJBAPIAuthAPIKey{},
	)
}

// APIMethods 返回该鉴权配置下可用的鉴权方法。
// bridge 形态没有，宿主可以用 auth.logout 等名字提供自己转发 IdP 的方法。
func APIMethods(config *XJBAPIAuthConfig) []xjb_api_method.XJBAPIMethod {
	if !localAccounts(config) {
		return nil
	}
	return slices.Concat(
		xjb_api_auth_verify_code.APIMethods(),
		xjb_api_auth_register.APIMethods(),
		xjb_api_auth_session.APIMethods(),
		xjb_api_auth_api_key.APIMethods(),
		xjb_api_auth_profile.APIMethods(),
	)
}

// Maintain 执行一次准入域的周期清理。
func Maintain(ctx context.Context) error {
	if !localAccounts(xjb_api_auth_config.CurrentCfgAuth) {
		return nil
	}
	return xjb_api_auth_verify_code.PurgeExpired(ctx)
}

// Caller 返回当前调用方。
func Caller(ctx context.Context) (*XJBAPIAuthCaller, error) {
	return xjb_api_auth_session.Caller(ctx)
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
