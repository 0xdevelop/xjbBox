//go:build cgo && !(windows && arm64)

package xjb_api_executer

import "github.com/0xdevelop/xjbBox/xjb_encryption"

// CipherAvailable 报告本次构建能否使用 need_encryption。加解密依赖 C 静态库。
const CipherAvailable = true

func encryptText(text string, key string) string { return xjb_encryption.XJBEnc(text, key) }

func decryptText(text string, key string) string { return xjb_encryption.XJBDec(text, key) }
