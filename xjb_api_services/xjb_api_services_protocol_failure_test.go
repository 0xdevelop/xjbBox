package xjb_api_services

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/0xdevelop/xjbBox/xjb_api_services/xjb_api_error_code"
	"github.com/0xdevelop/xjbBox/xjb_api_services/xjb_api_grpc/xjb_api_grpc_protobuf"
	"github.com/coder/websocket"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/structpb"
)

const internalFailureDetail = "dial tcp 10.0.0.8:3306 password=host-secret"

func publicMethod(name string, execute func(context.Context, interface{}) (interface{}, error)) *XJBAPIMethod {
	return &XJBAPIMethod{
		Name:        name,
		Public:      true,
		InputSchema: map[string]interface{}{"type": "object"},
		Execute:     execute,
	}
}

func startWithMethods(t *testing.T, methods ...*XJBAPIMethod) []int {
	t.Helper()
	ports := freePorts(t, 4)
	options := testOptions(openSDKTestDB(t), ports)
	builtin := options.ExtensionMethods
	options.ExtensionMethods = func() []*XJBAPIMethod { return append(builtin(), methods...) }
	if err := StartAPIServices(options); err != nil {
		t.Fatalf("start: %v", err)
	}
	t.Cleanup(StopApiServices)
	return ports
}

func postJSON(t *testing.T, port int, headers map[string]string, body string) (int, string) {
	t.Helper()
	request, err := http.NewRequest(http.MethodPost, "http://127.0.0.1:"+strconv.Itoa(port)+"/", strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	request.Header.Set("Content-Type", "application/json")
	for key, value := range headers {
		request.Header.Set(key, value)
	}
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		t.Fatalf("server dropped the request: %v", err)
	}
	defer response.Body.Close()
	payload, err := io.ReadAll(response.Body)
	if err != nil {
		t.Fatal(err)
	}
	return response.StatusCode, string(payload)
}

func toolCallBody(id string, name string) string {
	return `{"jsonrpc":"2.0","id":"` + id + `","method":"tools/call","params":{"name":"` + name + `","arguments":{}}}`
}

func assertInternalRPCError(t *testing.T, protocol string, payload string) {
	t.Helper()
	var envelope struct {
		Result json.RawMessage `json:"result"`
		Error  *struct {
			Code    int    `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.Unmarshal([]byte(payload), &envelope); err != nil {
		t.Fatalf("%s: decode %q: %v", protocol, payload, err)
	}
	if envelope.Error == nil || envelope.Error.Code != -32603 || len(envelope.Result) != 0 {
		t.Fatalf("%s: want internal error, got %s", protocol, payload)
	}
	if strings.Contains(payload, "host-secret") {
		t.Fatalf("%s: internal detail leaked to the caller: %s", protocol, payload)
	}
}

// 业务方法 panic 或返回普通 error 时，四种协议都只回通用内部错误，服务继续可用。
func TestInternalFailuresStayContainedOnEveryProtocol(t *testing.T) {
	ports := startWithMethods(t,
		publicMethod("host.panic", func(context.Context, interface{}) (interface{}, error) { panic(internalFailureDetail) }),
		publicMethod("host.broken", func(context.Context, interface{}) (interface{}, error) {
			return nil, errors.New(internalFailureDetail)
		}),
	)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	socket, _, err := websocket.Dial(ctx, "ws://127.0.0.1:"+strconv.Itoa(ports[2])+"/", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer socket.CloseNow()
	connection, err := grpc.NewClient("127.0.0.1:"+strconv.Itoa(ports[3]), grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		t.Fatal(err)
	}
	defer connection.Close()

	for _, name := range []string{"host.panic", "host.broken"} {
		_, payload := postJSON(t, ports[0], nil, toolCallBody("1", name))
		assertInternalRPCError(t, "jsonrpc "+name, payload)

		_, payload = postJSON(t, ports[1], map[string]string{"Accept": "application/json, text/event-stream"}, toolCallBody("2", name))
		assertInternalRPCError(t, "mcp "+name, payload)

		// 同一条 WebSocket 连接在内部错误后必须还能用。
		if err = socket.Write(ctx, websocket.MessageText, []byte(toolCallBody("3", name))); err != nil {
			t.Fatalf("websocket %s write: %v", name, err)
		}
		_, frame, readErr := socket.Read(ctx)
		if readErr != nil {
			t.Fatalf("websocket %s closed the connection: %v", name, readErr)
		}
		assertInternalRPCError(t, "websocket "+name, string(frame))

		params, structErr := structpb.NewStruct(map[string]interface{}{"name": name, "arguments": map[string]interface{}{}})
		if structErr != nil {
			t.Fatal(structErr)
		}
		_, callErr := xjb_api_grpc_protobuf.NewAPIServiceClient(connection).Call(ctx, &xjb_api_grpc_protobuf.CallRequest{
			RequestId: "4", Method: "tools/call", Params: params,
		})
		if status.Code(callErr) != codes.Internal || strings.Contains(callErr.Error(), "host-secret") {
			t.Fatalf("grpc %s: %v", name, callErr)
		}
	}
	assertJSONRPCTestMethod(t, ports[0])
	assertMCPTestMethod(t, ports[1])
	assertGRPCTestMethod(t, ports[3])
}

// JSON-RPC 通知（没有 id）不论成败都不回包。
func TestNotificationsNeverReceiveResponses(t *testing.T) {
	ports := startWithMethods(t,
		publicMethod("host.broken", func(context.Context, interface{}) (interface{}, error) {
			return nil, errors.New(internalFailureDetail)
		}),
	)
	notifications := []string{
		`{"jsonrpc":"2.0","method":"tools/call","params":{"name":"test","arguments":{}}}`,
		`{"jsonrpc":"2.0","method":"tools/call","params":{"name":"host.broken","arguments":{}}}`,
		`{"jsonrpc":"2.0","method":"notifications/initialized"}`,
	}
	for _, body := range notifications {
		if code, payload := postJSON(t, ports[0], nil, body); code != http.StatusNoContent || payload != "" {
			t.Fatalf("jsonrpc notification got a response: status=%d body=%q request=%s", code, payload, body)
		}
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	socket, _, err := websocket.Dial(ctx, "ws://127.0.0.1:"+strconv.Itoa(ports[2])+"/", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer socket.CloseNow()
	for _, body := range append(notifications, toolCallBody("after-notifications", "test")) {
		if err = socket.Write(ctx, websocket.MessageText, []byte(body)); err != nil {
			t.Fatal(err)
		}
	}
	_, frame, err := socket.Read(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(frame), `"after-notifications"`) {
		t.Fatalf("websocket notification got a response: %s", frame)
	}
}

func TestJSONRPCRejectsOversizedBody(t *testing.T) {
	executed := false
	ports := startWithMethods(t, publicMethod("host.sink", func(context.Context, interface{}) (interface{}, error) {
		executed = true
		return "ok", nil
	}))
	body := bytes.Replace([]byte(toolCallBody("1", "host.sink")), []byte(`"arguments":{}`),
		[]byte(`"arguments":{"blob":"`+strings.Repeat("a", 5<<20)+`"}`), 1)
	code, payload := postJSON(t, ports[0], nil, string(body))
	if executed || code != http.StatusRequestEntityTooLarge || !strings.Contains(payload, `"error"`) {
		t.Fatalf("oversized body was accepted: executed=%v status=%d body=%.200s", executed, code, payload)
	}
}

// 缺 schema 的方法会让 MCP 官方 SDK 在每个请求里 panic，必须在启动期拒绝。
func TestStartRejectsMethodsMCPCannotDescribe(t *testing.T) {
	for name, schema := range map[string]map[string]interface{}{
		"nil schema":        nil,
		"non-object schema": {"type": "string"},
	} {
		t.Run(name, func(t *testing.T) {
			options := testOptions(openSDKTestDB(t), freePorts(t, 4))
			method := publicMethod("host.no_schema", func(context.Context, interface{}) (interface{}, error) { return nil, nil })
			method.InputSchema = schema
			options.ExtensionMethods = func() []*XJBAPIMethod { return []*XJBAPIMethod{method} }
			if err := StartAPIServices(options); err == nil {
				StopApiServices()
				t.Fatal("start accepted a method MCP cannot describe")
			} else if !strings.Contains(err.Error(), "host.no_schema") {
				t.Fatalf("error does not name the method: %v", err)
			}
		})
	}
}

// 业务错误码误填 0 时不得被当成成功返回。
func TestBusinessErrorWithSuccessCodeIsNotSuccess(t *testing.T) {
	ports := startWithMethods(t, publicMethod("host.zero_code", func(context.Context, interface{}) (interface{}, error) {
		return nil, &xjb_api_error_code.XJBAPIError{Code: xjb_api_error_code.Success, Message: "forgot the code"}
	}))
	_, payload := postJSON(t, ports[0], nil, toolCallBody("1", "host.zero_code"))
	assertInternalRPCError(t, "jsonrpc", payload)
}

// 停止服务超过宽限期后，仍在执行的请求必须收到取消信号。
func TestStopCancelsRequestsThatOutliveTheGracePeriod(t *testing.T) {
	started := make(chan struct{})
	cancelled := make(chan struct{})
	release := make(chan struct{})
	defer close(release)
	ports := startWithMethods(t, publicMethod("host.hang", func(ctx context.Context, _ interface{}) (interface{}, error) {
		close(started)
		select {
		case <-ctx.Done():
			close(cancelled)
		case <-release:
		}
		return nil, ctx.Err()
	}))
	go func() {
		response, err := http.Post("http://127.0.0.1:"+strconv.Itoa(ports[0])+"/", "application/json", strings.NewReader(toolCallBody("1", "host.hang")))
		if err == nil {
			_ = response.Body.Close()
		}
	}()
	<-started
	StopApiServices()
	select {
	case <-cancelled:
	case <-time.After(2 * time.Second):
		t.Fatal("request kept running after the service stopped")
	}
}
