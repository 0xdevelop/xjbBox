// Package xjb_api_user 提供用户创建、登录校验和按 user_id 查询。
// 数据库句柄由调用方传入，本包不打开连接。
package xjb_api_user

import (
	"errors"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/0xdevelop/xjbBox/xjb_api_services/xjb_api_user/xjb_api_user_model"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

var (
	ErrInvalidCredentials = errors.New("invalid user credentials")
	ErrInvalidUserName    = errors.New("invalid user name")
	ErrInvalidNickName    = errors.New("invalid nick name")

	userNamePattern = regexp.MustCompile(`^[a-z][a-z0-9_]{2,31}$`)
)

// NormalizeUserName 把用户名收成小写并校验格式。
func NormalizeUserName(rawUserName string) (string, error) {
	userName := strings.ToLower(strings.TrimSpace(rawUserName))
	if !userNamePattern.MatchString(userName) {
		return "", ErrInvalidUserName
	}
	return userName, nil
}

// Models 返回本域需要迁移的库表模型。
func Models() []interface{} {
	return []interface{}{&xjb_api_user_model.XJBAPIUser{}}
}

func Create(tx *gorm.DB, userName string, email string, password string, emailVerifiedAt time.Time) (*xjb_api_user_model.XJBAPIUser, error) {
	if tx == nil || userName == "" || email == "" {
		return nil, errors.New("invalid user creation input")
	}
	if err := ValidatePassword(password); err != nil {
		return nil, err
	}
	passwordHash, err := hashPassword(password)
	if err != nil {
		return nil, err
	}
	record := &xjb_api_user_model.XJBAPIUser{
		UserID:          uuid.NewString(),
		UserName:        userName,
		NickName:        userName,
		BindEmail:       &email,
		PasswordHash:    passwordHash,
		EmailVerifiedAt: &emailVerifiedAt,
	}
	if err = tx.Create(record).Error; err != nil {
		return nil, err
	}
	return record, nil
}

// ChangeNickName 修改昵称并返回最新的用户记录。昵称最长 32 个字符。
func ChangeNickName(db *gorm.DB, userID string, rawNickName string) (*xjb_api_user_model.XJBAPIUser, error) {
	nickName := strings.TrimSpace(rawNickName)
	if nickName == "" || utf8.RuneCountInString(nickName) > 32 {
		return nil, ErrInvalidNickName
	}
	record, err := FindByUserID(db, userID)
	if err != nil {
		return nil, err
	}
	if err = db.Model(record).Update("nick_name", nickName).Error; err != nil {
		return nil, err
	}
	return record, nil
}

func AuthenticateEmail(db *gorm.DB, email string, password string) (*xjb_api_user_model.XJBAPIUser, error) {
	if db == nil {
		return nil, errors.New("relational storage is not initialized")
	}
	record := &xjb_api_user_model.XJBAPIUser{}
	err := db.Where("bind_email = ?", email).Take(record).Error
	return authenticate(record, password, err)
}

func AuthenticatePhone(db *gorm.DB, phone string, password string) (*xjb_api_user_model.XJBAPIUser, error) {
	if db == nil {
		return nil, errors.New("relational storage is not initialized")
	}
	record := &xjb_api_user_model.XJBAPIUser{}
	err := db.Where("bind_phone = ?", phone).Take(record).Error
	return authenticate(record, password, err)
}

func FindByUserID(db *gorm.DB, userID string) (*xjb_api_user_model.XJBAPIUser, error) {
	if db == nil {
		return nil, errors.New("relational storage is not initialized")
	}
	record := &xjb_api_user_model.XJBAPIUser{}
	err := db.Where("user_id = ?", userID).Take(record).Error
	if err != nil {
		return nil, err
	}
	return record, nil
}

func authenticate(record *xjb_api_user_model.XJBAPIUser, password string, findErr error) (*xjb_api_user_model.XJBAPIUser, error) {
	if errors.Is(findErr, gorm.ErrRecordNotFound) {
		burnPasswordVerificationCost(password)
		return nil, ErrInvalidCredentials
	}
	if findErr != nil {
		return nil, findErr
	}
	matches, err := verifyPassword(record.PasswordHash, password)
	if err != nil {
		return nil, err
	}
	if !matches {
		return nil, ErrInvalidCredentials
	}
	return record, nil
}
