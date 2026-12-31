package xjb_api_method

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/0xdevelop/xjbBox/xjb_api_services/xjb_api_error_code"
)

type searchInput struct {
	Keyword string   `json:"keyword" jsonschema:"搜索词"`
	Limit   int      `json:"limit,omitempty" jsonschema:"返回条数"`
	Tags    []string `json:"tags,omitempty"`
}

func search(_ context.Context, input searchInput) (searchInput, error) { return input, nil }

func TestNewDescribesAndChecksArguments(t *testing.T) {
	method := New(XJBAPIMethodAccessLogin, "search", "", search)
	schema, err := json.Marshal(method.InputSchema)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`"required":["keyword"]`, `"description":"搜索词"`, `"additionalProperties":false`, `"type":"object"`} {
		if !strings.Contains(string(schema), want) {
			t.Errorf("schema lacks %s: %s", want, schema)
		}
	}

	got, err := method.Execute(context.Background(), map[string]interface{}{"keyword": "sdk", "limit": 5.0, "tags": []interface{}{"a"}})
	if input, ok := got.(searchInput); err != nil || !ok || input.Keyword != "sdk" || input.Limit != 5 || len(input.Tags) != 1 {
		t.Fatalf("got %+v err %v", got, err)
	}
	for name, test := range map[string]struct {
		arguments map[string]interface{}
		reason    string
	}{
		"missing required": {nil, `missing ["keyword"]`},
		"unknown argument": {map[string]interface{}{"keyword": "sdk", "keywrod": "typo"}, `unknown ["keywrod"]`},
		"wrong type":       {map[string]interface{}{"keyword": 7.0}, "keyword: "},
		"not an integer":   {map[string]interface{}{"keyword": "sdk", "limit": 1.5}, "limit: "},
	} {
		_, err = method.Execute(context.Background(), test.arguments)
		businessErr, ok := xjb_api_error_code.As(err)
		if !ok || businessErr.Code != xjb_api_error_code.InvalidArguments || !strings.Contains(businessErr.Message, test.reason) ||
			strings.Contains(businessErr.Message, "validating") {
			t.Errorf("%s: message = %v, want a readable reason with %q", name, err, test.reason)
		}
	}
}

func TestDecodeFailuresDoNotRevealGoTypes(t *testing.T) {
	type numbers struct {
		Small int8 `json:"small"`
	}
	method := New(XJBAPIMethodAccessLogin, "numbers", "", func(_ context.Context, input numbers) (numbers, error) { return input, nil })
	_, err := method.Execute(context.Background(), map[string]interface{}{"small": 1000.0})
	if err == nil || strings.Contains(err.Error(), "numbers") || strings.Contains(err.Error(), "int8") {
		t.Fatalf("error = %v", err)
	}
}

func TestMethodsPrintGroupedByAccess(t *testing.T) {
	methods := XJBAPIMethods{
		New(XJBAPIMethodAccessAPIKey, "order.sync", "同步订单", search),
		New(XJBAPIMethodAccessLogin, "order.export", "导出订单", search).RunAsync(),
		New(XJBAPIMethodAccessPublic, "product.list", "浏览商品", search),
	}
	want := `public（无需鉴权）1 个
  product.list                 浏览商品
login（登录后可用）1 个
  order.export                 导出订单 [异步]
api_key（登录或 API key 可用）1 个
  order.sync                   同步订单
`
	if got := methods.String(); got != want {
		t.Fatalf("got:\n%s\nwant:\n%s", got, want)
	}
}

func TestRegisterRejectsBrokenMethods(t *testing.T) {
	t.Cleanup(Reset)
	valid := New(XJBAPIMethodAccessLogin, "ok", "", search)
	with := func(change func(*XJBAPIMethod)) XJBAPIMethod {
		method := valid
		change(&method)
		return method
	}
	for name, test := range map[string]struct {
		methods []XJBAPIMethod
		want    string
	}{
		"no name":               {[]XJBAPIMethod{with(func(m *XJBAPIMethod) { m.Name = "" })}, "name is required"},
		"duplicate":             {[]XJBAPIMethod{valid, valid}, `"ok": already registered`},
		"no function":           {[]XJBAPIMethod{New[searchInput, any](XJBAPIMethodAccessLogin, "ok", "", nil)}, "execute function is required"},
		"input is not a struct": {[]XJBAPIMethod{New(XJBAPIMethodAccessLogin, "ok", "", func(context.Context, string) (any, error) { return nil, nil })}, "type object is required"},
		"unsupported field":     {[]XJBAPIMethod{New(XJBAPIMethodAccessLogin, "ok", "", func(context.Context, struct{ C chan int }) (any, error) { return nil, nil })}, "input type"},
		"unknown access":        {[]XJBAPIMethod{with(func(m *XJBAPIMethod) { m.Access = 9 })}, "invalid access"},
		"reserved argument": {[]XJBAPIMethod{New(XJBAPIMethodAccessLogin, "ok", "", func(context.Context, struct {
			Token string `json:"jwt_token"`
		}) (any, error) {
			return nil, nil
		})}, "reserved for authentication"},
		"steps on a sync method": {[]XJBAPIMethod{with(func(m *XJBAPIMethod) { m.Steps = []XJBAPIMethodStep{{Name: "a"}} })}, "only available to async"},
		"duplicate step": {[]XJBAPIMethod{with(func(m *XJBAPIMethod) {
			m.Async, m.Steps = true, []XJBAPIMethodStep{{Name: "a"}, {Name: "a"}}
		})}, `duplicate step "a"`},
		"bad status": {[]XJBAPIMethod{with(func(m *XJBAPIMethod) {
			m.Async, m.Steps = true, []XJBAPIMethodStep{{Name: "a", Statuses: []string{"Not OK"}}}
		})}, "invalid or duplicate status"},
	} {
		t.Run(name, func(t *testing.T) {
			Reset()
			if err := Register(test.methods...); err == nil || !strings.Contains(err.Error(), test.want) {
				t.Fatalf("error = %v, want %q", err, test.want)
			}
		})
	}
}
