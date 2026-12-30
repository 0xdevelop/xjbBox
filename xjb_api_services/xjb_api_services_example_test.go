package xjb_api_services_test

import (
	"context"

	api "github.com/0xdevelop/xjbBox/xjb_api_services"
	"gorm.io/gorm"
)

// 宿主只引用入口包：传配置、已打开的主库和自己的方法。
func ExampleStartAPIServices() {
	var db *gorm.DB // 宿主已经打开的 MySQL、PostgreSQL 或 SQLite

	objectSchema := func(properties map[string]interface{}) map[string]interface{} {
		return map[string]interface{}{"type": "object", "properties": properties}
	}
	err := api.StartAPIServices(api.XJBAPIOptions{
		ServerName:    "order-service",
		ServerVersion: "v1.0.0",
		DB:            db,
		API: &api.XJBAPIConfig{
			APICfgJsonRPC: &api.XJBAPIConfigJsonRPC{Enabled: true, BindAddress: "127.0.0.1", Port: 9001},
			APICfgMCP:     &api.XJBAPIConfigMCP{Enabled: true, BindAddress: "127.0.0.1", Port: 9002},
		},
		Auth: &api.XJBAPIAuthConfig{Session: &api.XJBAPIAuthConfigSession{
			JWTSigningSecret: "从密钥管理读取，至少 32 字节", Issuer: "order-service", Audience: "order-client",
			AccessTokenTTLSeconds: 900, RefreshTokenTTLSeconds: 2592000,
		}},
		ExtensionMethods: func() []*api.XJBAPIMethod {
			return []*api.XJBAPIMethod{
				{
					Name:        "order.get",
					Description: "查询我的订单",
					// 缺省只接受登录 session；打开后第三方也能用 API key 调用。
					APIKeyAllowed: true,
					InputSchema:   objectSchema(map[string]interface{}{"order_id": map[string]interface{}{"type": "string"}}),
					Execute: func(ctx context.Context, input interface{}) (interface{}, error) {
						ownerID, err := api.AuthenticatedOwnerID(ctx)
						if err != nil {
							return nil, err
						}
						orderID, _ := input.(map[string]interface{})["order_id"].(string)
						if orderID == "" {
							return nil, &api.XJBAPIError{Code: 20001, Message: "order_id is required"}
						}
						return map[string]interface{}{"order_id": orderID, "owner": ownerID}, nil
					},
				},
				{
					Name:        "order.export",
					Description: "导出我的订单，立即返回 task_id，用 task.get 查询结果",
					Async:       true,
					InputSchema: objectSchema(map[string]interface{}{}),
					Execute: func(ctx context.Context, _ interface{}) (interface{}, error) {
						task, _ := api.AsyncTaskInfoFromContext(ctx)
						if err := api.UpdateAsyncTaskProgress(ctx, 50, "生成文件"); err != nil {
							return nil, err
						}
						return map[string]interface{}{"file": "orders-" + task.TaskID + ".csv"}, nil
					},
				},
			}
		},
	})
	if err != nil {
		return
	}
	defer api.StopApiServices()
}
