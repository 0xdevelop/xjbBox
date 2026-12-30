package xjb_api_executer

import (
	"encoding/json"

	"github.com/0xdevelop/xjbBox/xjb_api_services/xjb_api_config"
	"github.com/0xdevelop/xjbBox/xjb_api_services/xjb_api_error_code"
	"github.com/0xdevelop/xjbBox/xjb_encryption"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// XJBAPICallToolResult 是四种协议共用的 MCP CallToolResult，编码时固定带上 isError。
type XJBAPICallToolResult struct {
	*mcp.CallToolResult
}

func (result *XJBAPICallToolResult) MarshalJSON() ([]byte, error) {
	return MarshalCallToolResult(result.CallToolResult, nil)
}

func MarshalCallToolResult(result *mcp.CallToolResult, meta map[string]interface{}) ([]byte, error) {
	encoded, err := json.Marshal(result)
	if err != nil {
		return nil, err
	}
	wire := make(map[string]interface{})
	if err = json.Unmarshal(encoded, &wire); err != nil {
		return nil, err
	}
	wire["isError"] = result.IsError
	if meta != nil {
		wire["_meta"] = meta
	}
	return json.Marshal(wire)
}

func finish(value interface{}, resultErr error, encryptionKey string) (*XJBAPICallToolResult, error) {
	errorCode := xjb_api_error_code.Success
	errorMessage := ""
	if resultErr != nil {
		businessError, ok := xjb_api_error_code.As(resultErr)
		if !ok {
			return nil, resultErr
		}
		errorCode = businessError.Code
		errorMessage = businessError.Message
	}

	content, err := resultContentText(value, errorCode, errorMessage, encryptionKey)
	if err != nil {
		return nil, err
	}

	// resultType is wire-only in the MCP SDK, so initialize it through the
	// public JSON representation before all protocol adapters serialize it.
	result := &mcp.CallToolResult{}
	if err = json.Unmarshal([]byte(`{"content":[],"resultType":"complete"}`), result); err != nil {
		return nil, err
	}
	result.Meta = mcp.Meta{
		mcp.MetaKeyServerInfo: &mcp.Implementation{
			Name:    xjb_api_config.ServerName,
			Version: xjb_api_config.ServerVersion,
		},
	}
	result.Content = []mcp.Content{
		&mcp.TextContent{Text: content},
	}
	result.IsError = errorCode != xjb_api_error_code.Success
	return &XJBAPICallToolResult{CallToolResult: result}, nil
}

func resultContentText(value interface{}, errorCode int, errorMessage string, encryptionKey string) (string, error) {
	if errorCode != xjb_api_error_code.Success {
		encoded, err := json.Marshal(map[string]interface{}{
			"error_code": errorCode,
			"error_msg":  errorMessage,
		})
		return string(encoded), err
	}

	encoded, err := json.Marshal(value)
	if err != nil {
		return "", err
	}
	if xjb_api_config.CurrentApiCfg != nil && xjb_api_config.CurrentApiCfg.NeedEncryption {
		return xjb_encryption.XJBEnc(string(encoded), encryptionKey), nil
	}
	if text, ok := value.(string); ok {
		return text, nil
	}
	return string(encoded), nil
}
