package xjb_http

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"strings"
)

// RequestConfig 请求配置
// Url
// ExtendHeaders 说明：
// Content-Type  or User-Agent or Authorization ...
type RequestConfig struct {
	Url           string
	ExtendHeaders map[string]string
}

// DoRequestWithPost 发送 POST 请求，支持 JSON、map、struct、string []byte
func DoRequestWithPost(reqCfg RequestConfig, data interface{}, endFunc func(resp []byte, err error)) {
	var buffer io.Reader
	contentType := "application/x-www-form-urlencoded"
	switch d := data.(type) {
	case string:
		buffer = strings.NewReader(d)
	case []byte:
		buffer = bytes.NewReader(d)
	default:
		contentType = "application/json"
		jsonData, err := json.Marshal(d)
		if err != nil {
			endFunc(nil, err)
			return
		}
		buffer = bytes.NewBuffer(jsonData)
	}

	req, err := http.NewRequest("POST", reqCfg.Url, buffer)
	if err != nil {
		endFunc(nil, err)
		return
	}

	req.Header.Set("Content-Type", contentType)

	for key, val := range reqCfg.ExtendHeaders {
		req.Header.Set(key, val)
	}

	client := &http.Client{}
	resp, err := client.Do(req)
	if err != nil {
		endFunc(nil, err)
		return
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		endFunc(nil, err)
		return
	}

	endFunc(body, nil)
}
