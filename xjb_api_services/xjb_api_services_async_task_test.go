package xjb_api_services

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/0xdevelop/xjbBox/xjb_api_services/xjb_api_user"
	"gorm.io/gorm"
)

const asyncTestPassword = "sdk-test-password"

func asyncOptions(db *gorm.DB, port int, methods ...XJBAPIMethod) XJBAPIOptions {
	return XJBAPIOptions{
		ServerName: "sdk-test",
		API:        &XJBAPIConfig{APICfgJsonRPC: &XJBAPIConfigJsonRPC{Enabled: true, BindAddress: "127.0.0.1", Port: port}},
		Auth: &XJBAPIAuthConfig{Session: &XJBAPIAuthConfigSession{
			JWTSigningSecret: "sdk-test-jwt-signing-secret-value", Issuer: "sdk-test", Audience: "sdk-test-client",
			AccessTokenTTLSeconds: 60, RefreshTokenTTLSeconds: 120,
		}},
		// 轮询间隔远大于测试时长：能完成就说明靠的是受理后的即时唤醒。
		AsyncTask: &XJBAPIAsyncTaskConfig{PolicyDuration: "1h"},
		DB:        db,
		Methods:   methods,
	}
}

func asyncMethod(name string, execute func(context.Context, map[string]interface{}) (interface{}, error)) XJBAPIMethod {
	return XJBAPIMethod{
		Name: name, Async: true, Access: XJBAPIMethodAccessAPIKey, Execute: execute,
		InputSchema: map[string]interface{}{"type": "object", "properties": map[string]interface{}{}},
	}
}

func startAsync(t *testing.T, options XJBAPIOptions) {
	t.Helper()
	if err := StartAPIServices(options); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(StopAPIServices)
}

func login(t *testing.T, db *gorm.DB, port int, name string) string {
	t.Helper()
	email := name + "@example.com"
	if _, err := xjb_api_user.Create(db, name, email, asyncTestPassword, time.Now().UTC()); err != nil {
		t.Fatal(err)
	}
	return callOK(t, port, "", "auth.login.email", map[string]interface{}{
		"login_method": "password", "email": email, "password": asyncTestPassword,
	})["jwt_token"].(string)
}

func call(t *testing.T, port int, token string, name string, arguments map[string]interface{}) (map[string]interface{}, bool) {
	t.Helper()
	body, err := json.Marshal(map[string]interface{}{
		"jsonrpc": "2.0", "id": "1", "method": "tools/call",
		"params": map[string]interface{}{"name": name, "arguments": arguments},
	})
	if err != nil {
		t.Fatal(err)
	}
	_, payload := postJSON(t, port, map[string]string{"Authorization": "Bearer " + token}, string(body))
	var envelope jsonRPCCall
	if err = json.Unmarshal([]byte(payload), &envelope); err != nil || envelope.Result == nil {
		t.Fatalf("%s returned no result: %s", name, payload)
	}
	content := map[string]interface{}{}
	if err = json.Unmarshal([]byte(resultText(t, envelope.Result)), &content); err != nil {
		t.Fatalf("%s: %v %s", name, err, payload)
	}
	return content, !envelope.Result.IsError
}

func callOK(t *testing.T, port int, token string, name string, arguments map[string]interface{}) map[string]interface{} {
	t.Helper()
	content, ok := call(t, port, token, name, arguments)
	if !ok {
		t.Fatalf("%s failed: %v", name, content)
	}
	return content
}

func getTask(t *testing.T, port int, token string, taskID string) map[string]interface{} {
	t.Helper()
	return callOK(t, port, token, "task.get", map[string]interface{}{"task_id": taskID})["task"].(map[string]interface{})
}

func waitTask(t *testing.T, port int, token string, taskID string) map[string]interface{} {
	t.Helper()
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(10 * time.Millisecond) {
		if task := getTask(t, port, token, taskID); task["run_status"] == "done" {
			return task
		}
	}
	t.Fatalf("task did not finish: %v", getTask(t, port, token, taskID))
	return nil
}

func stepNames(task map[string]interface{}) string {
	names := []string{}
	for _, step := range task["steps"].([]interface{}) {
		names = append(names, step.(map[string]interface{})["step"].(string))
	}
	return strings.Join(names, ",")
}

func TestAsyncTaskRunsToEachOutcome(t *testing.T) {
	db, port := openSDKTestDB(t), freePorts(t, 1)[0]
	var ownerID atomic.Value
	report := asyncMethod("host.report", nil)
	report.Steps = []XJBAPIMethodStep{{Name: "render", Statuses: []string{"checked"}}}
	report.Execute = func(ctx context.Context, input map[string]interface{}) (interface{}, error) {
		task := AsyncTask(ctx)
		caller, err := Caller(ctx)
		if err != nil || caller.AuthSource != AuthSourceAsyncTask {
			return nil, fmt.Errorf("missing task identity: %v %v", caller, err)
		}
		ownerID.Store(caller.UserID)
		// 紧挨着的多次上报不能互相误判。
		for _, report := range []func() error{
			func() error { return task.UpdateProgress(ctx, 50, "half") },
			func() error { return task.BeginStep(ctx, "render", "rendering") },
			func() error { return task.ReportStatus(ctx, "checked", "ok") },
			func() error { return task.ReportStatus(ctx, "checked", "ok") },
		} {
			if err := report(); err != nil {
				return nil, err
			}
		}
		if task.BeginStep(ctx, "unknown", "") == nil || task.ReportStatus(ctx, "unknown", "") == nil {
			return nil, fmt.Errorf("unregistered step was accepted")
		}
		return map[string]interface{}{"echo": input}, nil
	}
	startAsync(t, asyncOptions(db, port, report,
		asyncMethod("host.rejected", func(context.Context, map[string]interface{}) (interface{}, error) {
			return nil, &XJBAPIError{Code: 20001, Message: strings.Repeat("缺货", 400)}
		}),
		asyncMethod("host.panic", func(context.Context, map[string]interface{}) (interface{}, error) { panic(internalFailureDetail) }),
	))
	alice, bob := login(t, db, port, "alice"), login(t, db, port, "bob_1")

	accepted := callOK(t, port, alice, "host.report", map[string]interface{}{"sku": "s-1"})
	taskID := accepted["task_id"].(string)
	if accepted["run_status"] != "queued" {
		t.Fatalf("unexpected receipt: %v", accepted)
	}
	task := waitTask(t, port, alice, taskID)
	result, _ := json.Marshal(task["result"])
	if task["process_status"] != "success" || task["progress"] != 100.0 || string(result) != `{"echo":{"sku":"s-1"}}` {
		t.Fatalf("unexpected success record: %v", task)
	}
	if stepNames(task) != "accepted,claimed,render,finished" {
		t.Fatalf("steps = %s", stepNames(task))
	}
	statuses, _ := json.Marshal(task["current_business_step"].(map[string]interface{})["business_statuses"])
	if string(statuses) != `["checked"]` {
		t.Fatalf("business statuses = %s", statuses)
	}
	user := callOK(t, port, alice, "auth.jwt_token.check", map[string]interface{}{})["user"].(map[string]interface{})
	if ownerID.Load() != user["user_id"] {
		t.Fatalf("task owner = %v, caller = %v", ownerID.Load(), user["user_id"])
	}

	// 别人的任务查不到，也不能取消。
	for _, method := range []string{"task.get", "task.cancel"} {
		if content, ok := call(t, port, bob, method, map[string]interface{}{"task_id": taskID}); ok {
			t.Fatalf("%s exposed another user's task: %v", method, content)
		}
	}
	if tasks := callOK(t, port, bob, "task.list", map[string]interface{}{})["tasks"].([]interface{}); len(tasks) != 0 {
		t.Fatalf("task.list exposed another user's task: %v", tasks)
	}

	rejected := waitTask(t, port, alice, callOK(t, port, alice, "host.rejected", nil)["task_id"].(string))
	if rejected["process_status"] != "failed" || rejected["error_code"] != 20001.0 || len(rejected["error_message"].(string)) > 512 {
		t.Fatalf("unexpected business failure record: %v", rejected)
	}
	panicked := waitTask(t, port, alice, callOK(t, port, alice, "host.panic", nil)["task_id"].(string))
	if panicked["process_status"] != "system_error" || strings.Contains(fmt.Sprint(panicked), "host-secret") {
		t.Fatalf("unexpected system failure record: %v", panicked)
	}
}

// 积压的任务并发执行、每条只执行一次，且不受 1 小时轮询间隔限制。
func TestAsyncTaskBacklogRunsOnceAndConcurrently(t *testing.T) {
	db, port := openSDKTestDB(t), freePorts(t, 1)[0]
	var mutex sync.Mutex
	executed := map[string]int{}
	running, peak := 0, 0
	overlapped, overlapOnce := make(chan struct{}), sync.Once{}
	startAsync(t, asyncOptions(db, port, asyncMethod("host.job", func(ctx context.Context, _ map[string]interface{}) (interface{}, error) {
		task := AsyncTask(ctx)
		mutex.Lock()
		executed[task.TaskID]++
		running++
		if peak = max(peak, running); peak == 2 {
			overlapOnce.Do(func() { close(overlapped) })
		}
		mutex.Unlock()
		// 等到真有两个任务同时在跑才放行，不靠耗时碰运气：逐个执行的话这里会等满时限，最后 peak 仍是 1。
		select {
		case <-overlapped:
		case <-time.After(5 * time.Second):
		}
		mutex.Lock()
		running--
		mutex.Unlock()
		return nil, nil
	})))
	token := login(t, db, port, "alice")
	const total = 40
	for range total {
		callOK(t, port, token, "host.job", nil)
	}
	var done int64
	for deadline := time.Now().Add(10 * time.Second); done < total && time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
		if err := db.Table("async_tasks").Where("process_status = ?", "success").Count(&done).Error; err != nil {
			t.Fatal(err)
		}
	}
	mutex.Lock()
	defer mutex.Unlock()
	if done != total || len(executed) != total || peak < 2 {
		t.Fatalf("done=%d distinct=%d peak=%d", done, len(executed), peak)
	}
	for taskID, count := range executed {
		if count != 1 {
			t.Fatalf("task %s executed %d times", taskID, count)
		}
	}
}

// 停止服务打断的任务，下次启动自动恢复并完成。
func TestAsyncTaskResumesAfterRestart(t *testing.T) {
	db, port := openSDKTestDB(t), freePorts(t, 1)[0]
	started := make(chan struct{}, 2)
	options := asyncOptions(db, port, asyncMethod("host.long", func(ctx context.Context, _ map[string]interface{}) (interface{}, error) {
		task := AsyncTask(ctx)
		started <- struct{}{}
		if task.ExecutionCount == 1 {
			<-ctx.Done()
			return nil, ctx.Err()
		}
		return "resumed", nil
	}))
	startAsync(t, options)
	token := login(t, db, port, "alice")
	taskID := callOK(t, port, token, "host.long", nil)["task_id"].(string)
	<-started
	StopAPIServices()
	if err := StartAPIServices(options); err != nil {
		t.Fatal(err)
	}
	task := waitTask(t, port, token, taskID)
	if task["process_status"] != "success" || task["result"] != "resumed" || task["execution_count"] != 2.0 ||
		stepNames(task) != "accepted,claimed,requeued,claimed,finished" {
		t.Fatalf("task was not resumed: %v", task)
	}
}

func TestAsyncTaskCancelOnlyAffectsQueuedTasks(t *testing.T) {
	db, port := openSDKTestDB(t), freePorts(t, 1)[0]
	disabled := false
	options := asyncOptions(db, port, asyncMethod("host.job", func(context.Context, map[string]interface{}) (interface{}, error) {
		t.Error("task ran although dispatching is disabled on this instance")
		return nil, nil
	}))
	options.AsyncTask.DispatchEnabled = &disabled
	startAsync(t, options)
	token := login(t, db, port, "alice")
	arguments := map[string]interface{}{"task_id": callOK(t, port, token, "host.job", nil)["task_id"]}
	callOK(t, port, token, "task.cancel", arguments)
	task := getTask(t, port, token, arguments["task_id"].(string))
	if task["run_status"] != "done" || task["process_status"] != "cancelled" {
		t.Fatalf("unexpected cancelled record: %v", task)
	}
	if content, ok := call(t, port, token, "task.cancel", arguments); ok {
		t.Fatalf("finished task was cancelled again: %v", content)
	}
}

func TestStartRejectsAmbiguousAsyncTaskConfig(t *testing.T) {
	for name, config := range map[string]*XJBAPIAsyncTaskConfig{
		"duration": {PolicyDuration: "ten"},
		"timeout":  {TaskLifecycleTimeoutEnabled: true},
		"retry":    {TaskExecuteRetryLimitEnabled: true, TaskExecuteRetryLimitCount: -1},
	} {
		options := asyncOptions(openSDKTestDB(t), freePorts(t, 1)[0])
		options.AsyncTask = config
		if err := StartAPIServices(options); err == nil {
			StopAPIServices()
			t.Errorf("%s: ambiguous config was accepted", name)
		}
	}
}
