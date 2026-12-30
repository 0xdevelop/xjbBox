package xjb_api_jsonRPC

import (
	"context"
	"errors"
	"net"
	"net/http"
	"strconv"
	"time"

	"github.com/0xdevelop/xjbBox/xjb_api_services/xjb_api_common"
	"github.com/0xdevelop/xjbBox/xjb_api_services/xjb_api_config"
	"github.com/0xdevelop/xjbBox/xjb_api_services/xjb_api_config/xjb_api_config_jsonRPC"
	"github.com/0xdevelop/xjbBox/xjb_api_services/xjb_api_jsonRPC/xjb_api_jsonRPC_handler"
	"github.com/0xdevelop/xjbBox/xjb_log"
	"github.com/gorilla/mux"
)

var httpServer *http.Server

func StartAPIServiceWithJsonRPC(apiCfgJsonRPC *xjb_api_config_jsonRPC.XJBAPIConfigJsonRPC) error {
	if apiCfgJsonRPC == nil {
		return errors.New("JSON-RPC API config is nil")
	}
	if httpServer != nil {
		return errors.New("JSON-RPC API server is already running")
	}
	xjb_api_config_jsonRPC.CurrentAPICfgJsonRPC = apiCfgJsonRPC

	if apiCfgJsonRPC.Port < 1 || apiCfgJsonRPC.Port > 65535 {
		return errors.New("api port must be between 1 and 65535")
	}
	if apiCfgJsonRPC.BindAddress == "" {
		return errors.New("api_cfg.api_cfg_jsonRPC.bind_address is required")
	}

	muxRouter := mux.NewRouter()
	//muxRouter.Use(xjb_api_jsonRPC_handler.Middleware) // 使用中间件
	muxRouter.HandleFunc("/", xjb_api_common.HomeHandler).Methods("GET")
	muxRouter.HandleFunc("/", xjb_api_jsonRPC_handler.APIJsonRPCHandler).Methods("POST")
	muxRouter.HandleFunc("/robots.txt", xjb_api_common.RobotsHandler).Methods("GET")
	muxRouter.NotFoundHandler = http.HandlerFunc(xjb_api_common.HomeHandler)
	muxRouter.MethodNotAllowedHandler = http.HandlerFunc(xjb_api_common.HomeHandler)

	addr := net.JoinHostPort(apiCfgJsonRPC.BindAddress, strconv.Itoa(apiCfgJsonRPC.Port))
	listener, err := net.Listen("tcp", addr)
	if err != nil {
		return err
	}

	server := &http.Server{
		Addr:              listener.Addr().String(),
		Handler:           muxRouter,
		ReadHeaderTimeout: 5 * time.Second,
	}
	httpServer = server
	go func() {
		xjb_log.LogInfof("API server %s", xjb_api_config.ApiListenServingLine("http", apiCfgJsonRPC.BindAddress, apiCfgJsonRPC.Port, listener.Addr().String()))
		if serveErr := server.Serve(listener); serveErr != nil && !errors.Is(serveErr, http.ErrServerClosed) {
			xjb_log.LogErrorf("Failed to start HTTP server: %v\n", serveErr)
		}
	}()
	return nil
}

func StopApiServiceWithJsonRPC() {
	server := httpServer
	if server == nil {
		xjb_log.LogInfof("API server is not running")
		return
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	xjb_log.LogInfof("Shutting down API server...")
	if err := server.Shutdown(ctx); err != nil {
		xjb_log.LogErrorf("Error shutting down API server: %v\n", err)
		// 宽限期已过：断开剩余连接，让仍在执行的请求收到取消信号。
		_ = server.Close()
	} else {
		xjb_log.LogInfof("API server stopped successfully")
	}
	httpServer = nil
}
