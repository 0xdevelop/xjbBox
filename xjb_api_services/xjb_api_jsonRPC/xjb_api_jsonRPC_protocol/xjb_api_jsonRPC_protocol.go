package xjb_api_jsonRPC_protocol

import "encoding/json"

// XJBAPIJsonRPCRequest JSON-RPC 请求和响应结构
type XJBAPIJsonRPCRequest struct {
	Method  string          `json:"method"`
	Params  interface{}     `json:"params"`
	JsonRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
}

func (r *XJBAPIJsonRPCRequest) IsNotification() bool {
	return len(r.ID) == 0
}

func (r *XJBAPIJsonRPCRequest) IDString() string {
	if len(r.ID) == 0 {
		return ""
	}

	var idString string
	if err := json.Unmarshal(r.ID, &idString); err == nil {
		return idString
	}
	return string(r.ID)
}

type XJBAPIJsonRPCResponse struct {
	Result  interface{}         `json:"result,omitempty"`
	Error   *XJBAPIJsonRPCError `json:"error,omitempty"`
	JsonRPC string              `json:"jsonrpc"`
	ID      json.RawMessage     `json:"id"`
}

type XJBAPIJsonRPCError struct {
	Code    int64       `json:"code"`
	Message string      `json:"message"`
	Data    interface{} `json:"data,omitempty"`
}

func (e *XJBAPIJsonRPCError) Error() string {
	return e.Message
}
