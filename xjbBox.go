// Package xjbBox 是工具库入口，提供运行模式和初始化。
package xjbBox

import (
	"fmt"
	"time"

	"github.com/0xdevelop/xjbBox/config"
	"github.com/0xdevelop/xjbBox/xjb_coding"
	"github.com/0xdevelop/xjbBox/xjb_encryption"
	"github.com/0xdevelop/xjbBox/xjb_http"
	"github.com/0xdevelop/xjbBox/xjb_log"
)

type RunMode int

const (
	RunModeUnknown RunMode = iota
	RunModeDebug
	RunModeRelease
	RunModeTest
)

func (rm RunMode) String() string {
	switch rm {
	case RunModeDebug:
		return "Debug"
	case RunModeRelease:
		return "Release"
	case RunModeTest:
		return "Test"
	case RunModeUnknown:
		return "Unknown"
	default:
		return "Unknown"
	}
}

type XJBAppSignalInfo struct {
	SigCode string
	Msg     string
}

var (
	currentRunMode RunMode
)

func GetCurrentRunMode() RunMode {
	return currentRunMode
}

// SetupXJB [☑]Required
/*
	en: Setup xjbBox;
	zh-CN: 初始化 xjbBox 必须使用此方法初始化工具库,未使用此方法初始化，无法使用完整功能，亦存在兼容性问题;
	@params [☑]projectName en:  ;zh-CN: 项目名称;
	@params [☑]run_mode en:  ;zh-CN: 运行模式 debug|test|release;
	@params [☑]logMaxSaveDays en:  ;zh-CN: 日志存储最大天数;
	@params [☐]productLogDir en:  ;zh-CN: 自定义日志目录,默认为:/usr/logs/${projectName},如果传"" 即使用默认值;
	@params [☑]logSaveType en:  ;zh-CN: 日志存储类型：按天切片|按小时切片 XJBLogSaveTypeDays | XJBLogSaveHours;
	@params [☑]httpRequestTimeOut en:  ;zh-CN: 网络请求超时时间;
*/
func SetupXJB(projectName string, runMode RunMode, productLogDir string, logMaxSaveDays int64, logSaveType xjb_log.XJBLogSaveType, httpRequestTimeOut time.Duration) {
	enableSaveLogFile := false
	keepStdout := false
	logLevel := xjb_log.XJBLogStyleDebug
	currentRunMode = runMode
	switch runMode {
	case RunModeDebug:
		enableSaveLogFile = true
		keepStdout = true
		logLevel = xjb_log.XJBLogStyleDebug
	case RunModeTest:
		enableSaveLogFile = true
		keepStdout = false
		logLevel = xjb_log.XJBLogStyleDebug
	case RunModeRelease:
		enableSaveLogFile = true
		keepStdout = false
		logLevel = xjb_log.XJBLogStyleInfo
	}

	xjb_log.SetupLogTools(projectName, enableSaveLogFile, keepStdout, logLevel, logMaxSaveDays, logSaveType, productLogDir)

	xjb_http.DefaultTimeout = httpRequestTimeOut
	config.IsSetup = true
	fmt.Printf("xjbBox Tools Setup End\nProjcetName=[%s]\nrunMode=[%s]\nlogLeve=[%s]\nproduct main logdir=[%s]\nlogCutType=[%s]\nlogSaveDays=[%d]\nhttpRequestTimeout=[%.2f Second]\nxjbBox Effective lines of code=[%d]\nencryption_version=[%s]\n",
		xjb_log.GetProjectName(),
		runMode.String(),
		xjb_log.GetLogLevel(),
		xjb_log.GetProductMainLogDir(),
		logSaveType.String(),
		logMaxSaveDays,
		xjb_http.DefaultTimeout.Seconds(),
		xjb_coding.GetProjectCodeLinesWithOptions(&xjb_coding.XJBCodeLinesOptions{IgnoreTestFiles: true}),
		xjb_encryption.GetEncryptionLibVersion(),
	)
}
