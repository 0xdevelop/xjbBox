package xjb_api_mcp

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"strconv"
	"time"

	"github.com/0xdevelop/xjbBox/xjb_api_services/xjb_api_common"
	"github.com/0xdevelop/xjbBox/xjb_api_services/xjb_api_config"
	"github.com/0xdevelop/xjbBox/xjb_api_services/xjb_api_mcp/xjb_api_config_mcp"
	"github.com/0xdevelop/xjbBox/xjb_log"
)

var mcpHTTPServer *http.Server

func StartAPIServiceWithMCP(apiCfgMCP *xjb_api_config_mcp.APIConfigMCP) error {
	if apiCfgMCP == nil {
		return errors.New("MCP API config is nil")
	}
	if mcpHTTPServer != nil {
		return errors.New("MCP API server is already running")
	}
	xjb_api_config_mcp.CurrentAPICfgMCP = apiCfgMCP

	if apiCfgMCP.MCPTransportType == "" {
		apiCfgMCP.MCPTransportType = xjb_api_config_mcp.MCPTransportTypeStreamableHTTP
	}
	if apiCfgMCP.MCPTransportType != xjb_api_config_mcp.MCPTransportTypeStreamableHTTP {
		return fmt.Errorf(
			"MCP transport [%s] is not supported; use [%s]",
			apiCfgMCP.MCPTransportType,
			xjb_api_config_mcp.MCPTransportTypeStreamableHTTP,
		)
	}
	if apiCfgMCP.Port < 1 || apiCfgMCP.Port > 65535 {
		return errors.New("MCP API port must be between 1 and 65535")
	}
	if apiCfgMCP.BindAddress == "" {
		return errors.New("api_cfg.api_cfg_mcp.bind_address is required")
	}

	muxRouter := http.NewServeMux()
	muxRouter.HandleFunc("GET /{$}", xjb_api_common.HomeHandler)
	muxRouter.HandleFunc("GET /robots.txt", xjb_api_common.RobotsHandler)
	muxRouter.Handle("POST /{$}", newMCPHTTPHandler())
	muxRouter.HandleFunc("/", xjb_api_common.HomeHandler)

	addr := net.JoinHostPort(apiCfgMCP.BindAddress, strconv.Itoa(apiCfgMCP.Port))
	listener, err := net.Listen("tcp", addr)
	if err != nil {
		return err
	}

	server := &http.Server{
		Addr:              addr,
		Handler:           muxRouter,
		ReadHeaderTimeout: 5 * time.Second,
	}
	mcpHTTPServer = server
	go func() {
		xjb_log.LogInfof("MCP server %s", xjb_api_config.ApiListenServingLine("http", apiCfgMCP.BindAddress, apiCfgMCP.Port, listener.Addr().String()))
		if serveErr := server.Serve(listener); serveErr != nil &&
			!errors.Is(serveErr, http.ErrServerClosed) {
			xjb_log.LogErrorf("MCP server stopped unexpectedly: %v", serveErr)
		}
	}()
	return nil
}

func StopApiServiceWithMCP() {
	if mcpHTTPServer == nil {
		xjb_log.LogInfof("MCP server is not running")
		return
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	xjb_log.LogInfof("Shutting down MCP server...")
	if err := mcpHTTPServer.Shutdown(ctx); err != nil {
		xjb_log.LogErrorf("Error shutting down MCP server: %v", err)
	} else {
		xjb_log.LogInfof("MCP server stopped successfully")
	}
	mcpHTTPServer = nil
}
