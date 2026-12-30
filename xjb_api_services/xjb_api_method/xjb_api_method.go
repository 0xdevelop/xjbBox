// Package xjb_api_method 定义 API 方法和方法目录。
// 内置方法和宿主方法是同一个类型、走同一次注册；目录是方法描述、入参和执行函数的唯一来源。
package xjb_api_method

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"sync"
)

// GateTokenArgument 是鉴权保留的入参名，执行前会被移除，受保护的方法不能占用。
const GateTokenArgument = "jwt_token"

const maxStepStatuses = 32

var stepNamePattern = regexp.MustCompile(`^[a-z][a-z0-9_]{0,63}$`)

// XJBAPIMethodAccess 决定谁可以调用一个方法。
type XJBAPIMethodAccess int

const (
	XJBAPIMethodAccessLogin  XJBAPIMethodAccess = iota // 登录后可用（缺省）。第三方的 API key 不能调用
	XJBAPIMethodAccessAPIKey                           // 登录或 API key 都可用
	XJBAPIMethodAccessPublic                           // 无需鉴权
)

func (access XJBAPIMethodAccess) String() string {
	switch access {
	case XJBAPIMethodAccessLogin:
		return "login"
	case XJBAPIMethodAccessAPIKey:
		return "api_key"
	case XJBAPIMethodAccessPublic:
		return "public"
	default:
		return "unknown"
	}
}

// XJBAPIMethod 是一个可以经任意协议调用的方法，通常用 New 生成。
type XJBAPIMethod struct {
	Name        string
	Description string // 会经 MCP 展示给调用方，不要写内部实现
	Access      XJBAPIMethodAccess
	Async       bool               // 立即返回 task_id，由后台执行
	Steps       []XJBAPIMethodStep // 异步方法可以上报的业务阶段，不需要就留空

	// InputSchema 和 Execute 由 New 填写。需要自定义 schema 时才直接赋值，此时入参由 Execute 自行校验。
	InputSchema map[string]interface{}
	Execute     func(ctx context.Context, arguments map[string]interface{}) (interface{}, error)

	invalid error
}

// RunAsync 返回改为后台执行的方法，可以同时声明要上报的业务阶段。
func (method XJBAPIMethod) RunAsync(steps ...XJBAPIMethodStep) XJBAPIMethod {
	method.Async = true
	method.Steps = steps
	return method
}

// XJBAPIMethodStep 是异步方法的一个业务阶段，Statuses 是该阶段允许上报的业务状态。
type XJBAPIMethodStep struct {
	Name     string
	Statuses []string
}

// Step 按名字取出声明过的业务阶段。
func (method *XJBAPIMethod) Step(name string) (XJBAPIMethodStep, bool) {
	index := slices.IndexFunc(method.Steps, func(step XJBAPIMethodStep) bool { return step.Name == name })
	if index < 0 {
		return XJBAPIMethodStep{}, false
	}
	return method.Steps[index], true
}

func (method *XJBAPIMethod) validate() error {
	switch {
	case method.Name == "":
		return errors.New("name is required")
	case method.invalid != nil:
		return method.invalid
	case method.Access < XJBAPIMethodAccessLogin || method.Access > XJBAPIMethodAccessPublic:
		return fmt.Errorf("invalid access %d", int(method.Access))
	case method.Execute == nil:
		return errors.New("execute function is required")
	case method.InputSchema["type"] != "object":
		// MCP 官方 SDK 遇到缺失或非 object 的 schema 会 panic，必须在启动期拦住。
		return errors.New("input schema with type object is required")
	case len(method.Steps) > 0 && !method.Async:
		return errors.New("steps are only available to async methods")
	}
	if properties, ok := method.InputSchema["properties"].(map[string]interface{}); ok && method.Access != XJBAPIMethodAccessPublic {
		if _, exists := properties[GateTokenArgument]; exists {
			return fmt.Errorf("argument %s is reserved for authentication", GateTokenArgument)
		}
	}
	for index, step := range method.Steps {
		if !stepNamePattern.MatchString(step.Name) ||
			slices.ContainsFunc(method.Steps[:index], func(earlier XJBAPIMethodStep) bool { return earlier.Name == step.Name }) {
			return fmt.Errorf("invalid or duplicate step %q", step.Name)
		}
		if len(step.Statuses) > maxStepStatuses {
			return fmt.Errorf("step %s has more than %d statuses", step.Name, maxStepStatuses)
		}
		for position, status := range step.Statuses {
			if !stepNamePattern.MatchString(status) || slices.Contains(step.Statuses[:position], status) {
				return fmt.Errorf("step %s has invalid or duplicate status %q", step.Name, status)
			}
		}
	}
	return nil
}

// 停止服务会清空目录，此时可能仍有请求在读，读写都要持锁。
var (
	methodsMutex sync.RWMutex
	methods      []*XJBAPIMethod
	methodByName = map[string]*XJBAPIMethod{}
)

// Register 按顺序登记方法。遇到不合法或重名的方法返回错误，错误里带方法名。
func Register(added ...XJBAPIMethod) error {
	methodsMutex.Lock()
	defer methodsMutex.Unlock()
	for _, method := range added {
		if err := method.validate(); err != nil {
			return fmt.Errorf("API method %q: %w", method.Name, err)
		}
		if _, exists := methodByName[method.Name]; exists {
			return fmt.Errorf("API method %q: already registered", method.Name)
		}
		methods = append(methods, &method)
		methodByName[method.Name] = &method
	}
	return nil
}

// Reset 清空方法目录。
func Reset() {
	methodsMutex.Lock()
	defer methodsMutex.Unlock()
	methods = nil
	methodByName = map[string]*XJBAPIMethod{}
}

// Methods 按登记顺序返回全部方法。
func Methods() []*XJBAPIMethod {
	methodsMutex.RLock()
	defer methodsMutex.RUnlock()
	return slices.Clone(methods)
}

// Method 按名字取方法。
func Method(name string) (*XJBAPIMethod, bool) {
	methodsMutex.RLock()
	defer methodsMutex.RUnlock()
	method, ok := methodByName[name]
	return method, ok
}
