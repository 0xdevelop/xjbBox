// Package xjb_uploader xjb_uploader/xjb_uploader_scp.go
package xjb_uploader

import (
	"fmt"
	"io"
)

func uploadSCP(reader io.Reader, filename string, opt UploadOption) (string, error) {
	return "", fmt.Errorf("SCP upload not implemented")
}
