// Package xjb_orm_config 定义 ORM 共用的时区配置。
package xjb_orm_config

import (
	"encoding/json"
	"fmt"
	"strings"
)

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

// UnmarshalText 解析配置文件里的写法：UTC 或 0，Asia/Shanghai 或 1。空值为 UTC，其他值报错。
func (timeZone *XJBORMTimeZone) UnmarshalText(text []byte) error {
	switch name := strings.TrimSpace(string(text)); name {
	case "", "0", "UTC":
		*timeZone = XJBORMTimeZoneUTC
	case "1", "Asia/Shanghai", "Asia%2FShanghai":
		*timeZone = XJBORMTimeZoneShangHai
	default:
		return fmt.Errorf("xjb_orm: time zone %q is not supported, use UTC or Asia/Shanghai", name)
	}
	return nil
}

// UnmarshalJSON 让 JSON 里的数字和字符串写法都能用。
func (timeZone *XJBORMTimeZone) UnmarshalJSON(data []byte) error {
	text := string(data)
	if text == "null" {
		return nil
	}
	if strings.HasPrefix(text, `"`) {
		if err := json.Unmarshal(data, &text); err != nil {
			return err
		}
	}
	return timeZone.UnmarshalText([]byte(text))
}
