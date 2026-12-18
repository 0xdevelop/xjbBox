package xjb_log_test

import (
	"fmt"
	"testing"

	"github.com/0xdevelop/xjbBox/xjb_log"
)

func TestCustomLog(t *testing.T) {
	// 传 "" = 测默认日志路径这条一等用法:darwin/windows → ./logs(已 gitignore);
	// linux 非 root(如 CI)→ /var/log/<name> 不可写 → 库内降级只 stdout,顺带实测降级路径
	xjb_log.SetupLogTools("testP", true, true, xjb_log.XJBLogStyleTrace, 3, xjb_log.XJBLogSaveHours, "")

	for q := 0; q < 1; q++ {
		xjb_log.LogDebugf("main_test %d debug", q)
		xjb_log.LogInfof("main_test %d info", q)
		xjb_log.LogWarnf("main_test %d warning", q)
		xjb_log.LogTracef("main_test %d trace", q)
		xjb_log.LogErrorf("main_test %d error", q)
	}

	for i := 0; i < 2; i++ {
		a_loger := xjb_log.NewXJBLog(fmt.Sprintf("at_%d_all", i))
		for j := 0; j < 1; j++ {
			a_loger.LogDebugf("at_ %d debug", j)
			a_loger.LogInfof("at_ %d info", j)
			a_loger.LogWarnf("at_ %d warning", j)
			a_loger.LogTracef("at_ %d trace", j)
			a_loger.LogErrorf("at_ %d error", j)

		}
	}
}
