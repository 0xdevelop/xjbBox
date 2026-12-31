package xjb_orm_config

import (
	"encoding/json"
	"testing"
)

// 配置里写时区名或数字都可以，写错必须报错，不能悄悄按 UTC 处理。
func TestTimeZoneAcceptsNamesAndNumbers(t *testing.T) {
	for text, want := range map[string]XJBORMTimeZone{
		`0`: XJBORMTimeZoneUTC, `"UTC"`: XJBORMTimeZoneUTC, `""`: XJBORMTimeZoneUTC, `null`: XJBORMTimeZoneUTC,
		`1`: XJBORMTimeZoneShangHai, `"1"`: XJBORMTimeZoneShangHai, `"Asia/Shanghai"`: XJBORMTimeZoneShangHai,
	} {
		var got XJBORMTimeZone
		if err := json.Unmarshal([]byte(text), &got); err != nil || got != want {
			t.Fatalf("%s = %d %v, want %d", text, got, err, want)
		}
	}
	for _, text := range []string{`2`, `"Europe/Paris"`, `true`} {
		var got XJBORMTimeZone
		if err := json.Unmarshal([]byte(text), &got); err == nil {
			t.Fatalf("%s was accepted as %d", text, got)
		}
	}
	for _, zone := range []XJBORMTimeZone{XJBORMTimeZoneUTC, XJBORMTimeZoneShangHai} {
		encoded, err := json.Marshal(zone)
		if err != nil {
			t.Fatal(err)
		}
		var decoded XJBORMTimeZone
		if err = json.Unmarshal(encoded, &decoded); err != nil || decoded != zone {
			t.Fatalf("%s came back as %d %v", encoded, decoded, err)
		}
	}
}
