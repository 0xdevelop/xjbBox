// Package xjb_api_auth_api_key 签发、列出、吊销与删除用户级 API key（auth.api_key.*）。
// 携带入口是 Authorization: Bearer key_…，或兼容字段 arguments.jwt_token（一次只带一种）。
// 校验是 sha256 查库，不是 JWT 校验。
package xjb_api_auth_api_key

import (
	"context"
	"errors"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/0xdevelop/xjbBox/xjb_api_services/xjb_api_auth/xjb_api_auth_common"
	"github.com/0xdevelop/xjbBox/xjb_api_services/xjb_api_auth/xjb_api_auth_config"
	"github.com/0xdevelop/xjbBox/xjb_api_services/xjb_api_auth/xjb_api_auth_model"
	"github.com/0xdevelop/xjbBox/xjb_api_services/xjb_api_auth/xjb_api_auth_session"
	"github.com/0xdevelop/xjbBox/xjb_api_services/xjb_api_database"
	"github.com/0xdevelop/xjbBox/xjb_api_services/xjb_api_error_code"
	"github.com/0xdevelop/xjbBox/xjb_api_services/xjb_api_method"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

const (
	MethodAPIKeyIssue  = "auth.api_key.issue"
	MethodAPIKeyList   = "auth.api_key.list"
	MethodAPIKeyRevoke = "auth.api_key.revoke"
	MethodAPIKeyDelete = "auth.api_key.delete"

	// 列表里展示的明文开头，用来辨认是哪一把。长度受 key_prefix 列宽限制。
	apiKeyVisibleSecret = 8
	apiKeyVisibleLimit  = 16
)

// APIMethods 返回本域提供的方法。
func APIMethods() []xjb_api_method.XJBAPIMethod {
	return []xjb_api_method.XJBAPIMethod{
		{
			Name:        MethodAPIKeyIssue,
			Description: "签发我的 API key，明文只返回一次；需要登录",
			InputSchema: xjb_api_auth_common.InputSchema(
				map[string]interface{}{
					"name": xjb_api_auth_common.StringSchema("", 1, 64),
				},
				"name",
			),
			Execute: AuthAPIKeyIssue,
		},
		{
			Name:        MethodAPIKeyList,
			Description: "列出我的 API key，不含明文；时间为 UTC 毫秒字符串",
			Access:      xjb_api_method.XJBAPIMethodAccessAPIKey,
			InputSchema: xjb_api_auth_common.InputSchema(map[string]interface{}{}),
			Execute:     AuthAPIKeyList,
		},
		{
			Name:        MethodAPIKeyRevoke,
			Description: "吊销我的一把 API key，立即失效；需要登录",
			InputSchema: xjb_api_auth_common.InputSchema(
				map[string]interface{}{
					"api_key_id": xjb_api_auth_common.StringSchema("uuid", 36, 36),
				},
				"api_key_id",
			),
			Execute: AuthAPIKeyRevoke,
		},
		{
			Name:        MethodAPIKeyDelete,
			Description: "删除我的一把已吊销的 API key；需要登录",
			InputSchema: xjb_api_auth_common.InputSchema(
				map[string]interface{}{
					"api_key_id": xjb_api_auth_common.StringSchema("uuid", 36, 36),
				},
				"api_key_id",
			),
			Execute: AuthAPIKeyDelete,
		}}
}

// XJBAPIAuthAPIKeyRecord 是对外返回的 key 视图：不含哈希。
type XJBAPIAuthAPIKeyRecord struct {
	APIKeyID   string `json:"api_key_id"`
	UserID     string `json:"user_id"`
	Name       string `json:"name"`
	KeyPrefix  string `json:"key_prefix"`
	CreatedAt  int64  `json:"created_at,string"`
	LastUsedAt *int64 `json:"last_used_at,omitempty,string"`
	RevokedAt  *int64 `json:"revoked_at,omitempty,string"`
}

func recordOf(apiKey *xjb_api_auth_model.XJBAPIAuthAPIKey) *XJBAPIAuthAPIKeyRecord {
	record := &XJBAPIAuthAPIKeyRecord{
		APIKeyID: apiKey.APIKeyID, UserID: apiKey.UserID, Name: apiKey.Name,
		KeyPrefix: apiKey.KeyPrefix, CreatedAt: apiKey.CreatedAt.UnixMilli(),
	}
	if apiKey.LastUsedAt != nil {
		millis := apiKey.LastUsedAt.UnixMilli()
		record.LastUsedAt = &millis
	}
	if apiKey.RevokedAt != nil {
		millis := apiKey.RevokedAt.UnixMilli()
		record.RevokedAt = &millis
	}
	return record
}

// sessionCaller 只接受登录 session：签发、吊销和删除不允许用 key 换 key。
func sessionCaller(ctx context.Context) (*xjb_api_auth_session.XJBAPIAuthCaller, error) {
	caller, err := xjb_api_auth_session.Caller(ctx)
	if err != nil {
		return nil, err
	}
	if caller.AuthSource != xjb_api_auth_session.AuthSourceSession {
		return nil, xjb_api_error_code.ErrPermissionDenied
	}
	return caller, nil
}

func AuthAPIKeyIssue(ctx context.Context, params map[string]interface{}) (interface{}, error) {
	caller, err := sessionCaller(ctx)
	if err != nil {
		return nil, err
	}
	if !xjb_api_auth_common.HasOnlyKeys(params, "name") {
		return nil, xjb_api_error_code.ErrInvalidArguments
	}
	name, nameOK := xjb_api_auth_common.RequiredString(params, "name")
	if !nameOK || utf8.RuneCountInString(name) > 64 {
		return nil, xjb_api_error_code.ErrInvalidArguments
	}
	secret, err := xjb_api_auth_common.NewRandomToken()
	if err != nil {
		return nil, err
	}
	prefix := xjb_api_auth_config.CurrentAPIKeyPrefix()
	plaintext := prefix + secret
	apiKey := &xjb_api_auth_model.XJBAPIAuthAPIKey{
		APIKeyID: uuid.NewString(), UserID: caller.UserID, Name: name,
		KeyHash: xjb_api_auth_common.TokenHash(plaintext), KeyPrefix: plaintext[:min(len(prefix)+apiKeyVisibleSecret, apiKeyVisibleLimit)],
	}
	db, err := xjb_api_database.GormDB(ctx)
	if err != nil {
		return nil, err
	}
	if err = db.Create(apiKey).Error; err != nil {
		xjb_api_auth_common.LogInternalFailure("issue api key")
		return nil, err
	}
	return map[string]interface{}{
		"api_key":    plaintext,
		"token_type": "Bearer",
		"record":     recordOf(apiKey),
	}, nil
}

func AuthAPIKeyList(ctx context.Context, params map[string]interface{}) (interface{}, error) {
	caller, err := xjb_api_auth_session.Caller(ctx)
	if err != nil {
		return nil, err
	}
	if !xjb_api_auth_common.HasOnlyKeys(params) {
		return nil, xjb_api_error_code.ErrInvalidArguments
	}
	db, err := xjb_api_database.GormDB(ctx)
	if err != nil {
		return nil, err
	}
	var keys []*xjb_api_auth_model.XJBAPIAuthAPIKey
	if err = db.Where("user_id = ?", caller.UserID).Order("created_at DESC").Find(&keys).Error; err != nil {
		return nil, err
	}
	records := make([]*XJBAPIAuthAPIKeyRecord, 0, len(keys))
	for _, apiKey := range keys {
		records = append(records, recordOf(apiKey))
	}
	return records, nil
}

func AuthAPIKeyRevoke(ctx context.Context, params map[string]interface{}) (interface{}, error) {
	apiKey, db, err := managedAPIKey(ctx, params)
	if err != nil {
		return nil, err
	}
	if apiKey.RevokedAt == nil {
		now := time.Now().UTC()
		if err = db.Model(&xjb_api_auth_model.XJBAPIAuthAPIKey{}).Where("api_key_id = ?", apiKey.APIKeyID).Update("revoked_at", now).Error; err != nil {
			return nil, err
		}
		apiKey.RevokedAt = &now
	}
	return recordOf(apiKey), nil
}

func AuthAPIKeyDelete(ctx context.Context, params map[string]interface{}) (interface{}, error) {
	apiKey, db, err := managedAPIKey(ctx, params)
	if err != nil {
		return nil, err
	}
	if apiKey.RevokedAt == nil {
		return nil, xjb_api_error_code.ErrInvalidArguments
	}
	if err = db.Delete(apiKey).Error; err != nil {
		return nil, err
	}
	return recordOf(apiKey), nil
}

// managedAPIKey 取出 session 调用者本人的一把 key。不存在与非本人都返回权限错误。
func managedAPIKey(ctx context.Context, params map[string]interface{}) (*xjb_api_auth_model.XJBAPIAuthAPIKey, *gorm.DB, error) {
	caller, err := sessionCaller(ctx)
	if err != nil {
		return nil, nil, err
	}
	if !xjb_api_auth_common.HasOnlyKeys(params, "api_key_id") {
		return nil, nil, xjb_api_error_code.ErrInvalidArguments
	}
	apiKeyID, idOK := xjb_api_auth_common.RequiredString(params, "api_key_id")
	if !idOK {
		return nil, nil, xjb_api_error_code.ErrInvalidArguments
	}
	if _, parseErr := uuid.Parse(strings.TrimSpace(apiKeyID)); parseErr != nil {
		return nil, nil, xjb_api_error_code.ErrInvalidArguments
	}
	db, err := xjb_api_database.GormDB(ctx)
	if err != nil {
		return nil, nil, err
	}
	apiKey := &xjb_api_auth_model.XJBAPIAuthAPIKey{}
	err = db.Where("api_key_id = ?", apiKeyID).Take(apiKey).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil, xjb_api_error_code.ErrPermissionDenied
	}
	if err != nil {
		return nil, nil, err
	}
	if apiKey.UserID != caller.UserID {
		return nil, nil, xjb_api_error_code.ErrPermissionDenied
	}
	return apiKey, db, nil
}
