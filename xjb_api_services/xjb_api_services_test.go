package xjb_api_services

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"github.com/0xdevelop/xjbBox/xjb_api_services/xjb_api_error_code"
	"github.com/0xdevelop/xjbBox/xjb_api_services/xjb_api_grpc/xjb_api_grpc_protobuf"
	"github.com/0xdevelop/xjbBox/xjb_api_services/xjb_api_user"
	"github.com/0xdevelop/xjbBox/xjb_storage"
	"github.com/coder/websocket"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/protobuf/types/known/structpb"
	"gorm.io/gorm"
)

func TestStartAPIServicesServesBuiltinAndHostMethods(t *testing.T) {
	db := openSDKTestDB(t)
	ports := freePorts(t, 4)
	options := testOptions(db, ports)
	if err := StartAPIServices(options); err != nil {
		t.Fatalf("start: %v", err)
	}
	t.Cleanup(StopAPIServices)

	assertJSONRPCTestMethod(t, ports[0])
	assertMCPTestMethod(t, ports[1])
	assertWebSocketTestMethod(t, ports[2])
	assertGRPCTestMethod(t, ports[3])
	assertProtectedMethodDenied(t, ports[0])
	assertMCPDiscoversBuiltinAndExtension(t, ports[1])

	StopAPIServices()
	if err := StartAPIServices(options); err != nil {
		t.Fatalf("restart: %v", err)
	}
	assertJSONRPCTestMethod(t, ports[0])
}

func TestStartAPIServicesReusesProtectedExtensionMethod(t *testing.T) {
	db := openSDKTestDB(t)
	ports := freePorts(t, 1)
	method := XJBAPIMethod{
		Name:   "host.protected",
		Access: XJBAPIMethodAccessLogin,
		InputSchema: map[string]interface{}{
			"type":       "object",
			"properties": map[string]interface{}{},
		},
		Execute: func(context.Context, map[string]interface{}) (interface{}, error) {
			return "protected", nil
		},
	}
	options := XJBAPIOptions{
		ServerName:    "sdk-test",
		ServerVersion: "v0.0.1",
		API: &XJBAPIConfig{
			APICfgJsonRPC: &XJBAPIConfigJsonRPC{Enabled: true, BindAddress: "127.0.0.1", Port: ports[0]},
		},
		DB:      db,
		Methods: []XJBAPIMethod{method},
	}
	if err := StartAPIServices(options); err != nil {
		t.Fatalf("start: %v", err)
	}
	StopAPIServices()
	if _, exists := method.InputSchema["properties"].(map[string]interface{})["jwt_token"]; exists {
		t.Fatal("start mutated the host method schema")
	}
	if err := StartAPIServices(options); err != nil {
		t.Fatalf("restart with the same method: %v", err)
	}
	t.Cleanup(StopAPIServices)
}

func TestStartAPIServicesRejectsUnsupportedAuthType(t *testing.T) {
	db := openSDKTestDB(t)
	err := StartAPIServices(XJBAPIOptions{
		ServerName:    "sdk-test",
		ServerVersion: "v0.0.1",
		API:           &XJBAPIConfig{},
		Auth:          &XJBAPIAuthConfig{AuthType: "unknown"},
		DB:            db,
	})
	if err == nil || err.Error() != "unsupported auth type" {
		t.Fatalf("unsupported auth type was not rejected: %v", err)
	}
}

func TestProtectedExtensionMethodRequiresCredential(t *testing.T) {
	db := openSDKTestDB(t)
	ports := freePorts(t, 1)
	options := XJBAPIOptions{
		ServerName:    "sdk-test",
		ServerVersion: "v0.0.1",
		API: &XJBAPIConfig{
			APICfgJsonRPC: &XJBAPIConfigJsonRPC{Enabled: true, BindAddress: "127.0.0.1", Port: ports[0]},
		},
		Auth: &XJBAPIAuthConfig{
			Session: &XJBAPIAuthConfigSession{
				JWTSigningSecret:       "sdk-test-jwt-signing-secret-value",
				Issuer:                 "sdk-test",
				Audience:               "sdk-test-client",
				AccessTokenTTLSeconds:  60,
				RefreshTokenTTLSeconds: 120,
			},
		},
		DB: db,
		Methods: []XJBAPIMethod{{
			Name:   "host.whoami",
			Access: XJBAPIMethodAccessLogin,
			InputSchema: map[string]interface{}{
				"type":       "object",
				"properties": map[string]interface{}{},
			},
			Execute: func(ctx context.Context, _ map[string]interface{}) (interface{}, error) {
				caller, err := Caller(ctx)
				if err != nil {
					return nil, err
				}
				return caller.User.UserName, nil
			},
		}},
	}
	if err := StartAPIServices(options); err != nil {
		t.Fatalf("start: %v", err)
	}
	t.Cleanup(StopAPIServices)

	const password = "sdk-test-password"
	if _, err := xjb_api_user.Create(db, "sdk_user", "sdk@example.com", password, time.Now().UTC()); err != nil {
		t.Fatal(err)
	}
	denied := callJSONRPC(t, ports[0], `{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"host.whoami","arguments":{}}}`)
	if denied.Result == nil || !denied.Result.IsError {
		t.Fatalf("protected extension was not denied: %#v", denied.Result)
	}
	errorContent := decodeToolError(t, denied.Result)
	if errorContent["error_code"] != float64(xjb_api_error_code.PermissionDenied) {
		t.Fatalf("protected extension error = %#v", errorContent)
	}

	login := callJSONRPC(t, ports[0], `{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"auth.login.email","arguments":{"login_method":"password","email":"sdk@example.com","password":"sdk-test-password"}}}`)
	if login.Result == nil || login.Result.IsError {
		t.Fatalf("login failed: %#v", login.Result)
	}
	var tokens map[string]interface{}
	if err := json.Unmarshal([]byte(resultText(t, login.Result)), &tokens); err != nil {
		t.Fatal(err)
	}
	jwt, _ := tokens["jwt_token"].(string)
	if jwt == "" {
		t.Fatalf("login returned no jwt: %#v", tokens)
	}
	allowedBody := `{"jsonrpc":"2.0","id":5,"method":"tools/call","params":{"name":"host.whoami","arguments":{"jwt_token":"` + jwt + `"}}}`
	allowed := callJSONRPC(t, ports[0], allowedBody)
	if allowed.Result == nil || allowed.Result.IsError || resultText(t, allowed.Result) != "sdk_user" {
		t.Fatalf("protected extension did not run for the logged-in user: %#v", allowed.Result)
	}
}

func TestStartAPIServicesRejectsMissingDatabase(t *testing.T) {
	err := StartAPIServices(XJBAPIOptions{
		ServerName:    "sdk-test",
		ServerVersion: "v0.0.1",
		API:           &XJBAPIConfig{},
	})
	if err == nil || err.Error() != "api database is required" {
		t.Fatalf("missing database was not rejected: %v", err)
	}
}

func TestStartAPIServicesCleansUpAfterListenFailure(t *testing.T) {
	db := openSDKTestDB(t)
	ports := freePorts(t, 4)
	blocker, err := net.Listen("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(ports[1])))
	if err != nil {
		t.Fatal(err)
	}
	defer blocker.Close()

	if err = StartAPIServices(testOptions(db, ports)); err == nil {
		StopAPIServices()
		t.Fatal("listen conflict was not rejected")
	}

	ports[1] = freePorts(t, 1)[0]
	if err = StartAPIServices(testOptions(db, ports)); err != nil {
		t.Fatalf("start after failed listen: %v", err)
	}
	t.Cleanup(StopAPIServices)
	assertJSONRPCTestMethod(t, ports[0])
}

func testOptions(db *gorm.DB, ports []int) XJBAPIOptions {
	return XJBAPIOptions{
		ServerName:    "sdk-test",
		ServerVersion: "v0.0.1",
		API: &XJBAPIConfig{
			APICfgJsonRPC:   &XJBAPIConfigJsonRPC{Enabled: true, BindAddress: "127.0.0.1", Port: ports[0]},
			APICfgMCP:       &XJBAPIConfigMCP{Enabled: true, BindAddress: "127.0.0.1", Port: ports[1], MCPTransportType: MCPTransportTypeStreamableHTTP},
			APICfgWebSocket: &XJBAPIConfigWebSocket{Enabled: true, BindAddress: "127.0.0.1", Port: ports[2]},
			APICfgGRPC:      &XJBAPIConfigGRPC{Enabled: true, BindAddress: "127.0.0.1", Port: ports[3]},
		},
		DB: db,
		Methods: []XJBAPIMethod{{
			Name:        "test",
			Description: "检查统一 API 调用链是否可用",
			Access:      XJBAPIMethodAccessPublic,
			InputSchema: map[string]interface{}{
				"type":                 "object",
				"additionalProperties": false,
			},
			Execute: func(context.Context, map[string]interface{}) (interface{}, error) {
				return "this is test method, request is success", nil
			},
		}},
	}
}

func openSDKTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	storage, err := xjb_storage.New(xjb_storage.XJBStorageDBTypeSqlite, xjb_storage.XJBStorageConfig{
		Sqlite: &xjb_storage.XJBStorageConfigSqlite{Path: filepath.Join(t.TempDir(), "sdk.db")},
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = storage.Close() })
	db, err := storage.DB(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return db
}

func freePorts(t *testing.T, count int) []int {
	t.Helper()
	ports := make([]int, 0, count)
	listeners := make([]net.Listener, 0, count)
	for range count {
		listener, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		listeners = append(listeners, listener)
		ports = append(ports, listener.Addr().(*net.TCPAddr).Port)
	}
	for _, listener := range listeners {
		_ = listener.Close()
	}
	return ports
}

func assertJSONRPCTestMethod(t *testing.T, port int) {
	t.Helper()
	body := []byte(`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"test","arguments":{}}}`)
	response, err := http.Post("http://127.0.0.1:"+strconv.Itoa(port)+"/", "application/json", bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	payload, err := io.ReadAll(response.Body)
	if err != nil {
		t.Fatal(err)
	}
	var rpcResponse struct {
		Result *mcp.CallToolResult `json:"result"`
	}
	if err = json.Unmarshal(payload, &rpcResponse); err != nil {
		t.Fatalf("decode jsonrpc: %v body=%s", err, payload)
	}
	if rpcResponse.Result == nil || rpcResponse.Result.IsError || resultText(t, rpcResponse.Result) != "this is test method, request is success" {
		t.Fatalf("jsonrpc test method: %s", payload)
	}
}

func assertProtectedMethodDenied(t *testing.T, port int) {
	t.Helper()
	body := []byte(`{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"auth.api_key.list","arguments":{}}}`)
	response, err := http.Post("http://127.0.0.1:"+strconv.Itoa(port)+"/", "application/json", bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	payload, err := io.ReadAll(response.Body)
	if err != nil {
		t.Fatal(err)
	}
	var rpcResponse struct {
		Result *mcp.CallToolResult `json:"result"`
	}
	if err = json.Unmarshal(payload, &rpcResponse); err != nil {
		t.Fatalf("decode protected call: %v body=%s", err, payload)
	}
	if rpcResponse.Result == nil || !rpcResponse.Result.IsError {
		t.Fatalf("protected method was not denied: %s", payload)
	}
	errorContent := decodeToolError(t, rpcResponse.Result)
	if errorContent["error_code"] != float64(xjb_api_error_code.PermissionDenied) {
		t.Fatalf("protected method error = %#v body=%s", errorContent, payload)
	}
}

func assertMCPDiscoversBuiltinAndExtension(t *testing.T, port int) {
	t.Helper()
	body := []byte(`{
		"jsonrpc":"2.0",
		"id":"mcp-list",
		"method":"tools/list",
		"params":{
			"_meta":{
				"io.modelcontextprotocol/protocolVersion":"2026-07-28",
				"io.modelcontextprotocol/clientInfo":{"name":"test-client","version":"1.0.0"},
				"io.modelcontextprotocol/clientCapabilities":{"extensions":{}}
			}
		}
	}`)
	request, err := http.NewRequest(http.MethodPost, "http://127.0.0.1:"+strconv.Itoa(port)+"/", bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Accept", "application/json, text/event-stream")
	request.Header.Set("Mcp-Protocol-Version", "2026-07-28")
	request.Header.Set("Mcp-Method", "tools/list")
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	payload, err := io.ReadAll(response.Body)
	if err != nil {
		t.Fatal(err)
	}
	if response.StatusCode != http.StatusOK {
		t.Fatalf("mcp list status %d: %s", response.StatusCode, payload)
	}
	var rpcResponse struct {
		Result struct {
			Tools []struct {
				Name string `json:"name"`
			} `json:"tools"`
		} `json:"result"`
	}
	if err = json.Unmarshal(payload, &rpcResponse); err != nil {
		t.Fatalf("decode mcp list: %v body=%s", err, payload)
	}
	found := map[string]bool{}
	for _, tool := range rpcResponse.Result.Tools {
		found[tool.Name] = true
	}
	if !found["test"] || !found["auth.login.email"] || found["auth.api_key.list"] {
		t.Fatalf("anonymous mcp list must hold exactly the public methods: %s", payload)
	}
}

type jsonRPCCall struct {
	Result *mcp.CallToolResult `json:"result"`
}

func callJSONRPC(t *testing.T, port int, body string) jsonRPCCall {
	t.Helper()
	response, err := http.Post("http://127.0.0.1:"+strconv.Itoa(port)+"/", "application/json", bytes.NewReader([]byte(body)))
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	payload, err := io.ReadAll(response.Body)
	if err != nil {
		t.Fatal(err)
	}
	var rpcResponse jsonRPCCall
	if err = json.Unmarshal(payload, &rpcResponse); err != nil {
		t.Fatalf("decode jsonrpc: %v body=%s", err, payload)
	}
	return rpcResponse
}

func decodeToolError(t *testing.T, result *mcp.CallToolResult) map[string]interface{} {
	t.Helper()
	errorContent := make(map[string]interface{})
	if err := json.Unmarshal([]byte(resultText(t, result)), &errorContent); err != nil {
		t.Fatalf("decode error content: %v", err)
	}
	return errorContent
}

func assertMCPTestMethod(t *testing.T, port int) {
	t.Helper()
	body := []byte(`{
		"jsonrpc":"2.0",
		"id":"mcp-sdk",
		"method":"tools/call",
		"params":{
			"name":"test",
			"arguments":{},
			"_meta":{
				"io.modelcontextprotocol/protocolVersion":"2026-07-28",
				"io.modelcontextprotocol/clientInfo":{"name":"test-client","version":"1.0.0"},
				"io.modelcontextprotocol/clientCapabilities":{"extensions":{}}
			}
		}
	}`)
	request, err := http.NewRequest(http.MethodPost, "http://127.0.0.1:"+strconv.Itoa(port)+"/", bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Accept", "application/json, text/event-stream")
	request.Header.Set("Mcp-Protocol-Version", "2026-07-28")
	request.Header.Set("Mcp-Method", "tools/call")
	request.Header.Set("Mcp-Name", "test")
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	payload, err := io.ReadAll(response.Body)
	if err != nil {
		t.Fatal(err)
	}
	if response.StatusCode != http.StatusOK {
		t.Fatalf("mcp status %d: %s", response.StatusCode, payload)
	}
	var rpcResponse struct {
		Result *mcp.CallToolResult `json:"result"`
	}
	if err = json.Unmarshal(payload, &rpcResponse); err != nil {
		t.Fatalf("decode mcp: %v body=%s", err, payload)
	}
	if rpcResponse.Result == nil || rpcResponse.Result.IsError || resultText(t, rpcResponse.Result) != "this is test method, request is success" {
		t.Fatalf("mcp test method: %s", payload)
	}
}

func assertWebSocketTestMethod(t *testing.T, port int) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	connection, _, err := websocket.Dial(ctx, "ws://127.0.0.1:"+strconv.Itoa(port)+"/", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer connection.CloseNow()
	payload := []byte(`{"jsonrpc":"2.0","id":"ws-sdk","method":"tools/call","params":{"name":"test","arguments":{}}}`)
	if err = connection.Write(ctx, websocket.MessageText, payload); err != nil {
		t.Fatal(err)
	}
	_, responsePayload, err := connection.Read(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var envelope struct {
		Result *mcp.CallToolResult `json:"result"`
	}
	if err = json.Unmarshal(responsePayload, &envelope); err != nil {
		t.Fatalf("decode websocket: %v body=%s", err, responsePayload)
	}
	if envelope.Result == nil || envelope.Result.IsError || resultText(t, envelope.Result) != "this is test method, request is success" {
		t.Fatalf("websocket test method: %s", responsePayload)
	}
}

func assertGRPCTestMethod(t *testing.T, port int) {
	t.Helper()
	connection, err := grpc.NewClient(
		"127.0.0.1:"+strconv.Itoa(port),
		grpc.WithTransportCredentials(insecure.NewCredentials()),
	)
	if err != nil {
		t.Fatal(err)
	}
	defer connection.Close()
	params, err := structpb.NewStruct(map[string]interface{}{
		"name":      "test",
		"arguments": map[string]interface{}{},
	})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	response, err := xjb_api_grpc_protobuf.NewAPIServiceClient(connection).Call(ctx, &xjb_api_grpc_protobuf.CallRequest{
		RequestId: "grpc-sdk",
		Method:    "tools/call",
		Params:    params,
	})
	if err != nil {
		t.Fatal(err)
	}
	if response.GetResult() == nil {
		t.Fatal("grpc response has no result")
	}
	result := response.GetResult().AsMap()
	if result["isError"] != false {
		t.Fatalf("grpc test method: %#v", result)
	}
}

func resultText(t *testing.T, result *mcp.CallToolResult) string {
	t.Helper()
	if len(result.Content) != 1 {
		t.Fatalf("unexpected content: %#v", result)
	}
	text, ok := result.Content[0].(*mcp.TextContent)
	if !ok {
		t.Fatalf("unexpected content type: %#v", result.Content[0])
	}
	return text.Text
}
