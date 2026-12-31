package xjb_log_test

import (
	"fmt"
	"testing"

	"github.com/0xdevelop/xjbBox/xjb_log"
)

func TestCustomLog(t *testing.T) {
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
