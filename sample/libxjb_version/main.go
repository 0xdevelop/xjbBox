// 读取 libxjb 的版本，用来确认各平台链接到的是同一份库。
package main

import (
	"fmt"

	"github.com/0xdevelop/xjbBox/xjb_encryption"
)

func main() {
	fmt.Println(xjb_encryption.GetEncryptionLibVersion())
}
