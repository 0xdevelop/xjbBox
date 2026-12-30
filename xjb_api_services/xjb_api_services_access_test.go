package xjb_api_services

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"
)

type noInput struct{}

func whoami(ctx context.Context, _ noInput) (map[string]string, error) {
	caller, err := Caller(ctx)
	if err != nil {
		return map[string]string{"source": "anonymous"}, nil
	}
	return map[string]string{"source": caller.AuthSource}, nil
}

// 三种准入方式对三种来访者的结果，以及成品侧经 MCP 能看到什么，必须一致：能调用才看得到。
func TestAccessDecidesWhoCanCallAndSee(t *testing.T) {
	db, ports := openSDKTestDB(t), freePorts(t, 2)
	options := asyncOptions(db, ports[0],
		PublicMethod("host.public", "公开", whoami),
		LoginMethod("host.login", "登录", whoami),
		APIKeyMethod("host.api_key", "第三方", whoami),
	)
	options.API.APICfgMCP = &XJBAPIConfigMCP{Enabled: true, BindAddress: "127.0.0.1", Port: ports[1]}
	options.Auth.APIKeyPrefix = "shop_"
	startAsync(t, options)
	session := login(t, db, ports[0], "alice")
	key := callOK(t, ports[0], session, "auth.api_key.issue", map[string]interface{}{"name": "partner"})["api_key"].(string)
	if !strings.HasPrefix(key, "shop_") {
		t.Fatal("configured API key prefix was not used")
	}

	for name, visitor := range map[string]struct {
		token   string
		source  string
		allowed []string
	}{
		"anonymous":     {"", "anonymous", []string{"host.public"}},
		"invalid token": {"shop_unknown", "anonymous", []string{"host.public"}},
		"api key":       {key, AuthSourceAPIKey, []string{"host.public", "host.api_key"}},
		"login":         {session, AuthSourceSession, []string{"host.public", "host.login", "host.api_key"}},
	} {
		t.Run(name, func(t *testing.T) {
			visible, scope := listTools(t, ports[1], visitor.token)
			if scope != "private" {
				t.Errorf("cacheScope = %q: one visitor's list could be served to another", scope)
			}
			for _, method := range []string{"host.public", "host.login", "host.api_key"} {
				want := slices.Contains(visitor.allowed, method)
				content, ok := call(t, ports[0], visitor.token, method, nil)
				if ok != want || slices.Contains(visible, method) != want {
					t.Errorf("%s: callable=%v visible=%v, want %v", method, ok, slices.Contains(visible, method), want)
				}
				if ok && method != "host.public" && content["source"] != visitor.source {
					t.Errorf("%s: source = %v", method, content["source"])
				}
			}
			if visitor.source != AuthSourceSession && slices.Contains(visible, "auth.api_key.issue") {
				t.Error("key management is visible without a login")
			}
		})
	}

	// 进程内调用走同一套规则。
	if _, err := Call(context.Background(), "host.login", nil); !errors.Is(err, ErrPermissionDenied) {
		t.Fatalf("in-process anonymous call returned %v", err)
	}
	arguments := map[string]interface{}{"jwt_token": session}
	if got, err := Call(context.Background(), "host.login", arguments); err != nil || got.(map[string]string)["source"] != AuthSourceSession {
		t.Fatalf("in-process call = %v %v", got, err)
	}
	if arguments["jwt_token"] != session {
		t.Fatal("Call changed the caller's arguments")
	}

	callOK(t, ports[0], session, "user.nickname.change", map[string]interface{}{"nick_name": "爱丽丝"})
	if user := callOK(t, ports[0], session, "auth.jwt_token.check", nil)["user"].(map[string]interface{}); user["nick_name"] != "爱丽丝" {
		t.Fatalf("user = %v", user)
	}
}

func listTools(t *testing.T, port int, token string) (names []string, cacheScope string) {
	t.Helper()
	headers := map[string]string{
		"Accept": "application/json, text/event-stream", "Mcp-Protocol-Version": "2026-07-28", "Mcp-Method": "tools/list",
	}
	if token != "" {
		headers["Authorization"] = "Bearer " + token
	}
	_, payload := postJSON(t, port, headers, `{"jsonrpc":"2.0","id":"1","method":"tools/list","params":{"_meta":{
		"io.modelcontextprotocol/protocolVersion":"2026-07-28",
		"io.modelcontextprotocol/clientInfo":{"name":"test","version":"1"},
		"io.modelcontextprotocol/clientCapabilities":{}}}}`)
	var envelope struct {
		Result struct {
			CacheScope string `json:"cacheScope"`
			Tools      []struct {
				Name string `json:"name"`
			} `json:"tools"`
		} `json:"result"`
	}
	if err := json.Unmarshal([]byte(payload), &envelope); err != nil || len(envelope.Result.Tools) == 0 {
		t.Fatalf("tools/list: %v %s", err, payload)
	}
	for _, tool := range envelope.Result.Tools {
		names = append(names, tool.Name)
	}
	return names, envelope.Result.CacheScope
}

func TestStartRejectsAmbiguousAPIKeyPrefix(t *testing.T) {
	for _, prefix := range []string{"key", "Key_", "a.b_", "_", "much_too_long_"} {
		options := asyncOptions(openSDKTestDB(t), freePorts(t, 1)[0])
		options.Auth.APIKeyPrefix = prefix
		if err := StartAPIServices(options); err == nil {
			StopAPIServices()
			t.Errorf("prefix %q was accepted", prefix)
		}
	}
}
