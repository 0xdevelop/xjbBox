// Package xjb_api_jsonRPC 在 HTTP 上提供 JSON-RPC。只有 POST / 承载调用，其余请求返回中性空响应。
package xjb_api_jsonRPC

import (
	"net/http"

	"github.com/0xdevelop/xjbBox/xjb_api_services/xjb_api_config"
	"github.com/0xdevelop/xjbBox/xjb_api_services/xjb_api_http"
	"github.com/0xdevelop/xjbBox/xjb_api_services/xjb_api_jsonRPC/xjb_api_jsonRPC_handler"
)

var httpServer = xjb_api_http.XJBAPIHTTPServer{Name: "JSON-RPC", Scheme: "http"}

func StartAPIServiceWithJsonRPC(config *xjb_api_config.XJBAPIConfigJsonRPC) error {
	router := http.NewServeMux()
	router.HandleFunc("POST /{$}", xjb_api_jsonRPC_handler.APIJsonRPCHandler)
	router.HandleFunc("GET /robots.txt", xjb_api_http.RobotsHandler)
	router.HandleFunc("/", xjb_api_http.HomeHandler)
	return httpServer.Start(config.BindAddress, config.Port, router)
}

func StopAPIServiceWithJsonRPC() {
	httpServer.Stop()
}
