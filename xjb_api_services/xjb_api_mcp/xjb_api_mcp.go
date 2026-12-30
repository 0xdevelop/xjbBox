// Package xjb_api_mcp 用官方 Go SDK 提供 stateless MCP。只有 POST / 承载调用，其余请求返回中性空响应。
package xjb_api_mcp

import (
	"fmt"
	"net/http"

	"github.com/0xdevelop/xjbBox/xjb_api_services/xjb_api_config"
	"github.com/0xdevelop/xjbBox/xjb_api_services/xjb_api_http"
)

var httpServer = xjb_api_http.XJBAPIHTTPServer{Name: "MCP", Scheme: "http"}

func StartAPIServiceWithMCP(config *xjb_api_config.XJBAPIConfigMCP) error {
	if config.MCPTransportType != "" && config.MCPTransportType != xjb_api_config.MCPTransportTypeStreamableHTTP {
		return fmt.Errorf("MCP transport [%s] is not supported; use [%s]",
			config.MCPTransportType, xjb_api_config.MCPTransportTypeStreamableHTTP)
	}
	router := http.NewServeMux()
	router.Handle("POST /{$}", newMCPHTTPHandler())
	router.HandleFunc("GET /robots.txt", xjb_api_http.RobotsHandler)
	router.HandleFunc("/", xjb_api_http.HomeHandler)
	return httpServer.Start(config.BindAddress, config.Port, router)
}

func StopAPIServiceWithMCP() {
	httpServer.Stop()
}
