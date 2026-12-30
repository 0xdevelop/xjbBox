// Package xjb_api_executer xjb_api_services/xjb_api_executer/xjb_api_executer.go
package xjb_api_executer

import (
	"context"
	"errors"
	"fmt"
	"runtime/debug"

	"github.com/0xdevelop/xjbBox/xjb_api_services/xjb_api_async_task"
	"github.com/0xdevelop/xjbBox/xjb_api_services/xjb_api_auth/xjb_api_auth_config"
	"github.com/0xdevelop/xjbBox/xjb_api_services/xjb_api_auth/xjb_api_auth_session"
	"github.com/0xdevelop/xjbBox/xjb_api_services/xjb_api_error_code"
	"github.com/0xdevelop/xjbBox/xjb_api_services/xjb_api_method"
	"github.com/0xdevelop/xjbBox/xjb_log"
)

var (
	ErrMethodNotFound   = xjb_api_error_code.ErrMethodNotFound
	ErrInvalidArguments = xjb_api_error_code.ErrInvalidArguments
	ErrInvalidCall      = errors.New("invalid tools/call request")
)

const (
	ToolsCallMethod = "tools/call"
)

// ErrInternal 是返给调用方的唯一内部错误。原始原因只进服务日志，不出协议层。
var ErrInternal = errors.New("internal service error")

// APIExecuter 是四种协议共用的执行入口，把一次 tools/call 变成 CallToolResult。业务失败写进结果；
// 返回的 error 只有两类：ErrInvalidCall 表示请求外壳不合法，ErrInternal 表示服务内部故障。
func APIExecuter(ctx context.Context, method string, params interface{}, encryptionKey string) (*XJBAPICallToolResult, error) {
	methodName, encodedArguments, err := extractCall(method, params)
	if err != nil {
		return nil, err
	}
	var value interface{}
	arguments, err := normalizeArguments(encodedArguments, encryptionKey)
	if err == nil {
		value, err = Call(ctx, methodName, arguments)
	}
	result, err := finish(value, err, encryptionKey)
	if err != nil && !errors.Is(err, ErrInternal) {
		return nil, internalFailure(methodName, err)
	}
	return result, err
}

// Call 执行一个方法：鉴权，再同步执行或受理为异步任务。返回的 error 是业务错误或 ErrInternal。
// arguments 里的凭证会被移除。
func Call(ctx context.Context, methodName string, arguments map[string]interface{}) (interface{}, error) {
	xjb_log.LogInfof("API method=[%s]", loggableMethodName(methodName))
	value, err := run(ctx, methodName, arguments)
	if err == nil {
		return value, nil
	}
	if businessErr, ok := xjb_api_error_code.As(err); ok {
		return nil, businessErr
	}
	return nil, internalFailure(methodName, err)
}

// internalFailure 把内部原因记进服务日志，对外只留 ErrInternal。
func internalFailure(methodName string, cause error) error {
	xjb_log.LogErrorf("API method=[%s] internal failure: %v", loggableMethodName(methodName), cause)
	return ErrInternal
}

// loggableMethodName 转义并截断调用方传来的方法名，避免伪造日志行或用超长名字撑大日志。
func loggableMethodName(methodName string) string {
	return fmt.Sprintf("%.128q", methodName)
}

// run 里要收住 panic：gRPC 和 MCP 的 SDK 不兜底，一个业务方法 panic 会让整个进程退出。
func run(ctx context.Context, methodName string, arguments map[string]interface{}) (value interface{}, err error) {
	defer func() {
		if recovered := recover(); recovered != nil {
			value, err = nil, fmt.Errorf("panic: %v\n%s", recovered, debug.Stack())
		}
	}()
	method, ok := xjb_api_method.Method(methodName)
	if !ok {
		return nil, ErrMethodNotFound
	}
	if method.Access != xjb_api_method.XJBAPIMethodAccessPublic {
		if ctx, err = authorize(ctx, method, arguments); err != nil {
			return nil, err
		}
		// 凭证到此为止，业务和任务记录只看到业务参数。门禁关闭时同样移除。
		delete(arguments, xjb_api_method.GateTokenArgument)
	}
	if method.Async {
		return xjb_api_async_task.Accept(ctx, method.Name, arguments)
	}
	return method.Execute(ctx, arguments)
}

// authorize 校验凭证和准入方式，并把调用方写入 context。
// 门禁关闭（auth_cfg.enabled=false）时直接放行，不提供身份，依赖身份的方法仍会拒绝。
func authorize(ctx context.Context, method *xjb_api_method.XJBAPIMethod, arguments map[string]interface{}) (context.Context, error) {
	if !xjb_api_auth_config.AuthGateEnabled() {
		return ctx, nil
	}
	ctx, err := xjb_api_auth_session.AuthenticateRequest(ctx, arguments)
	if err != nil {
		return ctx, err
	}
	caller, err := xjb_api_auth_session.Caller(ctx)
	if err != nil {
		return ctx, err
	}
	if !permitted(method, caller) {
		return ctx, xjb_api_error_code.ErrPermissionDenied
	}
	return ctx, nil
}

// permitted 是准入规则的唯一出处。caller 为 nil 表示匿名。
func permitted(method *xjb_api_method.XJBAPIMethod, caller *xjb_api_auth_session.XJBAPIAuthCaller) bool {
	switch method.Access {
	case xjb_api_method.XJBAPIMethodAccessPublic:
		return true
	case xjb_api_method.XJBAPIMethodAccessAPIKey:
		return caller != nil
	default:
		return caller != nil && caller.AuthSource != xjb_api_auth_session.AuthSourceAPIKey
	}
}

// Visible 返回判断方法是否应展示给当前调用方的函数：调用不了的方法，名字和参数也不给看。
// 没有凭证或凭证无效按匿名处理。
func Visible(ctx context.Context) func(methodName string) bool {
	var caller *xjb_api_auth_session.XJBAPIAuthCaller
	gateEnabled := xjb_api_auth_config.AuthGateEnabled()
	if gateEnabled {
		if authenticated, err := xjb_api_auth_session.AuthenticateRequest(ctx, map[string]interface{}{}); err == nil {
			caller, _ = xjb_api_auth_session.Caller(authenticated)
		}
	}
	return func(methodName string) bool {
		method, ok := xjb_api_method.Method(methodName)
		return ok && (!gateEnabled || permitted(method, caller))
	}
}

func extractCall(method string, protocolParams interface{}) (string, interface{}, error) {
	if method != ToolsCallMethod {
		return "", nil, fmt.Errorf("%w: only tools/call is supported", ErrInvalidCall)
	}
	callParams, ok := protocolParams.(map[string]interface{})
	if !ok {
		return "", nil, fmt.Errorf("%w: tools/call params must be an object", ErrInvalidCall)
	}
	methodName, ok := callParams["name"].(string)
	if !ok || methodName == "" {
		return "", nil, fmt.Errorf("%w: tools/call params.name is required", ErrInvalidCall)
	}
	// MCP 的 tools/call 允许省略 arguments，四种协议按同一规则处理。
	return methodName, callParams["arguments"], nil
}
