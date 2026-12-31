// Package xjb_api_http 是 HTTP 类协议共用的端口生命周期和中性响应。
package xjb_api_http

import (
	"context"
	"errors"
	"net"
	"net/http"
	"strconv"
	"time"

	"github.com/0xdevelop/xjbBox/xjb_api_services/xjb_api_config"
	"github.com/0xdevelop/xjbBox/xjb_log"
)

const (
	readHeaderTimeout = 5 * time.Second
	shutdownTimeout   = 5 * time.Second
)

// XJBAPIHTTPServer 负责一个 HTTP 协议端口的监听和停止，JSON-RPC、MCP、WebSocket 共用。
// 零值可用。启停由入口包串行调用，本身不加锁。
type XJBAPIHTTPServer struct {
	// Name 用于日志，Scheme 是启动日志里的地址前缀。
	Name   string
	Scheme string

	server *http.Server
	served chan struct{}
}

// Start 监听端口并在后台提供服务。端口被占用时立即返回错误。
func (httpServer *XJBAPIHTTPServer) Start(bindAddress string, port int, handler http.Handler) error {
	if httpServer.server != nil {
		return errors.New(httpServer.Name + " server is already running")
	}
	listener, err := net.Listen("tcp", net.JoinHostPort(bindAddress, strconv.Itoa(port)))
	if err != nil {
		return err
	}
	server := &http.Server{Handler: handler, ReadHeaderTimeout: readHeaderTimeout}
	served := make(chan struct{})
	httpServer.server, httpServer.served = server, served
	xjb_log.LogInfof("%s server %s", httpServer.Name,
		xjb_api_config.ApiListenServingLine(httpServer.Scheme, bindAddress, port, listener.Addr().String()))
	go func() {
		defer close(served)
		if serveErr := server.Serve(listener); !errors.Is(serveErr, http.ErrServerClosed) {
			xjb_log.LogErrorf("%s server stopped unexpectedly: %v", httpServer.Name, serveErr)
		}
	}()
	return nil
}

// Stop 等在途请求结束并释放端口后返回。超过宽限期后断开剩余连接，让仍在执行的请求收到取消信号。未启动时不做任何事。
func (httpServer *XJBAPIHTTPServer) Stop() {
	if httpServer.server == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), shutdownTimeout)
	defer cancel()
	if err := httpServer.server.Shutdown(ctx); err != nil {
		xjb_log.LogErrorf("%s server did not stop in time, closing connections: %v", httpServer.Name, err)
		_ = httpServer.server.Close()
	}
	<-httpServer.served
	httpServer.server, httpServer.served = nil, nil
	xjb_log.LogInfof("%s server stopped", httpServer.Name)
}
