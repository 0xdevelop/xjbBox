// Package xjb_api_user_model 保存用户记录。
package xjb_api_user_model

import (
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/schema"
)

type XJBAPIUser struct {
	gorm.Model      `json:"-"`
	UserID          string     `gorm:"type:char(36);not null;uniqueIndex:uk_users_user_id" json:"user_id"`
	UserName        string     `gorm:"size:32;not null;uniqueIndex:uk_users_user_name" json:"user_name"`
	NickName        string     `gorm:"size:32;not null" json:"nick_name"`
	BindEmail       *string    `gorm:"size:320;uniqueIndex:uk_users_bind_email" json:"bind_email"`
	BindPhone       *string    `gorm:"size:32;uniqueIndex:uk_users_bind_phone" json:"bind_phone"`
	PasswordHash    string     `gorm:"size:255;not null" json:"-"`
	EmailVerifiedAt *time.Time `json:"email_verified_at"`
	PhoneVerifiedAt *time.Time `json:"phone_verified_at"`
}

// 表名是既有部署的数据契约，不随结构体名变化。经 namer 生成，宿主配置的表前缀继续生效。

func (XJBAPIUser) TableName(namer schema.Namer) string { return namer.TableName("User") }
