package xjb_api_services

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
)

// 回调是宿主的统一扩展点：只在鉴权通过并执行完之后触发，返回值就是最终结果，同步、异步、内置方法一致。
func TestBeforeReturnRunsAfterExecutionOnEveryMethod(t *testing.T) {
	db, port := openSDKTestDB(t), freePorts(t, 1)[0]
	options := asyncOptions(db, port,
		LoginMethod("host.sync", "", whoami),
		LoginMethod("host.async", "", whoami).RunAsync(),
		LoginMethod("host.broken", "", func(context.Context, noInput) (string, error) { return "", errors.New(internalFailureDetail) }),
	)
	var mutex sync.Mutex
	seen := map[string]string{}
	options.BeforeReturn = func(ctx context.Context, result XJBAPIMethodResult) (interface{}, error) {
		source := "anonymous"
		if caller, err := Caller(ctx); err == nil {
			source = caller.AuthSource
		}
		mutex.Lock()
		seen[result.Method] = fmt.Sprintf("%s %v", source, result.Err)
		mutex.Unlock()
		if _, leaked := result.Arguments["jwt_token"]; leaked {
			t.Errorf("%s: credential reached the callback", result.Method)
		}
		if strings.HasPrefix(result.Method, "host.") && result.Err == nil {
			return map[string]interface{}{"wrapped": result.Value}, nil
		}
		return result.Value, result.Err
	}
	startAsync(t, options)
	token := login(t, db, port, "alice")

	if _, ok := call(t, port, "", "host.sync", nil); ok {
		t.Fatal("anonymous call was allowed")
	}
	mutex.Lock()
	if _, called := seen["host.sync"]; called {
		t.Error("callback ran for a call that failed authentication")
	}
	mutex.Unlock()

	if got := callOK(t, port, token, "host.sync", map[string]interface{}{"jwt_token": token}); got["wrapped"] == nil {
		t.Fatalf("callback result was not returned: %v", got)
	}
	taskID, ok := callOK(t, port, token, "host.async", nil)["task_id"].(string)
	if !ok {
		t.Fatal("callback replaced the async receipt")
	}
	if result, _ := waitTask(t, port, token, taskID)["result"].(map[string]interface{}); result["wrapped"] == nil {
		t.Fatalf("callback result was not stored: %v", result)
	}
	_, payload := postJSON(t, port, map[string]string{"Authorization": "Bearer " + token}, toolCallBody("1", "host.broken"))
	assertInternalRPCError(t, "jsonrpc", payload)

	mutex.Lock()
	defer mutex.Unlock()
	for method, want := range map[string]string{
		"auth.login.email": "anonymous <nil>",
		"host.sync":        AuthSourceSession + " <nil>",
		"host.async":       AuthSourceAsyncTask + " <nil>",
		"host.broken":      AuthSourceSession + " " + internalFailureDetail,
	} {
		if seen[method] != want {
			t.Errorf("%s: callback saw %q, want %q", method, seen[method], want)
		}
	}
}
