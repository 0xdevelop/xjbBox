package xjb_api_services

import (
	"context"
	"encoding/json"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/0xdevelop/xjbBox/xjb_api_services/xjb_api_error_code"
	"github.com/0xdevelop/xjbBox/xjb_api_services/xjb_api_grpc/xjb_api_grpc_protobuf"
	"github.com/coder/websocket"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/protobuf/types/known/structpb"
)

// 字段编排以 MCP 为准：同一次调用经四种协议返回的 result 必须逐字段相同。
func TestEveryProtocolReturnsTheSameMCPResult(t *testing.T) {
	ports := startWithMethods(t,
		PublicMethod("host.order", "", func(_ context.Context, input struct {
			SKU string `json:"sku,omitempty"`
		}) (map[string]interface{}, error) {
			return map[string]interface{}{"order_id": "o-1", "amount": 12.5, "sku": input.SKU}, nil
		}),
		publicMethod("host.rejected", func(context.Context, map[string]interface{}) (interface{}, error) {
			return nil, &xjb_api_error_code.XJBAPIError{Code: 20001, Message: "out of stock"}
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

	resultOf := func(protocol string, payload []byte) map[string]interface{} {
		t.Helper()
		var envelope struct {
			Result map[string]interface{} `json:"result"`
		}
		if err := json.Unmarshal(payload, &envelope); err != nil || envelope.Result == nil {
			t.Fatalf("%s returned no result: %v %s", protocol, err, payload)
		}
		return envelope.Result
	}

	for name, params := range map[string]map[string]interface{}{
		"success":           {"name": "host.order", "arguments": map[string]interface{}{"sku": "s-1"}},
		"omitted arguments": {"name": "host.order"},
		"wrong argument":    {"name": "host.order", "arguments": map[string]interface{}{"sku": 7.0}},
		"business error":    {"name": "host.rejected", "arguments": map[string]interface{}{}},
		"permission denied": {"name": "auth.api_key.list", "arguments": map[string]interface{}{}},
	} {
		t.Run(name, func(t *testing.T) {
			encoded, err := json.Marshal(map[string]interface{}{"jsonrpc": "2.0", "id": "1", "method": "tools/call", "params": params})
			if err != nil {
				t.Fatal(err)
			}
			_, payload := postJSON(t, ports[1], map[string]string{"Accept": "application/json, text/event-stream"}, string(encoded))
			want := resultOf("mcp", []byte(payload))

			_, payload = postJSON(t, ports[0], nil, string(encoded))
			if got := resultOf("jsonrpc", []byte(payload)); !reflect.DeepEqual(got, want) {
				t.Fatalf("jsonrpc differs from mcp:\n got %v\nwant %v", got, want)
			}
			if err = socket.Write(ctx, websocket.MessageText, encoded); err != nil {
				t.Fatal(err)
			}
			_, frame, err := socket.Read(ctx)
			if err != nil {
				t.Fatal(err)
			}
			if got := resultOf("websocket", frame); !reflect.DeepEqual(got, want) {
				t.Fatalf("websocket differs from mcp:\n got %v\nwant %v", got, want)
			}
			grpcParams, err := structpb.NewStruct(params)
			if err != nil {
				t.Fatal(err)
			}
			response, err := xjb_api_grpc_protobuf.NewAPIServiceClient(connection).Call(ctx, &xjb_api_grpc_protobuf.CallRequest{
				RequestId: "1", Method: "tools/call", Params: grpcParams,
			})
			if err != nil {
				t.Fatal(err)
			}
			if got := response.GetResult().AsMap(); !reflect.DeepEqual(got, want) {
				t.Fatalf("grpc differs from mcp:\n got %v\nwant %v", got, want)
			}
		})
	}
}

// 同一条 WebSocket 连接上，未完成的慢调用不能挡住后面的调用。
func TestWebSocketRunsCallsConcurrently(t *testing.T) {
	release := make(chan struct{})
	ports := startWithMethods(t, publicMethod("host.slow", func(ctx context.Context, _ map[string]interface{}) (interface{}, error) {
		select {
		case <-release:
			return "slow done", nil
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}))
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	socket, _, err := websocket.Dial(ctx, "ws://127.0.0.1:"+strconv.Itoa(ports[2])+"/", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer socket.CloseNow()
	for _, body := range []string{toolCallBody("slow", "host.slow"), toolCallBody("fast", "test")} {
		if err = socket.Write(ctx, websocket.MessageText, []byte(body)); err != nil {
			t.Fatal(err)
		}
	}
	for _, id := range []string{"fast", "slow"} {
		_, frame, readErr := socket.Read(ctx)
		if readErr != nil {
			t.Fatalf("waiting for %s: %v", id, readErr)
		}
		if !strings.Contains(string(frame), `"id":"`+id+`"`) {
			t.Fatalf("want response %s, got %s", id, frame)
		}
		if id == "fast" {
			close(release)
		}
	}
}
