/*
Package xjb_files 文件处理工具
*/
package xjb_files

import (
	"os"
	"path"

	"github.com/0xdevelop/xjbBox/xjb_string"
)

func XJBToolsFileRead(filePath string) (string, error) {
	content, err := os.ReadFile(filePath)
	return string(content), err
}
func XJBToolsFileWrite(filePath, content string) bool {
	err := os.WriteFile(filePath, xjb_string.XJBString2Bytes(content), 0755)

	if err != nil {
		return false
	}
	return true
}

func XJBToolsFileRemoveAllInDir(dirPath string) {
	dir, err := os.ReadDir(dirPath)

	if err != nil {
		XJBCheckDirisNoneToCreate(dirPath)
		return
	}

	for _, d := range dir {
		filePath := path.Join([]string{dirPath, d.Name()}...)
		os.Remove(filePath)
	}
}

func XJBToolsFileRemoveAllKeepRunLog(dirPath string) {
	//dir, err := ioutil.ReadDir(dirPath)
	dir, err := os.ReadDir(dirPath)
	if err != nil {
		XJBCheckDirisNoneToCreate(dirPath)
		return
	}

	for _, d := range dir {
		if d.Name() != "run.log" {
			filePath := path.Join([]string{dirPath, d.Name()}...)
			os.Remove(filePath)
		}
	}
}

func XJBCheckDirisNoneToCreate(dirName string) {
	_, exist := os.Stat(dirName)
	if os.IsNotExist(exist) {
		os.Mkdir(dirName, os.ModePerm)
	}
}
