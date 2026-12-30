// Package xjb_api_executer xjb_api_services/xjb_api_executer/xjb_api_executer.go
package xjb_api_executer

import (
	"context"
	"errors"
	"fmt"
	"runtime/debug"
	"sync"

	"github.com/0xdevelop/xjbBox/xjb_api_services/xjb_api_auth/xjb_api_auth_config"
	"github.com/0xdevelop/xjbBox/xjb_api_services/xjb_api_auth/xjb_api_auth_session"
	"github.com/0xdevelop/xjbBox/xjb_api_services/xjb_api_error_code"
	"github.com/0xdevelop/xjbBox/xjb_api_services/xjb_api_methods_adapter"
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

// XJBAPIAsyncAccept 由调用方装配。userID 为空表示当前请求没有属主。
type XJBAPIAsyncAccept func(ctx context.Context, userID *string, methodName string, arguments map[string]interface{}) (interface{}, error)

var (
	asyncAcceptMutex   sync.RWMutex
	currentAsyncAccept XJBAPIAsyncAccept
)

// SetAsyncAccept 装配异步受理。传入 nil 表示取消装配。
func SetAsyncAccept(accept XJBAPIAsyncAccept) {
	asyncAcceptMutex.Lock()
	defer asyncAcceptMutex.Unlock()
	currentAsyncAccept = accept
}

func asyncAccept() XJBAPIAsyncAccept {
	asyncAcceptMutex.RLock()
	defer asyncAcceptMutex.RUnlock()
	return currentAsyncAccept
}

// ErrInternal 是返给调用方的唯一内部错误。原始原因只进服务日志，不出协议层。
var ErrInternal = errors.New("internal service error")

// APIExecuter 是四种协议共用的执行入口。业务失败写进 CallToolResult；
// 返回的 error 只有两类：ErrInvalidCall 表示请求外壳不合法，ErrInternal 表示服务内部故障。
func APIExecuter(ctx context.Context, method string, params interface{}, encryptionKey string) (*XJBAPICallToolResult, error) {
	methodName, arguments, err := extractCall(method, params)
	if err != nil {
		return nil, err
	}
	result, err := executeCall(ctx, methodName, arguments, encryptionKey)
	if err != nil {
		xjb_log.LogErrorf("API method=[%s] internal failure: %v", loggableMethodName(methodName), err)
		return nil, ErrInternal
	}
	return result, nil
}

// loggableMethodName 转义并截断调用方传来的方法名，避免伪造日志行或用超长名字撑大日志。
func loggableMethodName(methodName string) string {
	return fmt.Sprintf("%.128q", methodName)
}

// executeCall 完成一次调用。gRPC 和 MCP 的 SDK 不兜底 handler panic，
// 不在这里收住，一个业务方法 panic 会让整个进程退出。
func executeCall(ctx context.Context, methodName string, arguments interface{}, encryptionKey string) (result *XJBAPICallToolResult, err error) {
	defer func() {
		if recovered := recover(); recovered != nil {
			result = nil
			err = fmt.Errorf("panic: %v\n%s", recovered, debug.Stack())
		}
	}()
	xjb_log.LogInfof("API method=[%s]", loggableMethodName(methodName))

	abilityParams, err := normalizeArguments(arguments, encryptionKey)
	if err != nil {
		return finish(nil, err, encryptionKey)
	}

	supportedMethod, ok := xjb_api_methods_adapter.Method(methodName)
	if !ok {
		return finish(nil, ErrMethodNotFound, encryptionKey)
	}
	if !supportedMethod.Public {
		// 门禁开关（auth_cfg.enabled，缺省启用）：关闭时放行不提供身份，依赖身份的方法仍会拒绝。
		if xjb_api_auth_config.AuthGateEnabled() {
			if ctx, err = xjb_api_auth_session.AuthenticateRequest(ctx, abilityParams); err != nil {
				return finish(nil, err, encryptionKey)
			}
			// 来源是 api_key 且该方法未允许时拒绝。JWT 与无本地身份不读 APIKeyAllowed。
			caller, callerErr := xjb_api_auth_session.AuthenticatedCaller(ctx)
			if callerErr == nil && caller.AuthSource == xjb_api_auth_session.AuthSourceAPIKey && !supportedMethod.APIKeyAllowed {
				return finish(nil, xjb_api_error_code.ErrPermissionDenied, encryptionKey)
			}
		}
		// 门禁参数生命周期到此终结（开关关闭时同样移除）：业务 Execute 与 Async 落库只见业务参数
		delete(abilityParams, "jwt_token")
	}
	// 异步方法只在这里受理：写入任务记录并返回 task_id，后台调度稍后调用同一注册项的 Execute。
	if supportedMethod.Async {
		accept := asyncAccept()
		if accept == nil {
			return finish(nil, errors.New("async task accept is not configured"), encryptionKey)
		}
		var userID *string
		if ownerID, identityErr := xjb_api_auth_session.AuthenticatedOwnerID(ctx); identityErr == nil {
			userID = &ownerID
		}
		acceptedValue, acceptErr := accept(ctx, userID, methodName, abilityParams)
		return finish(acceptedValue, acceptErr, encryptionKey)
	}
	value, err := supportedMethod.Execute(ctx, abilityParams)
	return finish(value, err, encryptionKey)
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
