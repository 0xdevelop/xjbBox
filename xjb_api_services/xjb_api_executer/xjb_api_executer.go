// Package xjb_api_executer xjb_api_services/xjb_api_executer/xjb_api_executer.go
package xjb_api_executer

import (
	"context"
	"errors"
	"fmt"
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

// AsyncAccept 由调用方装配。userID 为空表示当前请求没有属主。
type AsyncAccept func(ctx context.Context, userID *string, methodName string, arguments map[string]interface{}) (interface{}, error)

var (
	asyncAcceptMutex   sync.RWMutex
	currentAsyncAccept AsyncAccept
)

// SetAsyncAccept 装配异步受理。传入 nil 表示取消装配。
func SetAsyncAccept(accept AsyncAccept) {
	asyncAcceptMutex.Lock()
	defer asyncAcceptMutex.Unlock()
	currentAsyncAccept = accept
}

func asyncAccept() AsyncAccept {
	asyncAcceptMutex.RLock()
	defer asyncAcceptMutex.RUnlock()
	return currentAsyncAccept
}

func APIExecuter(ctx context.Context, method string, params interface{}, encryptionKey string) (*CallToolResult, error) {
	methodName, arguments, err := extractCall(method, params)
	if err != nil {
		return nil, err
	}
	xjb_log.LogInfof("API method=[%s]", methodName)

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
	// Async 受理语义的一次性接入（AGENTS 契约预留）：事务写任务记录并返回 task_id，
	// Worker 后续调用同一注册项的 Execute。
	if supportedMethod.Async {
		accept := asyncAccept()
		if accept == nil {
			return finish(nil, errors.New("async task accept is not configured"), encryptionKey)
		}
		var userID *string
		if user, _, identityErr := xjb_api_auth_session.AuthenticatedUser(ctx); identityErr == nil {
			userID = &user.UserID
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
	arguments, ok := callParams["arguments"]
	if !ok {
		return "", nil, fmt.Errorf("%w: tools/call params.arguments is required", ErrInvalidCall)
	}
	return methodName, arguments, nil
}
