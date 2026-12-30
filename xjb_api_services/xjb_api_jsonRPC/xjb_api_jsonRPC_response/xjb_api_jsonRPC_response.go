package xjb_api_jsonRPC_response

import (
	"encoding/json"
	"errors"
	"net/http"

	"github.com/0xdevelop/xjbBox/xjb_api_services/xjb_api_config/xjb_api_config_jsonRPC"
	"github.com/0xdevelop/xjbBox/xjb_api_services/xjb_api_jsonRPC/xjb_api_jsonRPC_protocol"
	"github.com/0xdevelop/xjbBox/xjb_log"
)

func Encode(
	result interface{},
	responseErr error,
	requestID json.RawMessage,
) ([]byte, error) {
	response := &xjb_api_jsonRPC_protocol.XJBAPIJsonRPCResponse{
		Result:  result,
		JsonRPC: xjb_api_config_jsonRPC.JSONRPCVersion,
		ID:      requestID,
	}
	if responseErr != nil {
		var rpcError *xjb_api_jsonRPC_protocol.XJBAPIJsonRPCError
		if errors.As(responseErr, &rpcError) {
			response.Error = rpcError
		} else {
			response.Error = &xjb_api_jsonRPC_protocol.XJBAPIJsonRPCError{
				Code:    -32603,
				Message: responseErr.Error(),
			}
		}
		response.Result = nil
	}
	return json.Marshal(response)
}

func HandleResponse(
	w http.ResponseWriter,
	err error,
	resp *xjb_api_jsonRPC_protocol.XJBAPIJsonRPCResponse,
	reqCode json.RawMessage,
) {
	handleResponse(w, http.StatusOK, err, resp, reqCode)
}

func HandleServiceError(
	w http.ResponseWriter,
	reqCode json.RawMessage,
) {
	handleResponse(
		w,
		http.StatusInternalServerError,
		errors.New("internal service error"),
		nil,
		reqCode,
	)
}

// HandleRequestTooLarge 回应超过大小上限的请求。此时请求体没有读完，拿不到 id。
func HandleRequestTooLarge(w http.ResponseWriter) {
	handleResponse(
		w,
		http.StatusRequestEntityTooLarge,
		&xjb_api_jsonRPC_protocol.XJBAPIJsonRPCError{Code: -32600, Message: "request body too large"},
		nil,
		nil,
	)
}

func handleResponse(
	w http.ResponseWriter,
	statusCode int,
	err error,
	resp *xjb_api_jsonRPC_protocol.XJBAPIJsonRPCResponse,
	reqCode json.RawMessage,
) {
	w.Header().Set("Content-Type", "application/json")

	var result interface{}
	if resp != nil {
		result = resp.Result
	}
	payload, encodeErr := Encode(result, err, reqCode)
	if encodeErr != nil {
		xjb_log.LogErrorf("Failed to encode JSON response[%v]", http.StatusInternalServerError)
		w.WriteHeader(http.StatusInternalServerError)
		return
	}
	w.WriteHeader(statusCode)
	if _, writeErr := w.Write(payload); writeErr != nil {
		xjb_log.LogErrorf("Failed to write JSON response: %v", writeErr)
	}
}
