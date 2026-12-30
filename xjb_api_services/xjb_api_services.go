// Package xjb_api_services 是 API 能力的唯一接入入口。
// 一次调用依次经过：协议适配 → 统一执行入口 → 鉴权 → 同步执行或异步受理。
// 四种协议的字段编排都以 MCP tools/call 和 CallToolResult 为准。
// 宿主只引用本包：传入配置、已打开的数据库和自己的方法，不需要改动下面的子包。
package xjb_api_services

import (
	"context"
	"errors"
	"fmt"
	"sync"

	"github.com/0xdevelop/xjbBox/xjb_api_services/xjb_api_async_task"
	"github.com/0xdevelop/xjbBox/xjb_api_services/xjb_api_auth"
	"github.com/0xdevelop/xjbBox/xjb_api_services/xjb_api_config"
	"github.com/0xdevelop/xjbBox/xjb_api_services/xjb_api_database"
	"github.com/0xdevelop/xjbBox/xjb_api_services/xjb_api_error_code"
	"github.com/0xdevelop/xjbBox/xjb_api_services/xjb_api_executer"
	"github.com/0xdevelop/xjbBox/xjb_api_services/xjb_api_grpc"
	"github.com/0xdevelop/xjbBox/xjb_api_services/xjb_api_jsonRPC"
	"github.com/0xdevelop/xjbBox/xjb_api_services/xjb_api_mcp"
	"github.com/0xdevelop/xjbBox/xjb_api_services/xjb_api_methods_adapter"
	"github.com/0xdevelop/xjbBox/xjb_api_services/xjb_api_websocket"
	"gorm.io/gorm"
)

// 协议配置。
type (
	XJBAPIConfig                 = xjb_api_config.XJBAPIConfig
	XJBAPIConfigJsonRPC          = xjb_api_config.XJBAPIConfigJsonRPC
	XJBAPIConfigMCP              = xjb_api_config.XJBAPIConfigMCP
	XJBAPIConfigMCPTransportType = xjb_api_config.XJBAPIConfigMCPTransportType
	XJBAPIConfigWebSocket        = xjb_api_config.XJBAPIConfigWebSocket
	XJBAPIConfigGRPC             = xjb_api_config.XJBAPIConfigGRPC
)

// 鉴权配置与身份。
type (
	XJBAPIAuthConfig                      = xjb_api_auth.XJBAPIAuthConfig
	XJBAPIAuthConfigEmail                 = xjb_api_auth.XJBAPIAuthConfigEmail
	XJBAPIAuthConfigVerification          = xjb_api_auth.XJBAPIAuthConfigVerification
	XJBAPIAuthConfigSession               = xjb_api_auth.XJBAPIAuthConfigSession
	XJBAPIAuthConfigBridge                = xjb_api_auth.XJBAPIAuthConfigBridge
	XJBAPIAuthUser                        = xjb_api_auth.XJBAPIAuthUser
	XJBAPIAuthCaller                      = xjb_api_auth.XJBAPIAuthCaller
	XJBAPIAuthBridgeClaims                = xjb_api_auth.XJBAPIAuthBridgeClaims
	XJBAPIAuthBridgeRevocationStore       = xjb_api_auth.XJBAPIAuthBridgeRevocationStore
	XJBAPIAuthBridgeRevocationStoreMemory = xjb_api_auth.XJBAPIAuthBridgeRevocationStoreMemory
)

// 方法、业务错误与异步任务。
type (
	XJBAPIMethod = xjb_api_methods_adapter.XJBAPIMethod
	// XJBAPIError 是业务失败。Execute 返回它时，调用方收到 isError=true 和其中的错误码；
	// 返回其他 error 一律按内部错误处理，原因只进服务日志。
	XJBAPIError             = xjb_api_error_code.XJBAPIError
	XJBAPIAsyncTaskConfig   = xjb_api_async_task.XJBAPIAsyncTaskConfig
	XJBAPIAsyncTaskInfo     = xjb_api_async_task.XJBAPIAsyncTaskInfo
	XJBAPIAsyncTaskStepSpec = xjb_api_async_task.XJBAPIAsyncTaskStepSpec
)

const (
	AuthTypeJWT                    = xjb_api_auth.AuthTypeJWT
	AuthTypeBridge                 = xjb_api_auth.AuthTypeBridge
	EmailProviderResend            = xjb_api_auth.EmailProviderResend
	AuthSourceSession              = xjb_api_auth.AuthSourceSession
	AuthSourceAPIKey               = xjb_api_auth.AuthSourceAPIKey
	MCPTransportTypeStreamableHTTP = xjb_api_config.MCPTransportTypeStreamableHTTP
)

// 通用业务错误，宿主方法可以直接返回。
var (
	ErrMethodNotSupported = xjb_api_error_code.ErrMethodNotSupported
	ErrInvalidArguments   = xjb_api_error_code.ErrInvalidArguments
	ErrPermissionDenied   = xjb_api_error_code.ErrPermissionDenied
)

// XJBAPIOptions 是启动 API 服务所需的全部宿主输入。
// DB 必须是宿主已经打开的主库，由宿主负责关闭。ExtensionMethods 为空表示没有项目扩展方法。
// AsyncTask 为空使用缺省调度。
type XJBAPIOptions struct {
	ServerName       string
	ServerVersion    string
	API              *XJBAPIConfig
	Auth             *XJBAPIAuthConfig
	AsyncTask        *XJBAPIAsyncTaskConfig
	DB               *gorm.DB
	ExtensionMethods func() []*XJBAPIMethod
}

var (
	serviceMutex   sync.Mutex
	serviceRunning bool
	stopDispatcher func()
)

// StartAPIServices 装配通用能力，启动已启用的协议和异步任务调度。
// 任一步失败时停止已经启动的部分并返回错误。重复启动返回错误。
func StartAPIServices(options XJBAPIOptions) error {
	serviceMutex.Lock()
	defer serviceMutex.Unlock()
	if serviceRunning {
		return errors.New("api services are already running")
	}
	if err := start(options); err != nil {
		stop()
		return err
	}
	serviceRunning = true
	return nil
}

func start(options XJBAPIOptions) error {
	if err := xjb_api_config.SetServerIdentity(options.ServerName, options.ServerVersion); err != nil {
		return err
	}
	if err := options.API.Validate(); err != nil {
		return err
	}
	if err := xjb_api_auth.Setup(options.Auth); err != nil {
		return err
	}
	if err := xjb_api_async_task.Setup(options.AsyncTask); err != nil {
		return err
	}
	if err := xjb_api_database.Set(options.DB); err != nil {
		return err
	}
	if err := options.DB.AutoMigrate(append(xjb_api_auth.Models(), xjb_api_async_task.Models()...)...); err != nil {
		return err
	}
	if err := loadMethods(options.ExtensionMethods); err != nil {
		return err
	}
	xjb_api_config.CurrentApiCfg = options.API
	xjb_api_executer.SetAsyncAccept(acceptAsyncTask)
	if err := startEnabledProtocols(options.API); err != nil {
		return err
	}
	stopDispatcher = xjb_api_async_task.StartDispatcher(xjb_api_auth.Maintain)
	return nil
}

// StopApiServices 先停协议不再接新调用，再等在途异步任务收尾，最后清掉运行时状态。
// 未能在宽限期内结束的异步任务保持未完成，下次启动时恢复重跑。
func StopApiServices() {
	serviceMutex.Lock()
	defer serviceMutex.Unlock()
	stop()
	serviceRunning = false
}

func stop() {
	stopEnabledProtocols()
	if stopDispatcher != nil {
		stopDispatcher()
		stopDispatcher = nil
	}
	xjb_api_executer.SetAsyncAccept(nil)
	xjb_api_methods_adapter.SupportedMethodsSetup()
	xjb_api_database.Clear()
	xjb_api_async_task.Reset()
	xjb_api_auth.Reset()
	xjb_api_config.CurrentApiCfg = nil
}

// AuthenticatedOwnerID 返回当前调用方的用户标识，jwt 和 bridge 形态通用。
func AuthenticatedOwnerID(ctx context.Context) (string, error) {
	return xjb_api_auth.AuthenticatedOwnerID(ctx)
}

// AuthenticatedCaller 读取当前请求的用户和凭证来源（登录 session 或 API key）。缺少身份时返回权限错误。
func AuthenticatedCaller(ctx context.Context) (*XJBAPIAuthCaller, error) {
	return xjb_api_auth.AuthenticatedCaller(ctx)
}

// AuthenticatedUser 读取当前请求的本地用户。bridge 形态没有本地用户，用 AuthenticatedBridgeClaims。
func AuthenticatedUser(ctx context.Context) (*XJBAPIAuthUser, error) {
	return xjb_api_auth.AuthenticatedUser(ctx)
}

// AuthenticatedBridgeClaims 读取 bridge 形态下已验签的外部令牌身份。
func AuthenticatedBridgeClaims(ctx context.Context) (*XJBAPIAuthBridgeClaims, error) {
	return xjb_api_auth.AuthenticatedBridgeClaims(ctx)
}

// SetupRevocation 装配 bridge 形态的本地登出吊销存储，在 StartAPIServices 之前调用。
func SetupRevocation(store XJBAPIAuthBridgeRevocationStore) {
	xjb_api_auth.SetupRevocation(store)
}

// NewMemoryRevocationStore 返回进程内吊销存储，供单进程或测试使用。
func NewMemoryRevocationStore() *XJBAPIAuthBridgeRevocationStoreMemory {
	return xjb_api_auth.NewMemoryRevocationStore()
}

// RevokeBridgeUser 让该用户此前的外部令牌在本服务失效，由宿主的登出方法在 IdP 登出成功后调用。
func RevokeBridgeUser(ctx context.Context, userID string) error {
	return xjb_api_auth.RevokeBridgeUser(ctx, userID)
}

// AsyncTaskInfoFromContext 供异步 Execute 读取任务编号、属主和执行轮次。
// 异步执行时没有在线登录身份，属主从这里取。
func AsyncTaskInfoFromContext(ctx context.Context) (*XJBAPIAsyncTaskInfo, bool) {
	return xjb_api_async_task.InfoFromContext(ctx)
}

// UpdateAsyncTaskProgress 供异步 Execute 上报 0 到 100 的进度。
func UpdateAsyncTaskProgress(ctx context.Context, progress float64, message string) error {
	return xjb_api_async_task.UpdateProgress(ctx, progress, message)
}

// RegisterAsyncTaskSteps 注册异步方法的业务阶段，之后 Execute 才能用下面两个函数上报。
func RegisterAsyncTaskSteps(method string, specs ...XJBAPIAsyncTaskStepSpec) error {
	return xjb_api_async_task.RegisterBusinessSteps(method, specs...)
}

// BeginAsyncTaskStep 开启一个已注册的业务阶段。
func BeginAsyncTaskStep(ctx context.Context, step string, message string) error {
	return xjb_api_async_task.BeginStep(ctx, step, message)
}

// ReportAsyncTaskStepStatus 向当前业务阶段追加一个已注册的业务状态。
func ReportAsyncTaskStepStatus(ctx context.Context, businessStatus string, message string) error {
	return xjb_api_async_task.ReportStepBusinessStatus(ctx, businessStatus, message)
}

func loadMethods(extensionMethods func() []*XJBAPIMethod) error {
	xjb_api_methods_adapter.SupportedMethodsSetup()
	xjb_api_auth.LoadAPIMethods()
	xjb_api_async_task.LoadAPIMethods()
	if extensionMethods == nil {
		return nil
	}
	for _, method := range extensionMethods() {
		if method == nil || method.Name == "" || method.Execute == nil {
			return errors.New("extension API method requires name and execute function")
		}
		if _, exists := xjb_api_methods_adapter.Method(method.Name); exists {
			return fmt.Errorf("duplicate API method: %s", method.Name)
		}
		if err := validateExtensionMethod(method); err != nil {
			return err
		}
		xjb_api_methods_adapter.AddMethod(cloneExtensionMethod(method))
	}
	return nil
}

func cloneExtensionMethod(method *XJBAPIMethod) *XJBAPIMethod {
	copied := *method
	copied.InputSchema = cloneSchemaMap(method.InputSchema)
	return &copied
}

func cloneSchemaMap(schema map[string]interface{}) map[string]interface{} {
	if schema == nil {
		return nil
	}
	copied := make(map[string]interface{}, len(schema))
	for key, value := range schema {
		copied[key] = cloneSchemaValue(value)
	}
	return copied
}

func cloneSchemaValue(value interface{}) interface{} {
	switch typed := value.(type) {
	case map[string]interface{}:
		return cloneSchemaMap(typed)
	case []interface{}:
		items := make([]interface{}, len(typed))
		for index, item := range typed {
			items[index] = cloneSchemaValue(item)
		}
		return items
	case []string:
		items := make([]string, len(typed))
		copy(items, typed)
		return items
	default:
		return value
	}
}

// validateExtensionMethod 在启动期拒绝无法注册的方法。
// MCP 官方 SDK 遇到缺失或非 object 的 schema 会 panic，所以公开方法同样要校验。
func validateExtensionMethod(method *XJBAPIMethod) error {
	if method.InputSchema == nil {
		return fmt.Errorf("API method requires input schema: %s", method.Name)
	}
	if schemaType, _ := method.InputSchema["type"].(string); schemaType != "object" {
		return fmt.Errorf("API method input schema type must be object: %s", method.Name)
	}
	if method.Public {
		return nil
	}
	properties, ok := method.InputSchema["properties"].(map[string]interface{})
	if !ok {
		return fmt.Errorf("protected API method input schema missing properties object: %s", method.Name)
	}
	if _, exists := properties[xjb_api_methods_adapter.GateTokenArgument]; exists {
		return fmt.Errorf("jwt_token schema is gate-injected, business registration must not declare it: %s", method.Name)
	}
	if rawRequired, exists := method.InputSchema["required"]; exists {
		if _, typedOK := rawRequired.([]string); !typedOK {
			return fmt.Errorf("protected API method input schema malformed required list: %s", method.Name)
		}
	}
	return nil
}

func acceptAsyncTask(ctx context.Context, userID *string, methodName string, arguments map[string]interface{}) (interface{}, error) {
	db, err := xjb_api_database.GormDB(ctx)
	if err != nil {
		return nil, err
	}
	accepted, acceptErr := xjb_api_async_task.Accept(db, userID, methodName, arguments)
	if errors.Is(acceptErr, xjb_api_async_task.ErrInvalidArguments) {
		return nil, xjb_api_error_code.ErrInvalidArguments
	}
	return accepted, acceptErr
}

func startEnabledProtocols(apiCfg *XJBAPIConfig) error {
	if apiCfg.APICfgJsonRPC != nil && apiCfg.APICfgJsonRPC.Enabled {
		if err := xjb_api_jsonRPC.StartAPIServiceWithJsonRPC(apiCfg.APICfgJsonRPC); err != nil {
			return err
		}
	}
	if apiCfg.APICfgMCP != nil && apiCfg.APICfgMCP.Enabled {
		if err := xjb_api_mcp.StartAPIServiceWithMCP(apiCfg.APICfgMCP); err != nil {
			return err
		}
	}
	if apiCfg.APICfgWebSocket != nil && apiCfg.APICfgWebSocket.Enabled {
		if err := xjb_api_websocket.StartAPIServiceWithWebSocket(apiCfg.APICfgWebSocket); err != nil {
			return err
		}
	}
	if apiCfg.APICfgGRPC != nil && apiCfg.APICfgGRPC.Enabled {
		if err := xjb_api_grpc.StartAPIServiceWithGRPC(apiCfg.APICfgGRPC); err != nil {
			return err
		}
	}
	return nil
}

func stopEnabledProtocols() {
	xjb_api_grpc.StopApiServiceWithGRPC()
	xjb_api_websocket.StopApiServiceWithWebSocket()
	xjb_api_mcp.StopApiServiceWithMCP()
	xjb_api_jsonRPC.StopApiServiceWithJsonRPC()
}
