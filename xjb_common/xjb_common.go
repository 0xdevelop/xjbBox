// Package xjb_common 提供可执行文件和源码文件的运行目录。
package xjb_common

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

// GetBinaryRunAsDir 获取 二进制程序 执行目录
func GetBinaryRunAsDir() string {
	exePath, _ := os.Executable()
	runAsDir := filepath.Dir(exePath)
	return runAsDir
}

// GetFileRunAsDir 获取 源代码文件 所在目录
func GetFileRunAsDir() string {
	_, filePath, _, _ := runtime.Caller(2)
	runAsDir := filepath.Dir(filePath)
	return runAsDir
}

// IsRunningFromTemp 判断程序是否在临时目录下运行
// 判断程序是否在临时目录下运行
func IsRunningFromTemp() bool {
	exePath, err := os.Executable()
	if err != nil {
		return false
	}

	exeDir := filepath.Dir(exePath)

	tempDir := os.TempDir()

	relPath, err := filepath.Rel(tempDir, exeDir)
	if err != nil {
		return false
	}

	isAt := strings.HasSuffix(relPath, "..")
	return !isAt
}
