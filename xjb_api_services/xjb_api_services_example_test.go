package xjb_api_services_test

import (
	"context"
	"fmt"
	"log"

	api "github.com/0xdevelop/xjbBox/xjb_api_services"
	"gorm.io/gorm"
)

// 入参就是普通结构体：参数说明、必填校验和解码都由它决定。
type getOrderInput struct {
	OrderID string `json:"order_id" jsonschema:"订单编号"`
}

type order struct {
	OrderID string `json:"order_id"`
	Owner   string `json:"owner"`
}

// 业务方法就是普通函数，可以脱离 API 单独测试。
func getOrder(ctx context.Context, input getOrderInput) (*order, error) {
	caller, err := api.Caller(ctx)
	if err != nil {
		return nil, err
	}
	if input.OrderID == "" {
		return nil, &api.XJBAPIError{Code: 20001, Message: "order not found"}
	}
	return &order{OrderID: input.OrderID, Owner: caller.UserID}, nil
}

func listProducts(context.Context, struct{}) ([]string, error) {
	return []string{"book", "pen"}, nil
}

type exportOrdersInput struct {
	Month string `json:"month,omitempty" jsonschema:"月份，如 2026-12；不填导出全部"`
}

func exportOrders(ctx context.Context, input exportOrdersInput) (map[string]string, error) {
	task := api.AsyncTask(ctx)
	if err := task.UpdateProgress(ctx, 50, "生成文件"); err != nil {
		return nil, err
	}
	return map[string]string{"file": "orders-" + input.Month + "-" + task.TaskID + ".csv"}, nil
}

func ExampleStartAPIServices() {
	var db *gorm.DB // 宿主已经打开的主库，可以用 xjb_storage 打开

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
		// 每行一个方法，函数名就是准入方式。增删方法只动这里。
		Methods: []api.XJBAPIMethod{
			api.PublicMethod("product.list", "浏览商品", listProducts),

			api.LoginMethod("order.get", "查询我的订单", getOrder),
			api.LoginMethod("order.export", "导出我的订单，用 task.get 查询结果", exportOrders).RunAsync(),

			api.APIKeyMethod("order.sync", "同步我的订单", getOrder),
		},
	})
	if err != nil {
		log.Println(err)
		return
	}
	defer api.StopAPIServices()
}

// 开发时查看有哪些方法、分别谁能调用，不需要启动服务。
func ExampleMethods() {
	methods := api.Methods(api.XJBAPIOptions{Methods: []api.XJBAPIMethod{
		api.APIKeyMethod("order.sync", "同步我的订单", getOrder),
	}})
	fmt.Print(methods)
	// Output:
	// public（无需鉴权）8 个
	//   auth.verify_code.send.email  发送邮箱验证码
	//   auth.verify_code.check.email 检查邮箱验证码
	//   auth.verify_code.send.sms    发送短信验证码
	//   auth.verify_code.check.sms   检查短信验证码
	//   auth.register                使用邮箱验证码注册账户
	//   auth.login.email             使用邮箱登录
	//   auth.login.phone             使用手机号登录
	//   auth.jwt_token.refresh       轮换 refresh token 并签发新 JWT token
	// login（登录后可用）5 个
	//   auth.logout                  撤销当前登录状态
	//   auth.api_key.issue           签发我的 API key，明文只返回一次；需要登录
	//   auth.api_key.revoke          吊销我的一把 API key，立即失效；需要登录
	//   auth.api_key.delete          删除我的一把已吊销的 API key；需要登录
	//   user.nickname.change         修改我的昵称
	// api_key（登录或 API key 可用）6 个
	//   auth.jwt_token.check         检查当前凭证，返回用户身份和凭证来源
	//   auth.api_key.list            列出我的 API key，不含明文；时间为 UTC 毫秒字符串
	//   task.get                     查询我的异步任务状态、步进和结果
	//   task.list                    列出我的异步任务，新的在前，最多 50 条
	//   task.cancel                  取消我的排队中任务；执行中的任务不能取消
	//   order.sync                   同步我的订单
}
