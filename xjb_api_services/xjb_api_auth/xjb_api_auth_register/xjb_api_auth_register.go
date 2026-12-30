package xjb_api_auth_register

import (
	"context"
	"errors"
	"time"

	"github.com/0xdevelop/xjbBox/xjb_api_services/xjb_api_auth/xjb_api_auth_common"
	"github.com/0xdevelop/xjbBox/xjb_api_services/xjb_api_auth/xjb_api_auth_config"
	"github.com/0xdevelop/xjbBox/xjb_api_services/xjb_api_auth/xjb_api_auth_model"
	"github.com/0xdevelop/xjbBox/xjb_api_services/xjb_api_database"
	"github.com/0xdevelop/xjbBox/xjb_api_services/xjb_api_error_code"
	"github.com/0xdevelop/xjbBox/xjb_api_services/xjb_api_methods_adapter"
	"github.com/0xdevelop/xjbBox/xjb_api_services/xjb_api_user"
	"github.com/0xdevelop/xjbBox/xjb_api_services/xjb_api_user/xjb_api_user_model"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const MethodRegister = "auth.register"

func LoadAPIMethods() {
	xjb_api_methods_adapter.AddMethod(&xjb_api_methods_adapter.XJBAPIMethod{
		Name:        MethodRegister,
		Description: "使用邮箱验证码注册账户；user_name 为注册必填主标识",
		Public:      true,
		InputSchema: xjb_api_auth_common.InputSchema(
			map[string]interface{}{
				"user_name":   xjb_api_auth_common.StringSchema("", 3, 32),
				"email":       xjb_api_auth_common.StringSchema("email", 3, 320),
				"password":    xjb_api_auth_common.StringSchema("", 15, 128),
				"verify_code": xjb_api_auth_common.VerificationCodeSchema(),
			},
			"user_name",
			"email",
			"password",
			"verify_code",
		),
		Execute: AuthRegister,
	})
}

func AuthRegister(ctx context.Context, input interface{}) (interface{}, error) {
	params, ok := xjb_api_auth_common.InputObject(input)
	if !ok || !xjb_api_auth_common.HasOnlyKeys(params, "user_name", "email", "password", "verify_code") {
		return nil, xjb_api_error_code.ErrInvalidArguments
	}
	userNameValue, userNameOK := xjb_api_auth_common.RequiredString(params, "user_name")
	emailValue, emailOK := xjb_api_auth_common.RequiredString(params, "email")
	password, passwordOK := xjb_api_auth_common.RequiredRawString(params, "password")
	code, codeOK := xjb_api_auth_common.RequiredString(params, "verify_code")
	if !userNameOK || !emailOK || !passwordOK || !codeOK ||
		!xjb_api_auth_common.VerificationCodePattern.MatchString(code) {
		return nil, xjb_api_error_code.ErrInvalidArguments
	}
	userName, err := xjb_api_user.NormalizeUserName(userNameValue)
	if err != nil {
		return nil, xjb_api_error_code.ErrInvalidArguments
	}
	email, err := xjb_api_auth_common.NormalizeEmail(emailValue)
	if err != nil || xjb_api_user.ValidatePassword(password) != nil {
		return nil, xjb_api_error_code.ErrInvalidArguments
	}
	return registerWithEmailCode(ctx, userName, email, password, code)
}

func registerWithEmailCode(ctx context.Context, userName string, email string, password string, code string) (map[string]interface{}, error) {
	verificationConfig, err := xjb_api_auth_config.CurrentVerificationConfig()
	if err != nil {
		return nil, err
	}
	db, err := xjb_api_database.GormDB(ctx)
	if err != nil {
		return nil, err
	}
	var registeredUser *xjb_api_user_model.XJBAPIUser
	var outcomeErr error
	err = xjb_api_database.WriteTransaction(db, &xjb_api_auth_model.XJBAPIAuthVerifyCode{}, func(tx *gorm.DB) error {
		now := time.Now().UTC()
		verificationCode := &xjb_api_auth_model.XJBAPIAuthVerifyCode{}
		findErr := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("recipient = ?", email).
			Take(verificationCode).Error
		if errors.Is(findErr, gorm.ErrRecordNotFound) {
			outcomeErr = xjb_api_error_code.ErrInvalidArguments
			return nil
		}
		if findErr != nil {
			return findErr
		}
		if verificationCode.AttemptsRemaining < 1 {
			outcomeErr = xjb_api_error_code.ErrInvalidArguments
			return nil
		}
		if verificationCode.SentAt == nil || verificationCode.CodeHash == "" {
			outcomeErr = xjb_api_error_code.ErrInvalidArguments
			return nil
		}
		if !now.Before(verificationCode.ExpiresAt) {
			outcomeErr = xjb_api_error_code.ErrInvalidArguments
			return nil
		}

		expectedHash := xjb_api_auth_common.VerificationCodeHash(verificationConfig.CodeHashSecret, email, code)
		if !xjb_api_auth_common.SecureStringEqual(verificationCode.CodeHash, expectedHash) {
			verificationCode.AttemptsRemaining--
			outcomeErr = xjb_api_error_code.ErrInvalidArguments
			if updateErr := tx.Model(verificationCode).
				Update("attempts_remaining", verificationCode.AttemptsRemaining).Error; updateErr != nil {
				return updateErr
			}
			return nil
		}

		// 建用户放进保存点：PostgreSQL 在唯一键冲突后会作废整个事务，
		// 回滚到保存点才能继续把验证码标记为已消费。
		var user *xjb_api_user_model.XJBAPIUser
		createErr := tx.Transaction(func(savepoint *gorm.DB) error {
			var err error
			user, err = xjb_api_user.Create(savepoint, userName, email, password, now)
			return err
		})
		if createErr != nil {
			if !xjb_api_database.IsDuplicateKeyError(createErr) {
				return createErr
			}
			outcomeErr = xjb_api_error_code.ErrInvalidArguments
		}
		if updateErr := tx.Model(verificationCode).Updates(map[string]interface{}{
			"code_hash": "",
			"sent_at":   nil,
		}).Error; updateErr != nil {
			return updateErr
		}
		if outcomeErr == nil {
			registeredUser = user
		}
		return nil
	})
	if err != nil {
		xjb_api_auth_common.LogInternalFailure("register user transaction")
		return nil, err
	}
	if outcomeErr != nil {
		return nil, outcomeErr
	}
	return map[string]interface{}{"user": registeredUser}, nil
}
