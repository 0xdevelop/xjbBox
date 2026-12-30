package xjb_api_jsonRPC_handler

import (
	"errors"
	"fmt"
	"io"
	"net/http"

	"github.com/0xdevelop/xjbBox/xjb_api_services/xjb_api_auth/xjb_api_auth_session"
	"github.com/0xdevelop/xjbBox/xjb_api_services/xjb_api_executer"
	"github.com/0xdevelop/xjbBox/xjb_api_services/xjb_api_jsonRPC/xjb_api_jsonRPC_protocol"
	"github.com/0xdevelop/xjbBox/xjb_api_services/xjb_api_jsonRPC/xjb_api_jsonRPC_request"
	"github.com/0xdevelop/xjbBox/xjb_api_services/xjb_api_jsonRPC/xjb_api_jsonRPC_response"
)

// jsonRPCMaxRequestBodySize 与 MCP、WebSocket、gRPC 的 4 MiB 请求上限一致。
const jsonRPCMaxRequestBodySize = 4 << 20

// APIJsonRPCHandler 处理 JSON-RPC HTTP 请求。通知（没有 id）执行后一律 204，不论成败都不回包。
func APIJsonRPCHandler(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, jsonRPCMaxRequestBodySize))
	if err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			xjb_api_jsonRPC_response.HandleRequestTooLarge(w)
			return
		}
		bodyErr := errors.New("body read error")
		xjb_api_jsonRPC_response.HandleResponse(w, bodyErr, nil, nil)
		return
	}

	request := &xjb_api_jsonRPC_protocol.XJBAPIJsonRPCRequest{}
	err = xjb_api_jsonRPC_request.ParserRequest(body, request)
	if err != nil {
		xjb_api_jsonRPC_response.HandleResponse(w, err, nil, request.ID)
		return
	}

	encryptionKey := fmt.Sprintf("%s/%s", r.UserAgent(), request.IDString())
	result, err := xjb_api_executer.APIExecuter(
		xjb_api_auth_session.WithBearerToken(r.Context(), r.Header.Get("Authorization")),
		request.Method,
		request.Params,
		encryptionKey,
	)
	if request.IsNotification() {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	if err != nil {
		if !errors.Is(err, xjb_api_executer.ErrInvalidCall) {
			xjb_api_jsonRPC_response.HandleServiceError(w, request.ID)
			return
		}
		xjb_api_jsonRPC_response.HandleResponse(w, &xjb_api_jsonRPC_protocol.XJBAPIJsonRPCError{
			Code:    -32602,
			Message: err.Error(),
		}, nil, request.ID)
		return
	}
	xjb_api_jsonRPC_response.HandleResponse(w, nil, &xjb_api_jsonRPC_protocol.XJBAPIJsonRPCResponse{
		Result: result,
	}, request.ID)
}
