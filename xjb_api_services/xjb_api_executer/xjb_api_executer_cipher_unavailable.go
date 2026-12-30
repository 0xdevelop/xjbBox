//go:build !cgo || (windows && arm64)

package xjb_api_executer

// CipherAvailable 为 false 时，启用 need_encryption 会在启动时报错，下面两个函数不会被调用。
const CipherAvailable = false

func encryptText(string, string) string { return "" }

func decryptText(string, string) string { return "" }
