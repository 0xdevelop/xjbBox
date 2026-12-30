package xjb_api_executer

import (
	"context"
	"testing"

	"github.com/0xdevelop/xjbBox/xjb_api_services/xjb_api_config"
	"github.com/0xdevelop/xjbBox/xjb_api_services/xjb_api_methods_adapter"
)

func TestAsyncAcceptRejectsWhenNotConfigured(t *testing.T) {
	xjb_api_config.CurrentApiCfg = &xjb_api_config.ApiConfig{}
	xjb_api_methods_adapter.SupportedMethodsSetup()
	xjb_api_methods_adapter.AddMethod(&xjb_api_methods_adapter.SupportedMethod{
		Name:   "async.unconfigured",
		Public: true,
		Async:  true,
		Execute: func(context.Context, interface{}) (interface{}, error) {
			t.Fatal("async method executed before accept")
			return nil, nil
		},
	})
	SetAsyncAccept(nil)
	result, err := APIExecuter(context.Background(), ToolsCallMethod, map[string]interface{}{
		"name": "async.unconfigured", "arguments": map[string]interface{}{},
	}, "")
	if err == nil || err.Error() != "async task accept is not configured" || result != nil {
		t.Fatalf("unconfigured async accept was not rejected: result=%v err=%v", result, err)
	}
}

func TestAsyncAcceptUsesCallerFunction(t *testing.T) {
	xjb_api_config.CurrentApiCfg = &xjb_api_config.ApiConfig{}
	xjb_api_methods_adapter.SupportedMethodsSetup()
	xjb_api_methods_adapter.AddMethod(&xjb_api_methods_adapter.SupportedMethod{
		Name:   "async.custom",
		Public: true,
		Async:  true,
		Execute: func(context.Context, interface{}) (interface{}, error) {
			t.Fatal("async method executed during accept")
			return nil, nil
		},
	})
	SetAsyncAccept(func(_ context.Context, userID *string, methodName string, arguments map[string]interface{}) (interface{}, error) {
		if userID != nil || methodName != "async.custom" || arguments["jwt_token"] != nil {
			t.Fatalf("accept input user=%v method=%s args=%v", userID, methodName, arguments)
		}
		return map[string]interface{}{"task_id": "custom-task"}, nil
	})
	t.Cleanup(func() { SetAsyncAccept(nil) })
	result, err := APIExecuter(context.Background(), ToolsCallMethod, map[string]interface{}{
		"name": "async.custom", "arguments": map[string]interface{}{},
	}, "")
	if err != nil || result == nil || result.IsError {
		t.Fatalf("custom async accept failed: result=%v err=%v", result, err)
	}
}
