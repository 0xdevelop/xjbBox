package xjb_api_websocket

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/0xdevelop/xjbBox/xjb_api_services/xjb_api_auth/xjb_api_auth_session"
	"github.com/0xdevelop/xjbBox/xjb_api_services/xjb_api_common"
	"github.com/0xdevelop/xjbBox/xjb_api_services/xjb_api_config"
	"github.com/0xdevelop/xjbBox/xjb_api_services/xjb_api_config/xjb_api_config_websocket"
	"github.com/0xdevelop/xjbBox/xjb_api_services/xjb_api_executer"
	"github.com/0xdevelop/xjbBox/xjb_api_services/xjb_api_jsonRPC/xjb_api_jsonRPC_protocol"
	"github.com/0xdevelop/xjbBox/xjb_api_services/xjb_api_jsonRPC/xjb_api_jsonRPC_request"
	"github.com/0xdevelop/xjbBox/xjb_api_services/xjb_api_jsonRPC/xjb_api_jsonRPC_response"
	"github.com/0xdevelop/xjbBox/xjb_log"
	"github.com/coder/websocket"
)

const (
	webSocketMaxMessageSize = 4 << 20
	// webSocketMaxConcurrentCalls 是单条连接同时执行的调用上限，达到后暂停读取，由 TCP 反压客户端。
	webSocketMaxConcurrentCalls = 64
)

var (
	webSocketHTTPServer *http.Server
	webSocketCancel     context.CancelFunc
	webSocketHandlers   sync.WaitGroup
)

func newWebSocketHandler(
	serverContext context.Context,
	apiCfgWebSocket *xjb_api_config_websocket.XJBAPIConfigWebSocket,
) http.Handler {
	muxRouter := http.NewServeMux()
	muxRouter.HandleFunc("GET /robots.txt", xjb_api_common.RobotsHandler)
	muxRouter.HandleFunc("GET /{$}", func(
		writer http.ResponseWriter,
		request *http.Request,
	) {
		if !strings.EqualFold(request.Header.Get("Upgrade"), "websocket") {
			xjb_api_common.HomeHandler(writer, request)
			return
		}
		serveWebSocket(
			serverContext,
			apiCfgWebSocket,
			writer,
			request,
		)
	})
	muxRouter.HandleFunc("/", xjb_api_common.HomeHandler)
	return muxRouter
}

func serveWebSocket(
	serverContext context.Context,
	apiCfgWebSocket *xjb_api_config_websocket.XJBAPIConfigWebSocket,
	writer http.ResponseWriter,
	request *http.Request,
) {
	// 必须在升级前计数：升级后连接脱离 http.Server 管理，停止流程可能已经开始等待。
	webSocketHandlers.Add(1)
	defer webSocketHandlers.Done()
	connection, err := websocket.Accept(
		writer,
		request,
		&websocket.AcceptOptions{
			OriginPatterns: apiCfgWebSocket.AllowedOrigins,
		},
	)
	if err != nil {
		xjb_log.LogErrorf("Failed to accept WebSocket connection: %v", err)
		return
	}
	defer connection.CloseNow()
	connection.SetReadLimit(webSocketMaxMessageSize)
	handleWebSocketConnection(
		xjb_api_auth_session.WithBearerToken(serverContext, request.Header.Get("Authorization")),
		connection,
		request.UserAgent(),
	)
}

// handleWebSocketConnection 并发执行同一连接上的调用，慢调用不阻塞后续调用。
// 响应按完成顺序写回，调用方用 id 对应请求。连接断开时取消仍在执行的调用。
func handleWebSocketConnection(
	serverContext context.Context,
	connection *websocket.Conn,
	userAgent string,
) {
	ctx, cancel := context.WithCancel(serverContext)
	var calls sync.WaitGroup
	defer calls.Wait()
	defer cancel()
	slots := make(chan struct{}, webSocketMaxConcurrentCalls)

	for {
		messageType, payload, readErr := connection.Read(ctx)
		if readErr != nil {
			if ctx.Err() == nil &&
				websocket.CloseStatus(readErr) != websocket.StatusNormalClosure &&
				websocket.CloseStatus(readErr) != websocket.StatusGoingAway {
				xjb_log.LogErrorf(
					"WebSocket read failed: %v",
					readErr,
				)
			}
			return
		}
		if messageType != websocket.MessageText {
			_ = connection.Close(
				websocket.StatusUnsupportedData,
				"JSON text messages are required",
			)
			return
		}

		select {
		case slots <- struct{}{}:
		case <-ctx.Done():
			return
		}
		calls.Add(1)
		go func() {
			defer calls.Done()
			defer func() { <-slots }()
			answerWebSocketRequest(ctx, connection, payload, userAgent)
		}()
	}
}

func answerWebSocketRequest(
	ctx context.Context,
	connection *websocket.Conn,
	payload []byte,
	userAgent string,
) {
	responsePayload, notification, err := processWebSocketRequest(ctx, payload, userAgent)
	if err != nil {
		xjb_log.LogErrorf("WebSocket response encode failed: %v", err)
		return
	}
	if notification {
		return
	}
	if err = connection.Write(ctx, websocket.MessageText, responsePayload); err != nil && ctx.Err() == nil {
		xjb_log.LogErrorf("WebSocket response write failed: %v", err)
	}
}

func processWebSocketRequest(
	ctx context.Context,
	payload []byte,
	userAgent string,
) ([]byte, bool, error) {
	request := &xjb_api_jsonRPC_protocol.XJBAPIJsonRPCRequest{}
	if err := xjb_api_jsonRPC_request.ParserRequest(payload, request); err != nil {
		responsePayload, encodeErr := xjb_api_jsonRPC_response.Encode(nil, err, request.ID)
		return responsePayload, false, encodeErr
	}
	encryptionKey := fmt.Sprintf("%s/%s", userAgent, request.IDString())
	result, err := xjb_api_executer.APIExecuter(
		ctx,
		request.Method,
		request.Params,
		encryptionKey,
	)
	// 通知不论成败都不回包。
	if request.IsNotification() {
		return nil, true, nil
	}
	if err != nil {
		// 单次调用失败只回本次请求的错误，同一连接上的其他调用不受影响。
		rpcError := &xjb_api_jsonRPC_protocol.XJBAPIJsonRPCError{Code: -32603, Message: xjb_api_executer.ErrInternal.Error()}
		if errors.Is(err, xjb_api_executer.ErrInvalidCall) {
			rpcError = &xjb_api_jsonRPC_protocol.XJBAPIJsonRPCError{Code: -32602, Message: err.Error()}
		}
		responsePayload, encodeErr := xjb_api_jsonRPC_response.Encode(nil, rpcError, request.ID)
		return responsePayload, false, encodeErr
	}
	responsePayload, err := xjb_api_jsonRPC_response.Encode(result, nil, request.ID)
	return responsePayload, false, err
}

func StartAPIServiceWithWebSocket(
	apiCfgWebSocket *xjb_api_config_websocket.XJBAPIConfigWebSocket,
) error {
	if apiCfgWebSocket == nil {
		return errors.New("WebSocket API config is nil")
	}
	if webSocketHTTPServer != nil {
		return errors.New("WebSocket API server is already running")
	}
	xjb_api_config_websocket.CurrentAPICfgWebSocket = apiCfgWebSocket
	if apiCfgWebSocket.Port < 1 || apiCfgWebSocket.Port > 65535 {
		return errors.New("WebSocket API port must be between 1 and 65535")
	}
	if apiCfgWebSocket.BindAddress == "" {
		return errors.New("api_cfg.api_cfg_websocket.bind_address is required")
	}

	addr := net.JoinHostPort(apiCfgWebSocket.BindAddress, strconv.Itoa(apiCfgWebSocket.Port))
	listener, err := net.Listen("tcp", addr)
	if err != nil {
		return err
	}

	serverContext, cancel := context.WithCancel(context.Background())
	server := &http.Server{
		Addr:              addr,
		Handler:           newWebSocketHandler(serverContext, apiCfgWebSocket),
		ReadHeaderTimeout: 5 * time.Second,
	}
	webSocketCancel = cancel
	webSocketHTTPServer = server
	go func() {
		xjb_log.LogInfof("WebSocket server %s", xjb_api_config.ApiListenServingLine("ws", apiCfgWebSocket.BindAddress, apiCfgWebSocket.Port, listener.Addr().String()))
		if serveErr := server.Serve(listener); serveErr != nil &&
			!errors.Is(serveErr, http.ErrServerClosed) {
			xjb_log.LogErrorf(
				"WebSocket server stopped unexpectedly: %v",
				serveErr,
			)
		}
	}()
	return nil
}

func StopApiServiceWithWebSocket() {
	server := webSocketHTTPServer
	if server == nil {
		xjb_log.LogInfof("WebSocket server is not running")
		return
	}
	if webSocketCancel != nil {
		webSocketCancel()
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	xjb_log.LogInfof("Shutting down WebSocket server...")
	if err := server.Shutdown(ctx); err != nil {
		xjb_log.LogErrorf("Error shutting down WebSocket server: %v", err)
		_ = server.Close()
	} else {
		xjb_log.LogInfof("WebSocket server stopped successfully")
	}
	handlersDone := make(chan struct{})
	go func() {
		webSocketHandlers.Wait()
		close(handlersDone)
	}()
	select {
	case <-handlersDone:
	case <-ctx.Done():
		xjb_log.LogErrorf("WebSocket connections did not exit before shutdown timeout")
	}
	webSocketHTTPServer = nil
	webSocketCancel = nil
}
