/*
Package xjb_app Application 常用信息
*/
package xjb_app

import (
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/0xdevelop/xjbBox"
)

const (
	defaultNetListenAddress    = "0.0.0.0"
	defaultNetListenTCPVersion = "tcp4"
	defaultHTTPRequestTimeOut  = 60 * time.Second
)

type App struct {
	sync.RWMutex            // 嵌入读写锁以支持并发读写
	AppName                 string
	BundleID                string
	Version                 string
	Description             string
	HTTPRequestTimeOut      time.Duration
	NetListenDefaultAddress string
	NetListenTCPVersion     string
	CurrentRunMode          xjbBox.RunMode
	GitCommitHash           string
	GitCommitTime           string
	GoVersion               string
	PackageOS               string
	PackageTime             string
	AppRunAsDir             string
	AppLocalDBPath          string
	AppConfigFilePath       string
	AppLogPath              string
	StartTime               time.Time
}

func (app *App) getAppRunAsDir() {
	// 获取当前执行程序的路径
	exePath, _ := os.Executable()
	// 获取当前执行程序所在的文件夹
	app.AppRunAsDir = filepath.Dir(exePath)
	if app.CurrentRunMode == xjbBox.RunModeDebug {
		app.AppRunAsDir = "."
	}
}

func (app *App) initializePaths() {
	app.getAppRunAsDir()
	app.AppLocalDBPath = app.AppRunAsDir + "/dts/dts"
	app.AppConfigFilePath = app.AppRunAsDir + "/conf/config.json"
	app.AppLogPath = app.AppRunAsDir + "/logs"
}

func NewApp(appName, version, bundleID, description string, runMode xjbBox.RunMode) *App {
	app := &App{
		AppName:                 appName,
		BundleID:                bundleID,
		Version:                 version,
		Description:             description,
		CurrentRunMode:          runMode,
		HTTPRequestTimeOut:      defaultHTTPRequestTimeOut,
		NetListenTCPVersion:     defaultNetListenTCPVersion,
		NetListenDefaultAddress: defaultNetListenAddress,
		StartTime:               time.Now(),
	}
	app.initializePaths()
	return app
}
