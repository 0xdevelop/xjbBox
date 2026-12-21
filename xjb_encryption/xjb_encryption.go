/*
Package xjb_encryption 加密库
*/
package xjb_encryption

/*
#include <stdlib.h>
#include <stdint.h>
#include <stdio.h>
#include <string.h> // 添加这一行
extern int XJB_encryptionStr(const char *inputStr,char *outputStr,const char *keyString);
extern int XJB_decryptionStr(const char *inputStr, char *outputStr, const char *keyString);
extern int xjb_dec(const char *inputStr, char **outputStr, const char *keyString);
extern int xjb_enc(const char *inputStr, char **outputStr, const char *keyString);
extern const char* XJB_getVerison();
extern int fatal_enc(const char *inputStr, char **outputStr, char *keyString);
extern int fatal_dec(const char *inputStr, char **outputStr, char *keyString);
extern char* XJB_MD5(char *inputStr);
*/
import "C"

import (
	"crypto/md5"
	"encoding/hex"
	"sync"
	"unsafe"
)

var mutex sync.Mutex

// GetEncryptionLibVersion 获取加密库版本
func GetEncryptionLibVersion() (version string) {
	mutex.Lock()         // 在函数开始处加锁
	defer mutex.Unlock() // 确保函数退出时解锁

	return C.GoString(C.XJB_getVerison())
}

func XJBMd5(srcString string) string {
	mutex.Lock()         // 在函数开始处加锁
	defer mutex.Unlock() // 确保函数退出时解锁

	srcCasting := C.CString(srcString)
	defer C.free(unsafe.Pointer(srcCasting))

	var md5Str *C.char
	md5Str = C.XJB_MD5(srcCasting)
	defer C.free(unsafe.Pointer(md5Str))

	return C.GoString(md5Str)
}

// XJBMD5EncryptionGo MD5加密
func XJBMD5EncryptionGo(str string) string {
	mutex.Lock()         // 在函数开始处加锁
	defer mutex.Unlock() // 确保函数退出时解锁

	h := md5.New()
	h.Write([]byte(str))
	return hex.EncodeToString(h.Sum(nil))
}

// XJBEncryptionGo 自定义加密
//
// Deprecated: 请使用 XJBEnc() 替代，该函数将在 v0.1.111 以后 弃用，并随时删除
func XJBEncryptionGo(srcString string, keyString string) (resultStr string) {
	mutex.Lock()         // 在函数开始处加锁
	defer mutex.Unlock() // 确保函数退出时解锁

	srcCasting := C.CString(srcString)
	defer C.free(unsafe.Pointer(srcCasting))

	cKeyString := C.CString(keyString)
	defer C.free(unsafe.Pointer(cKeyString))

	resultMemSize := C.strlen(srcCasting) * 2
	CStr := (*C.char)(unsafe.Pointer(C.malloc(resultMemSize + 8 + 2)))
	if CStr == nil {
		return "" // 或者返回一个错误
	}
	defer C.free(unsafe.Pointer(CStr))

	C.memset(unsafe.Pointer(CStr), 0, resultMemSize+8+2)
	C.XJB_encryptionStr(srcCasting, CStr, cKeyString)

	return C.GoString(CStr)
}

// XJBDecryptionGo 自定义解密
//
// Deprecated: 请使用 XJBDec() 替代，该函数将在 v0.1.111 以后 弃用，并随时删除
func XJBDecryptionGo(srcString string, keyString string) (resultStr string) {
	mutex.Lock()         // 在函数开始处加锁
	defer mutex.Unlock() // 确保函数退出时解锁

	srcCasting := C.CString(srcString)
	defer C.free(unsafe.Pointer(srcCasting))

	cKeyString := C.CString(keyString)
	defer C.free(unsafe.Pointer(cKeyString))

	resultMemSize := C.strlen(srcCasting) * 2
	CStr := (*C.char)(unsafe.Pointer(C.malloc(resultMemSize)))
	if CStr == nil {
		return "" // 或者返回一个错误
	}
	defer C.free(unsafe.Pointer(CStr))

	C.memset(unsafe.Pointer(CStr), 0, resultMemSize)
	C.XJB_decryptionStr(srcCasting, CStr, cKeyString)

	return C.GoString(CStr)
}

// XJBEncryptionGoReturnStringLength 自定义加密,并返回长度
//
// Deprecated: 请使用 XJBEnc() 替代，该函数将在 v0.1.111 以后 弃用，并随时删除
func XJBEncryptionGoReturnStringLength(srcString string, keyString string) (resultStr string, stringLength int) {
	mutex.Lock()         // 在函数开始处加锁
	defer mutex.Unlock() // 确保函数退出时解锁

	srcCasting := C.CString(srcString)
	defer C.free(unsafe.Pointer(srcCasting))

	cKeyString := C.CString(keyString)
	defer C.free(unsafe.Pointer(cKeyString))

	resultMemSize := C.strlen(srcCasting) * 2
	CStr := (*C.char)(unsafe.Pointer(C.malloc(resultMemSize + 8 + 2)))
	if CStr == nil {
		return "", 0 // 或者返回一个错误
	}
	defer C.free(unsafe.Pointer(CStr))

	C.memset(unsafe.Pointer(CStr), 0, resultMemSize+8+2)
	CStrLength := int(C.XJB_encryptionStr(srcCasting, CStr, cKeyString))

	return C.GoString(CStr), CStrLength
}

// XJBDecryptionGoWithLength 自定义解密,传入长度
//
// Deprecated: 请使用 XJBDec() 替代，该函数将在 v0.1.111 以后 弃用，并随时删除
func XJBDecryptionGoWithLength(srcString string, keyString string, stringLength int) (resultStr string) {
	mutex.Lock()         // 在函数开始处加锁
	defer mutex.Unlock() // 确保函数退出时解锁

	srcCasting := C.CString(srcString)
	defer C.free(unsafe.Pointer(srcCasting))

	cKeyString := C.CString(keyString)
	defer C.free(unsafe.Pointer(cKeyString))

	CStr := (*C.char)(unsafe.Pointer(C.malloc(C.size_t(stringLength))))
	if CStr == nil {
		return "" // 或者返回一个错误
	}
	defer C.free(unsafe.Pointer(CStr))

	C.memset(unsafe.Pointer(CStr), 0, C.size_t(stringLength))
	C.XJB_decryptionStr(srcCasting, CStr, cKeyString)

	return C.GoString(CStr)
}

// XJBEnc 加密
func XJBEnc(srcString string, keyString string) (resultStr string) {
	mutex.Lock()         // 在函数开始处加锁
	defer mutex.Unlock() // 确保函数退出时解锁

	srcCasting := C.CString(srcString)
	cKeyString := C.CString(keyString)
	defer C.free(unsafe.Pointer(srcCasting))
	defer C.free(unsafe.Pointer(cKeyString))

	var output *C.char
	length := int(C.fatal_enc(srcCasting, &output, cKeyString))

	if length <= 0 {
		return "" // 或者处理错误
	}

	result := C.GoString(output)
	C.free(unsafe.Pointer(output))

	return result
}

// XJBDec 解密
func XJBDec(srcString string, keyString string) (resultStr string) {
	mutex.Lock()         // 在函数开始处加锁
	defer mutex.Unlock() // 确保函数退出时解锁

	srcCasting := C.CString(srcString)
	cKeyString := C.CString(keyString)
	defer C.free(unsafe.Pointer(srcCasting))
	defer C.free(unsafe.Pointer(cKeyString))

	var output *C.char
	length := int(C.fatal_dec(srcCasting, &output, cKeyString))

	if length <= 0 {
		return "" // 或者处理错误
	}

	result := C.GoString(output)
	C.free(unsafe.Pointer(output))

	return result
}

// XJBEncPlus 加密Plus
func XJBEncPlus(srcString string, keyString string) (resultStr string) {
	mutex.Lock()         // 在函数开始处加锁
	defer mutex.Unlock() // 确保函数退出时解锁

	srcCasting := C.CString(srcString)
	cKeyString := C.CString(keyString)
	defer C.free(unsafe.Pointer(srcCasting))
	defer C.free(unsafe.Pointer(cKeyString))

	var output *C.char
	length := int(C.xjb_enc(srcCasting, &output, cKeyString))

	if length <= 0 {
		return "" // 或者处理错误
	}

	result := C.GoString(output)
	C.free(unsafe.Pointer(output))

	return result
}

// XJBDecPlus 解密Plus
func XJBDecPlus(srcString string, keyString string) (resultStr string) {
	mutex.Lock()         // 在函数开始处加锁
	defer mutex.Unlock() // 确保函数退出时解锁

	srcCasting := C.CString(srcString)
	cKeyString := C.CString(keyString)
	defer C.free(unsafe.Pointer(srcCasting))
	defer C.free(unsafe.Pointer(cKeyString))

	var output *C.char
	length := int(C.xjb_dec(srcCasting, &output, cKeyString))

	if length <= 0 {
		return "" // 或者处理错误
	}

	result := C.GoString(output)
	C.free(unsafe.Pointer(output))

	return result
}

func FatalEnc(srcString string, keyString string) string {
	mutex.Lock()         // 在函数开始处加锁
	defer mutex.Unlock() // 确保函数退出时解锁

	srcCasting := C.CString(srcString)
	cKeyString := C.CString(keyString)
	defer C.free(unsafe.Pointer(srcCasting))
	defer C.free(unsafe.Pointer(cKeyString))

	var output *C.char
	length := int(C.fatal_enc(srcCasting, &output, cKeyString))
	defer C.free(unsafe.Pointer(output)) // Ensure we free the memory allocated in C

	if length <= 0 {
		return ""
	}

	return C.GoString(output)
}

func FatalDec(srcString string, keyString string) string {
	mutex.Lock()         // 在函数开始处加锁
	defer mutex.Unlock() // 确保函数退出时解锁

	srcCasting := C.CString(srcString)
	cKeyString := C.CString(keyString)
	defer C.free(unsafe.Pointer(srcCasting))
	defer C.free(unsafe.Pointer(cKeyString))

	var output *C.char
	length := int(C.fatal_dec(srcCasting, &output, cKeyString))
	defer C.free(unsafe.Pointer(output)) // Ensure we free the memory allocated in C

	if length <= 0 {
		return ""
	}

	return C.GoString(output)
}
