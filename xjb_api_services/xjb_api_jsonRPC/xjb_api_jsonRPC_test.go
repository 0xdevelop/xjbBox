package xjb_api_jsonRPC

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/0xdevelop/xjbBox/xjb_api_services/xjb_api_config"
	"github.com/0xdevelop/xjbBox/xjb_api_services/xjb_api_error_code"
	"github.com/0xdevelop/xjbBox/xjb_api_services/xjb_api_jsonRPC/xjb_api_jsonRPC_handler"
	"github.com/0xdevelop/xjbBox/xjb_api_services/xjb_api_jsonRPC/xjb_api_jsonRPC_protocol"
	"github.com/0xdevelop/xjbBox/xjb_api_services/xjb_api_method"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func loadTestMethod() {
	xjb_api_method.Reset()
	if err := xjb_api_method.Register(xjb_api_method.XJBAPIMethod{
		Name:        "test",
		Description: "检查统一 API 调用链是否可用",
		Access:      xjb_api_method.XJBAPIMethodAccessPublic,
		InputSchema: map[string]interface{}{
			"type":                 "object",
			"additionalProperties": false,
		},
		Execute: func(context.Context, map[string]interface{}) (interface{}, error) {
			return "this is test method, request is success", nil
		},
	}); err != nil {
		panic(err)
	}
}

func TestJSONRPCRegisteredMethod(t *testing.T) {
	if err := xjb_api_config.SetServerIdentity("test_api_services", "v0.0.1"); err != nil {
		t.Fatal(err)
	}
	loadTestMethod()
	xjb_api_config.CurrentApiCfg = &xjb_api_config.XJBAPIConfig{}
	requestBody := []byte(`{
		"jsonrpc": "2.0",
		"id": 1,
		"method": "tools/call",
		"params": {
			"name": "test",
			"arguments": {}
		}
	}`)
	request := httptest.NewRequest(http.MethodPost, "/", bytes.NewReader(requestBody))
	request.Header.Set("User-Agent", "test-client/1.0")
	response := httptest.NewRecorder()

	xjb_api_jsonRPC_handler.APIJsonRPCHandler(response, request)

	if response.Code != http.StatusOK {
		t.Fatalf("unexpected status: %d", response.Code)
	}

	var rpcResponse struct {
		Result *mcp.CallToolResult                          `json:"result"`
		Error  *xjb_api_jsonRPC_protocol.XJBAPIJsonRPCError `json:"error"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &rpcResponse); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if rpcResponse.Error != nil {
		t.Fatalf("unexpected JSON-RPC error: %v", rpcResponse.Error)
	}
	if rpcResponse.Result == nil {
		t.Fatalf("missing result: %#v", rpcResponse)
	}
	contentText := resultText(t, rpcResponse.Result)
	if rpcResponse.Result.IsError || rpcResponse.Result.StructuredContent != nil ||
		contentText != "this is test method, request is success" {
		t.Fatalf("unexpected result: %#v", rpcResponse.Result)
	}
	var wireResponse struct {
		Result struct {
			Meta       map[string]interface{} `json:"_meta"`
			IsError    *bool                  `json:"isError"`
			ResultType string                 `json:"resultType"`
		} `json:"result"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &wireResponse); err != nil {
		t.Fatalf("decode response wire fields: %v", err)
	}
	serverInfo, ok := wireResponse.Result.Meta[mcp.MetaKeyServerInfo].(map[string]interface{})
	if !ok || wireResponse.Result.IsError == nil ||
		*wireResponse.Result.IsError ||
		wireResponse.Result.ResultType != "complete" ||
		serverInfo["name"] != xjb_api_config.ServerName ||
		serverInfo["version"] != xjb_api_config.ServerVersion {
		t.Fatalf("unexpected response wire fields: %#v", wireResponse.Result)
	}
}

func TestJSONRPCBusinessErrorUsesNormalResult(t *testing.T) {
	loadTestMethod()
	xjb_api_config.CurrentApiCfg = &xjb_api_config.XJBAPIConfig{}
	requestBody := []byte(`{
		"jsonrpc": "2.0",
		"id": 1,
		"method": "tools/call",
		"params": {
			"name": "no.such.method",
			"arguments": {
				"phone": "+8613800000000"
			}
		}
	}`)
	request := httptest.NewRequest(http.MethodPost, "/", bytes.NewReader(requestBody))
	request.Header.Set("User-Agent", "test-client/1.0")
	response := httptest.NewRecorder()

	xjb_api_jsonRPC_handler.APIJsonRPCHandler(response, request)

	if response.Code != http.StatusOK {
		t.Fatalf("unexpected status: %d", response.Code)
	}
	var rpcResponse struct {
		Result *mcp.CallToolResult                          `json:"result"`
		Error  *xjb_api_jsonRPC_protocol.XJBAPIJsonRPCError `json:"error"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &rpcResponse); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if rpcResponse.Result == nil {
		t.Fatalf("missing result: %#v", rpcResponse)
	}
	errorContent := decodeErrorContent(t, rpcResponse.Result)
	if rpcResponse.Error != nil || rpcResponse.Result.StructuredContent != nil ||
		!rpcResponse.Result.IsError ||
		errorContent["error_code"] != float64(xjb_api_error_code.MethodNotFound) ||
		errorContent["error_msg"] != "method not found" {
		t.Fatalf("unexpected response: %#v", rpcResponse)
	}
}

func TestJSONRPCRejectsDirectBusinessMethod(t *testing.T) {
	loadTestMethod()
	xjb_api_config.CurrentApiCfg = &xjb_api_config.XJBAPIConfig{}
	requestBody := []byte(`{
		"jsonrpc": "2.0",
		"id": 1,
		"method": "test",
		"params": {}
	}`)
	request := httptest.NewRequest(http.MethodPost, "/", bytes.NewReader(requestBody))
	request.Header.Set("User-Agent", "test-client/1.0")
	response := httptest.NewRecorder()

	xjb_api_jsonRPC_handler.APIJsonRPCHandler(response, request)

	var rpcResponse struct {
		Result *mcp.CallToolResult                          `json:"result"`
		Error  *xjb_api_jsonRPC_protocol.XJBAPIJsonRPCError `json:"error"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &rpcResponse); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if rpcResponse.Result != nil || rpcResponse.Error == nil ||
		rpcResponse.Error.Code != -32602 {
		t.Fatalf("unexpected response: %#v", rpcResponse)
	}
}

func resultText(t *testing.T, result *mcp.CallToolResult) string {
	t.Helper()
	if result == nil || len(result.Content) != 1 {
		t.Fatalf("unexpected content: %#v", result)
	}
	textContent, ok := result.Content[0].(*mcp.TextContent)
	if !ok {
		t.Fatalf("unexpected content type: %#v", result.Content[0])
	}
	return textContent.Text
}

func decodeErrorContent(t *testing.T, result *mcp.CallToolResult) map[string]interface{} {
	t.Helper()
	errorContent := make(map[string]interface{})
	if err := json.Unmarshal([]byte(resultText(t, result)), &errorContent); err != nil {
		t.Fatalf("decode error content: %v", err)
	}
	return errorContent
}
