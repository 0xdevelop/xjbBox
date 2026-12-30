package xjb_api_executer

import (
	"context"
	"errors"
	"testing"

	"github.com/0xdevelop/xjbBox/xjb_api_services/xjb_api_config"
	"github.com/0xdevelop/xjbBox/xjb_api_services/xjb_api_method"
)

// 任务没有落库就不能返回回执，也不能退化成在请求里直接执行。
func TestAsyncMethodIsNotRunWhenItCannotBeStored(t *testing.T) {
	xjb_api_config.CurrentApiCfg = &xjb_api_config.XJBAPIConfig{}
	xjb_api_method.Reset()
	t.Cleanup(xjb_api_method.Reset)
	if err := xjb_api_method.Register(xjb_api_method.XJBAPIMethod{
		Name: "async.no_database", Access: xjb_api_method.XJBAPIMethodAccessPublic, Async: true,
		InputSchema: map[string]interface{}{"type": "object"},
		Execute: func(context.Context, map[string]interface{}) (interface{}, error) {
			t.Error("async method ran inside the request")
			return nil, nil
		},
	}); err != nil {
		t.Fatal(err)
	}
	result, err := APIExecuter(context.Background(), ToolsCallMethod, map[string]interface{}{"name": "async.no_database"}, "")
	if !errors.Is(err, ErrInternal) || result != nil {
		t.Fatalf("result=%v err=%v", result, err)
	}
}
