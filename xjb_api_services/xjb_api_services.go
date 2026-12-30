// Package xjb_api_services 是 API 能力的唯一接入入口。
// 一次调用依次经过：协议适配 → 统一执行入口 → 鉴权 → 同步执行或异步受理。
// 四种协议的字段编排都以 MCP tools/call 和 CallToolResult 为准。
// 宿主只引用本包：传入配置、已打开的数据库和自己的方法，不需要改动下面的子包。
package xjb_api_services

import (
	"context"
	"errors"
	"maps"
	"slices"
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
	"github.com/0xdevelop/xjbBox/xjb_api_services/xjb_api_method"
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
	XJBAPIMethod       = xjb_api_method.XJBAPIMethod
	XJBAPIMethodStep   = xjb_api_method.XJBAPIMethodStep
	XJBAPIMethods      = xjb_api_method.XJBAPIMethods
	XJBAPIMethodResult = xjb_api_method.XJBAPIMethodResult
	// XJBAPIError 是业务失败。Execute 返回它时，调用方收到 isError=true 和其中的错误码；
	// 返回其他 error 一律按内部错误处理，原因只进服务日志。
	XJBAPIError           = xjb_api_error_code.XJBAPIError
	XJBAPIAsyncTaskConfig = xjb_api_async_task.XJBAPIAsyncTaskConfig
	XJBAPIAsyncTaskHandle = xjb_api_async_task.XJBAPIAsyncTaskHandle
)

const (
	AuthTypeJWT                    = xjb_api_auth.AuthTypeJWT
	AuthTypeBridge                 = xjb_api_auth.AuthTypeBridge
	EmailProviderResend            = xjb_api_auth.EmailProviderResend
	AuthSourceSession              = xjb_api_auth.AuthSourceSession
	AuthSourceAPIKey               = xjb_api_auth.AuthSourceAPIKey
	AuthSourceBridge               = xjb_api_auth.AuthSourceBridge
	AuthSourceAsyncTask            = xjb_api_auth.AuthSourceAsyncTask
	XJBAPIMethodAccessLogin        = xjb_api_method.XJBAPIMethodAccessLogin
	XJBAPIMethodAccessAPIKey       = xjb_api_method.XJBAPIMethodAccessAPIKey
	XJBAPIMethodAccessPublic       = xjb_api_method.XJBAPIMethodAccessPublic
	MCPTransportTypeStreamableHTTP = xjb_api_config.MCPTransportTypeStreamableHTTP
)

// 通用业务错误，宿主方法可以直接返回。
var (
	ErrMethodNotSupported = xjb_api_error_code.ErrMethodNotSupported
	ErrInvalidArguments   = xjb_api_error_code.ErrInvalidArguments
	ErrPermissionDenied   = xjb_api_error_code.ErrPermissionDenied
)

// XJBAPIOptions 是启动 API 服务所需的全部宿主输入。
// DB 必须是宿主已经打开的主库，由宿主负责关闭。Methods 是宿主自己的方法，用 PublicMethod、LoginMethod、APIKeyMethod 定义，与内置方法重名会启动失败。
// AsyncTask 为空使用缺省调度。
type XJBAPIOptions struct {
	ServerName    string
	ServerVersion string
	API           *XJBAPIConfig
	Auth          *XJBAPIAuthConfig
	AsyncTask     *XJBAPIAsyncTaskConfig
	DB            *gorm.DB
	Methods       []XJBAPIMethod

	// BeforeReturn 是宿主的统一扩展点，可以不设。每个方法（含内置）通过鉴权并执行完之后、结果返回之前调用，
	// 异步方法在后台执行完、结果入库之前调用。它的返回值就是最终结果，不改结果就原样返回 result.Value 和 result.Err。
	// 鉴权没通过的调用和 panic 不会到这里。会被并发调用。
	BeforeReturn func(ctx context.Context, result XJBAPIMethodResult) (interface{}, error)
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
	if options.API.NeedEncryption && !xjb_api_executer.CipherAvailable {
		return errors.New("api_cfg.need_encryption requires a cgo build on a supported platform")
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
	if err := options.DB.AutoMigrate(append(xjb_api_auth.Models(options.Auth), xjb_api_async_task.Models()...)...); err != nil {
		return err
	}
	if err := xjb_api_method.Register(xjb_api_method.WithBeforeReturn(Methods(options), options.BeforeReturn)...); err != nil {
		return err
	}
	xjb_api_config.CurrentApiCfg = options.API
	if err := startEnabledProtocols(options.API); err != nil {
		return err
	}
	stopDispatcher = xjb_api_async_task.StartDispatcher(xjb_api_auth.Maintain)
	return nil
}

// StopAPIServices 先停协议不再接新调用，再等在途异步任务收尾，最后清掉运行时状态。
// 未能在宽限期内结束的异步任务保持未完成，下次启动时恢复重跑。
func StopAPIServices() {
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
	xjb_api_method.Reset()
	xjb_api_database.Clear()
	xjb_api_async_task.Reset()
	xjb_api_auth.Reset()
	xjb_api_config.CurrentApiCfg = nil
}

// PublicMethod 定义无需鉴权的方法。
//
// 三个构造函数只有准入方式不同，入参结构体决定参数说明，调用前自动校验和解码：
//
//	type getOrderInput struct {
//		OrderID string `json:"order_id" jsonschema:"订单编号"`
//		Detail  bool   `json:"detail,omitempty" jsonschema:"是否带明细"`
//	}
//
// 带 omitempty 的参数可选，其余必填，未声明的参数会被拒绝。耗时操作在后面接 .RunAsync()。
func PublicMethod[In, Out any](name string, description string, execute func(ctx context.Context, input In) (Out, error)) XJBAPIMethod {
	return xjb_api_method.New(xjb_api_method.XJBAPIMethodAccessPublic, name, description, execute)
}

// LoginMethod 定义登录后才能调用的方法，第三方的 API key 不能调用。
func LoginMethod[In, Out any](name string, description string, execute func(ctx context.Context, input In) (Out, error)) XJBAPIMethod {
	return xjb_api_method.New(xjb_api_method.XJBAPIMethodAccessLogin, name, description, execute)
}

// APIKeyMethod 定义登录用户和持有 API key 的第三方都能调用的方法。
func APIKeyMethod[In, Out any](name string, description string, execute func(ctx context.Context, input In) (Out, error)) XJBAPIMethod {
	return xjb_api_method.New(xjb_api_method.XJBAPIMethodAccessAPIKey, name, description, execute)
}

// Methods 返回这份配置会提供的全部方法，内置的在前，不需要启动服务。
// 直接打印就是按准入方式分组的清单。只供开发时查看和生成文档，不要经接口返回给调用方。
func Methods(options XJBAPIOptions) XJBAPIMethods {
	return slices.Concat(xjb_api_auth.APIMethods(options.Auth), xjb_api_async_task.APIMethods(), options.Methods)
}

// CommonErrors 返回 SDK 会使用的全部业务错误，供生成文档。宿主自己的错误码请从 20000 开始。
func CommonErrors() []*XJBAPIError {
	return []*XJBAPIError{
		xjb_api_error_code.ErrMethodNotFound,
		xjb_api_error_code.ErrMethodNotSupported,
		xjb_api_error_code.ErrInvalidArguments,
		xjb_api_error_code.ErrPermissionDenied,
		xjb_api_error_code.ErrVerifyCodeDeliveryFailed,
	}
}

// Call 在进程内调用方法，供桌面界面等同进程使用，鉴权和执行与走协议时完全相同。
// 受保护的方法把凭证放在 arguments["jwt_token"]。
func Call(ctx context.Context, name string, arguments map[string]interface{}) (interface{}, error) {
	arguments = maps.Clone(arguments)
	if arguments == nil {
		arguments = map[string]interface{}{}
	}
	return xjb_api_executer.Call(ctx, name, arguments)
}

// Caller 返回当前调用方，同步和异步方法里用法相同。没有身份时返回权限错误，可以原样返回给调用方。
func Caller(ctx context.Context) (*XJBAPIAuthCaller, error) {
	return xjb_api_auth.Caller(ctx)
}

// AsyncTask 返回正在执行的异步任务，用它上报进度和阶段。同步方法里返回 nil。
func AsyncTask(ctx context.Context) *XJBAPIAsyncTaskHandle {
	return xjb_api_async_task.Current(ctx)
}

// NewMemoryRevocationStore 返回进程内的登出记录存储，供单进程部署和测试使用。
func NewMemoryRevocationStore() *XJBAPIAuthBridgeRevocationStoreMemory {
	return xjb_api_auth.NewMemoryRevocationStore()
}

// RevokeBridgeUser 让该用户此前的外部令牌在本服务失效，由宿主的登出方法在 IdP 登出成功后调用。
func RevokeBridgeUser(ctx context.Context, userID string) error {
	return xjb_api_auth.RevokeBridgeUser(ctx, userID)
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
	xjb_api_grpc.StopAPIServiceWithGRPC()
	xjb_api_websocket.StopAPIServiceWithWebSocket()
	xjb_api_mcp.StopAPIServiceWithMCP()
	xjb_api_jsonRPC.StopAPIServiceWithJsonRPC()
}
