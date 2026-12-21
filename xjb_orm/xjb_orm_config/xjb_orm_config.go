// Package xjb_orm_config 定义 ORM 共用的时区配置。
package xjb_orm_config

import "fmt"

type XJBORMTimeZone int64

const (
	XJBORMTimeZoneUTC      XJBORMTimeZone = iota // UTC TimeZone 默认值
	XJBORMTimeZoneShangHai                       // ShangHai TimeZone
)

func (timeZone XJBORMTimeZone) String() string {
	switch timeZone {
	case XJBORMTimeZoneShangHai:
		return fmt.Sprintf("Asia%sShanghai", "%2F")
	case XJBORMTimeZoneUTC:
		return "UTC"
	default:
		return "UTC"
	}
}
