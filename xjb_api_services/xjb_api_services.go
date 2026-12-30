// Package xjb_api_services 是 API 能力的唯一接入入口。
// 宿主传入协议配置、鉴权配置、服务标识、已打开的数据库和扩展方法。
// 校验、迁移、通用方法装配、协议启动和停止都在这里完成。
package xjb_api_services

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/0xdevelop/xjbBox/xjb_api_services/xjb_api_async_task"
	"github.com/0xdevelop/xjbBox/xjb_api_services/xjb_api_async_task/xjb_api_async_task_model"
	"github.com/0xdevelop/xjbBox/xjb_api_services/xjb_api_auth"
	"github.com/0xdevelop/xjbBox/xjb_api_services/xjb_api_auth/xjb_api_auth_bridge"
	"github.com/0xdevelop/xjbBox/xjb_api_services/xjb_api_auth/xjb_api_auth_config"
	"github.com/0xdevelop/xjbBox/xjb_api_services/xjb_api_auth/xjb_api_auth_model"
	"github.com/0xdevelop/xjbBox/xjb_api_services/xjb_api_auth/xjb_api_auth_session"
	"github.com/0xdevelop/xjbBox/xjb_api_services/xjb_api_config"
	"github.com/0xdevelop/xjbBox/xjb_api_services/xjb_api_database"
	"github.com/0xdevelop/xjbBox/xjb_api_services/xjb_api_error_code"
	"github.com/0xdevelop/xjbBox/xjb_api_services/xjb_api_executer"
	"github.com/0xdevelop/xjbBox/xjb_api_services/xjb_api_grpc"
	"github.com/0xdevelop/xjbBox/xjb_api_services/xjb_api_grpc/xjb_api_config_grpc"
	"github.com/0xdevelop/xjbBox/xjb_api_services/xjb_api_jsonRPC"
	"github.com/0xdevelop/xjbBox/xjb_api_services/xjb_api_jsonRPC/xjb_api_config_jsonRPC"
	"github.com/0xdevelop/xjbBox/xjb_api_services/xjb_api_mcp"
	"github.com/0xdevelop/xjbBox/xjb_api_services/xjb_api_mcp/xjb_api_config_mcp"
	"github.com/0xdevelop/xjbBox/xjb_api_services/xjb_api_methods_adapter"
	"github.com/0xdevelop/xjbBox/xjb_api_services/xjb_api_user/xjb_api_user_model"
	"github.com/0xdevelop/xjbBox/xjb_api_services/xjb_api_websocket"
	"github.com/0xdevelop/xjbBox/xjb_api_services/xjb_api_websocket/api_config_websocket"

	"github.com/0xdevelop/xjbBox/xjb_log"
	"gorm.io/gorm"
)

// 宿主只引用本包时，配置、方法和身份类型从这里取。
type (
	ApiConfig             = xjb_api_config.ApiConfig
	AuthConfig            = xjb_api_auth_config.AuthConfig
	EmailConfig           = xjb_api_auth_config.EmailConfig
	VerificationConfig    = xjb_api_auth_config.VerificationConfig
	SessionConfig         = xjb_api_auth_config.SessionConfig
	BridgeConfig          = xjb_api_auth_config.BridgeConfig
	APIConfigJsonRPC      = xjb_api_config_jsonRPC.APIConfigJsonRPC
	APIConfigMCP          = xjb_api_config_mcp.APIConfigMCP
	MCPTransportType      = xjb_api_config_mcp.MCPTransportType
	APIConfigWebSocket    = api_config_websocket.APIConfigWebSocket
	APIConfigGRPC         = xjb_api_config_grpc.APIConfigGRPC
	Method                = xjb_api_methods_adapter.SupportedMethod
	Caller                = xjb_api_auth_session.AuthCaller
	RevocationStore       = xjb_api_auth_bridge.RevocationStore
	MemoryRevocationStore = xjb_api_auth_bridge.MemoryRevocationStore
)

// User 是交给宿主的业务身份。不含密码哈希和持久化字段。
type User struct {
	UserID          string
	UserName        string
	NickName        string
	BindEmail       *string
	BindPhone       *string
	EmailVerifiedAt *time.Time
	PhoneVerifiedAt *time.Time
}

const (
	AuthTypeJWT                    = xjb_api_auth_config.AuthTypeJWT
	AuthTypeBridge                 = xjb_api_auth_config.AuthTypeBridge
	EmailProviderResend            = xjb_api_auth_config.EmailProviderResend
	MCPTransportTypeStreamableHTTP = xjb_api_config_mcp.MCPTransportTypeStreamableHTTP
	AuthSourceSession              = xjb_api_auth_session.AuthSourceSession
	AuthSourceAPIKey               = xjb_api_auth_session.AuthSourceAPIKey
)

// Options 是启动 API 服务所需的全部宿主输入。
// DB 必须是宿主已经打开的主库。ExtensionMethods 为空表示没有项目扩展方法。
type XJBAPIOptions struct {
	ServerName       string
	ServerVersion    string
	API              *ApiConfig
	Auth             *AuthConfig
	DB               *gorm.DB
	ExtensionMethods func() []*Method
}

var (
	serviceMutex   sync.Mutex
	serviceRunning bool
)

// StartAPIServices 装配通用能力并启动已启用的协议。
// 任一步失败时停止已经启动的协议，并返回错误。重复启动返回错误。
func StartAPIServices(options XJBAPIOptions) error {
	serviceMutex.Lock()
	defer serviceMutex.Unlock()
	if serviceRunning {
		return errors.New("api services are already running")
	}
	if err := xjb_api_config.SetServerIdentity(options.ServerName, options.ServerVersion); err != nil {
		return err
	}
	if options.API == nil {
		return errors.New("api_cfg is not configured")
	}
	if err := options.API.Validate(); err != nil {
		return err
	}
	if err := xjb_api_auth_config.ValidateVerificationAliases(options.Auth); err != nil {
		return err
	}
	if err := xjb_api_auth_config.ValidateEmailSelection(options.Auth); err != nil {
		return err
	}
	if err := xjb_api_database.Set(options.DB); err != nil {
		return err
	}
	if err := migrateAPIModels(options.DB); err != nil {
		xjb_api_database.Clear()
		return err
	}

	xjb_api_auth_config.CurrentCfgAuth = options.Auth
	xjb_api_config.CurrentApiCfg = options.API
	xjb_api_config.CheckLocalNet()

	if err := loadMethods(options.ExtensionMethods); err != nil {
		resetRuntime()
		return err
	}
	xjb_api_executer.SetAsyncAccept(acceptAsyncTask)

	authType, authTypeErr := xjb_api_auth_config.CurrentAuthType()
	if authTypeErr != nil {
		resetRuntime()
		return authTypeErr
	}
	if authType == xjb_api_auth_config.AuthTypeBridge {
		if err := xjb_api_auth_session.InitializeBridge(); err != nil {
			resetRuntime()
			return err
		}
		if xjb_api_auth_config.RevocationEnabled() && !xjb_api_auth_bridge.RevocationConfigured() {
			xjb_log.LogWarnf("bridge 本地吊销未装配(SetupRevocation 未调用): 登出后令牌在过期前仍可用")
		}
	}

	if err := startEnabledProtocols(options.API); err != nil {
		stopEnabledProtocols()
		resetRuntime()
		return err
	}
	serviceRunning = true
	return nil
}

// StopApiServices 停止已启动的协议，并清掉本次启动写入的运行时状态。
func StopApiServices() {
	serviceMutex.Lock()
	defer serviceMutex.Unlock()
	stopEnabledProtocols()
	resetRuntime()
	serviceRunning = false
}

// AuthenticatedCaller 读取当前请求的用户和凭证来源。缺少身份时返回权限错误。
func AuthenticatedCaller(ctx context.Context) (*Caller, error) {
	return xjb_api_auth_session.AuthenticatedCaller(ctx)
}

// AuthenticatedUser 读取当前请求的用户。API key 调用时没有会话，调用方仍能拿到用户。
func AuthenticatedUser(ctx context.Context) (*User, error) {
	user, _, err := xjb_api_auth_session.AuthenticatedUser(ctx)
	if err != nil {
		return nil, err
	}
	return &User{
		UserID:          user.UserID,
		UserName:        user.UserName,
		NickName:        user.NickName,
		BindEmail:       user.BindEmail,
		BindPhone:       user.BindPhone,
		EmailVerifiedAt: user.EmailVerifiedAt,
		PhoneVerifiedAt: user.PhoneVerifiedAt,
	}, nil
}

// SetupRevocation 装配 bridge 形态的本地登出吊销存储。
func SetupRevocation(store RevocationStore) {
	xjb_api_auth_bridge.SetupRevocation(store)
}

// NewMemoryRevocationStore 返回进程内吊销存储，供单进程或测试使用。
func NewMemoryRevocationStore() *MemoryRevocationStore {
	return xjb_api_auth_bridge.NewMemoryRevocationStore()
}

func migrateAPIModels(db *gorm.DB) error {
	return db.AutoMigrate(
		&xjb_api_user_model.User{},
		&xjb_api_auth_model.AuthVerifyCode{},
		&xjb_api_auth_model.AuthSession{},
		&xjb_api_auth_model.AuthAPIKey{},
		&xjb_api_async_task_model.AsyncTask{},
		&xjb_api_async_task_model.AsyncTaskStep{},
	)
}

func loadMethods(extensionMethods func() []*Method) error {
	xjb_api_methods_adapter.SupportedMethodsSetup()
	xjb_api_auth.LoadAPIMethods()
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

func cloneExtensionMethod(method *Method) *Method {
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

func validateExtensionMethod(method *Method) error {
	if method.Public {
		return nil
	}
	if method.InputSchema == nil {
		return fmt.Errorf("protected API method requires input schema: %s", method.Name)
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

func startEnabledProtocols(apiCfg *ApiConfig) error {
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

func resetRuntime() {
	xjb_api_executer.SetAsyncAccept(nil)
	xjb_api_methods_adapter.SupportedMethodsSetup()
	xjb_api_database.Clear()
	xjb_api_auth_config.CurrentCfgAuth = nil
	xjb_api_config.CurrentApiCfg = nil
}
