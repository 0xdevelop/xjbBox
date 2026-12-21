//go:build !windows

package xjb_sys

// windowsSerial 非 Windows 平台没有 WMI，返回空字符串。
func windowsSerial(class, property string) string {
	return ""
}
