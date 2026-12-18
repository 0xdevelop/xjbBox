//go:build !windows
// +build !windows

/*
Package xjb_cmd 编码转换"目前仅支持gbk 转utf-8"
*/
package xjb_cmd

// GetWindowsGitBashPath 获取windows环境下的git-bash
func GetWindowsGitBashPath() string {
	return ""
}
