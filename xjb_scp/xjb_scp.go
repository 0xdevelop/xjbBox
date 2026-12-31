// Package xjb_scp 提供 SCP 文件下载。
package xjb_scp

import (
	"context"
	"os"

	"github.com/0xdevelop/xjbBox/xjb_encryption"
	"github.com/0xdevelop/xjbBox/xjb_files"
	"github.com/0xdevelop/xjbBox/xjb_log"
	"github.com/bramvdbogaerde/go-scp"
	"github.com/bramvdbogaerde/go-scp/auth"
	"golang.org/x/crypto/ssh"
)

// XJBToolsScpSetup 初始化SCP连接
func XJBToolsScpSetup(addressIPAndPort, userName, password string) scp.Client {
	clientConfig, _ := auth.PasswordKey(userName, password, ssh.InsecureIgnoreHostKey())
	client := scp.NewClient(addressIPAndPort, &clientConfig)

	err := client.Connect()
	if err != nil {
		xjb_log.LogErrorf("无法连接服务器: %s", err)
	}
	return client
}

// XJBToolsScpDownloadFileAndResult 使用SCP 下载文件
// Return [bool] 是否成功
func XJBToolsScpDownloadFileAndResult(addressIPAndPort, userName, password, srcFilePath, saveFilePath string) bool {
	client := XJBToolsScpSetup(addressIPAndPort, userName, password)

	f, err := os.OpenFile(saveFilePath, os.O_RDWR|os.O_CREATE, 0777)
	if err != nil {
		xjb_log.LogErrorf("保存文件失败")
		return false
	}
	defer f.Close()

	err = client.CopyFromRemote(context.Background(), f, srcFilePath)
	if err != nil {
		xjb_log.LogErrorf("下载文件失败：%s", err.Error())
		return false
	}

	noenStr, _ := xjb_files.XJBToolsFileRead(saveFilePath)
	enStr := xjb_encryption.XJBEncryptionGo(noenStr, "iPollo")

	if len(enStr) > 0 {
		isOK := xjb_files.XJBToolsFileWrite(saveFilePath, enStr)
		if isOK == false {
			return false
		}
	}

	defer client.Close()
	return true
}
