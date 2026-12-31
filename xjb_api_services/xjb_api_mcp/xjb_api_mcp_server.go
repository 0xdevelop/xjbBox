package xjb_api_mcp

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"slices"

	"github.com/0xdevelop/xjbBox/xjb_api_services/xjb_api_auth/xjb_api_auth_session"
	"github.com/0xdevelop/xjbBox/xjb_api_services/xjb_api_config"
	"github.com/0xdevelop/xjbBox/xjb_api_services/xjb_api_executer"
	"github.com/0xdevelop/xjbBox/xjb_api_services/xjb_api_method"
	"github.com/modelcontextprotocol/go-sdk/jsonrpc"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

const (
	mcpMaxRequestBodySize = 4 << 20
)

func newMCPHTTPHandler() http.Handler {
	server := newMCPServer()
	handler := mcp.NewStreamableHTTPHandler(
		func(*http.Request) *mcp.Server {
			return server
		},
		&mcp.StreamableHTTPOptions{
			Stateless:           true,
			JSONResponse:        true,
			MaxRequestBodyBytes: mcpMaxRequestBodySize,
		},
	)
	crossOriginProtection := http.NewCrossOriginProtection()
	return crossOriginProtection.Handler(handler)
}

func newMCPServer() *mcp.Server {
	server := mcp.NewServer(
		&mcp.Implementation{
			Name:    xjb_api_config.ServerName,
			Version: xjb_api_config.ServerVersion,
		},
		&mcp.ServerOptions{
			Capabilities: &mcp.ServerCapabilities{
				Tools: &mcp.ToolCapabilities{
					ListChanged: false,
				},
			},
			GetSessionID: func() string {
				return ""
			},
		},
	)
	server.AddReceivingMiddleware(explicitIsErrorMiddleware, visibleToolsMiddleware)

	for _, method := range xjb_api_method.Methods() {
		server.AddTool(
			&mcp.Tool{
				Name:        method.Name,
				Description: method.Description,
				InputSchema: method.InputSchema,
			},
			func(ctx context.Context, request *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
				return callMethod(ctx, request, method.Name)
			},
		)
	}
	return server
}

func callMethod(ctx context.Context, request *mcp.CallToolRequest, methodName string) (*mcp.CallToolResult, error) {
	var arguments interface{} = map[string]interface{}{}
	if request != nil && request.Params != nil &&
		len(request.Params.Arguments) > 0 {
		if err := json.Unmarshal(request.Params.Arguments, &arguments); err != nil {
			return nil, &jsonrpc.Error{
				Code:    jsonrpc.CodeInvalidParams,
				Message: "tool arguments must be valid JSON",
			}
		}
	}

	userAgent := mcpRequestUserAgent(request)
	ctx = xjb_api_auth_session.WithBearerToken(ctx, mcpRequestHeader(request, "Authorization"))
	callParams := map[string]interface{}{
		"name":      methodName,
		"arguments": arguments,
	}
	encryptionKey := userAgent + "/"
	result, err := xjb_api_executer.APIExecuter(
		ctx,
		xjb_api_executer.ToolsCallMethod,
		callParams,
		encryptionKey,
	)
	if err != nil {
		if !errors.Is(err, xjb_api_executer.ErrInvalidCall) {
			return nil, &jsonrpc.Error{
				Code:    jsonrpc.CodeInternalError,
				Message: xjb_api_executer.ErrInternal.Error(),
			}
		}
		return nil, &jsonrpc.Error{
			Code:    jsonrpc.CodeInvalidParams,
			Message: err.Error(),
		}
	}
	return result.CallToolResult, nil
}

type explicitIsErrorResult struct {
	mcp.ResultBase
	result *mcp.CallToolResult
}

func (result *explicitIsErrorResult) MarshalJSON() ([]byte, error) {
	return xjb_api_executer.MarshalCallToolResult(result.result, result.GetMeta())
}

func explicitIsErrorMiddleware(next mcp.MethodHandler) mcp.MethodHandler {
	return func(ctx context.Context, method string, request mcp.Request) (mcp.Result, error) {
		result, err := next(ctx, method, request)
		if err != nil || method != xjb_api_executer.ToolsCallMethod {
			return result, err
		}
		toolResult, ok := result.(*mcp.CallToolResult)
		if !ok {
			return result, nil
		}
		return &explicitIsErrorResult{
			ResultBase: mcp.ResultBase{Meta: toolResult.Meta},
			result:     toolResult,
		}, nil
	}
}

// visibleToolsMiddleware 只列出当前调用方能调用的方法，不把内部方法的名字和参数展示给成品使用者。
func visibleToolsMiddleware(next mcp.MethodHandler) mcp.MethodHandler {
	return func(ctx context.Context, method string, request mcp.Request) (mcp.Result, error) {
		result, err := next(ctx, method, request)
		listed, ok := result.(*mcp.ListToolsResult)
		if err != nil || !ok {
			return result, err
		}
		authorization := ""
		if extra := request.GetExtra(); extra != nil {
			authorization = extra.Header.Get("Authorization")
		}
		visible := xjb_api_executer.Visible(xjb_api_auth_session.WithBearerToken(ctx, authorization))
		listed.Tools = slices.DeleteFunc(slices.Clone(listed.Tools), func(tool *mcp.Tool) bool { return !visible(tool.Name) })
		listed.CacheScope = "private"
		return listed, nil
	}
}

func mcpRequestUserAgent(request *mcp.CallToolRequest) string {
	return mcpRequestHeader(request, "User-Agent")
}

func mcpRequestHeader(request *mcp.CallToolRequest, name string) string {
	if request != nil && request.Extra != nil {
		return request.Extra.Header.Get(name)
	}
	return ""
}
