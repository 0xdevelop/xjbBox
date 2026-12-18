// Package xjb_uploader xjb_uploader/xjb_uploader_ftp.go
package xjb_uploader

import (
	"fmt"
	"io"
)

func uploadFTP(reader io.Reader, filename string, opt UploadOption) (string, error) {
	return "", fmt.Errorf("FTP upload not implemented")
}
