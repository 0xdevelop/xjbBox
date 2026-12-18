package xjbBox

import (
	"runtime"
	"testing"

	"github.com/0xdevelop/xjbBox/xjb_common"
	"github.com/0xdevelop/xjbBox/xjb_encryption"
	"github.com/0xdevelop/xjbBox/xjb_log"
	"github.com/0xdevelop/xjbBox/xjb_time"
)

func TimeToolsTest(t *testing.T) {
	aNow := xjb_time.NowUTC()
	xjb_log.LogDebugf("%v", aNow)
	xjb_log.LogDebugf("11 digits: %d", aNow.Unix())
	xjb_log.LogDebugf("13 digits: %d", aNow.UnixMilli())
	xjb_log.LogDebugf("16 digits: %d", aNow.UnixMicro())
	xjb_log.LogDebugf("19 digits: %d", aNow.UnixNano())
}

func EncryptionToolsTest(t *testing.T) {

	pre_en_str := "test wait encryption string"
	en_key := "test"
	alen := len(pre_en_str)

	xjb_log.LogDebugf("wait enc str : [%s]%d", pre_en_str, alen)

	en_Str := xjb_encryption.XJBEnc(pre_en_str, en_key)

	xjb_log.LogDebugf("en_str[%s]%d", en_Str, alen)

	de_str := xjb_encryption.XJBDec(en_Str, en_key)
	b_len := len(de_str)

	xjb_log.LogDebugf("de_str[%s]%d", de_str, b_len)

	cd_str := xjb_encryption.XJBDecryptionGo(en_Str, en_key)
	cd_len := len(cd_str)
	xjb_log.LogDebugf("use other func src_str[%s]%d de_str:%s%d", de_str, b_len, cd_str, cd_len)

}

func TestXJBFunctions(t *testing.T) {
	//	TODO 初始化xjb及log分片
	//SetupXJB("test_xjb", RunModeRelease, "", 3, xjb_log.XJBLogSaveHours, 60)
	// 传 "" = 测默认日志路径这条一等用法:darwin/windows → ./logs(已 gitignore);
	// linux 非 root(如 CI)→ /var/log/<name> 不可写 → 库内降级只 stdout,顺带实测降级路径
	SetupXJB("test_xjb", RunModeDebug, "", 3, xjb_log.XJBLogSaveHours, 60)

	xjb_log.LogDebugf("level  %s", "aleve")
	xjb_log.LogInfof("aaaaa%s", "qqq")
	xjb_log.LogErrorf("bbb%s", "ccc")

	TimeToolsTest(t)

	EncryptionToolsTest(t)
}

func TestOther(t *testing.T) {
	dir := xjb_common.GetBinaryRunAsDir()
	_, dir, _, _ = runtime.Caller(0)

	xjb_log.LogDebugf("%s", dir)
}
