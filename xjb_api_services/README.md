# xjb_api_services

一套方法，四种协议。宿主注册业务方法，JSON-RPC、MCP、WebSocket、gRPC 同时可用，鉴权、异步任务和错误处理由 SDK 完成。

## 新增方法

写一个普通函数，用结构体声明入参，再按“谁能调用”选一个函数登记：

```go
type getOrderInput struct {
    OrderID string `json:"order_id" jsonschema:"订单编号"`
}

func getOrder(ctx context.Context, input getOrderInput) (*Order, error) {
    caller, err := api.Caller(ctx)
    if err != nil {
        return nil, err
    }
    return orders.Find(ctx, caller.UserID, input.OrderID)
}

api.StartAPIServices(api.XJBAPIOptions{
    // ServerName、DB、API、Auth …
    Methods: []api.XJBAPIMethod{
        api.PublicMethod("product.list", "浏览商品", listProducts),
        api.LoginMethod("order.get", "查询我的订单", getOrder),
        api.LoginMethod("order.export", "导出我的订单", exportOrders).RunAsync(),
        api.APIKeyMethod("order.sync", "同步我的订单", syncOrders),
    },
})
```

| 函数 | 匿名 | API key（第三方） | 登录（自有客户端） |
|---|---|---|---|
| `PublicMethod` | ✅ | ✅ | ✅ |
| `APIKeyMethod` | ❌ | ✅ | ✅ |
| `LoginMethod` | ❌ | ❌ | ✅ |

登记后四种协议都能调用。缺参数、多参数或类型不对时，SDK 直接返回 `10003` 和原因，不会进入函数。带 `omitempty` 的字段可选，其余必填。

| 需要 | 做法 |
|---|---|
| 查看全部方法和准入方式 | `fmt.Print(api.Methods(options))`，不用启动服务 |
| 删除或改准入方式 | 删掉那一行，或换一个函数 |
| 耗时操作放后台 | 后面接 `.RunAsync()`，函数写法不变 |
| 知道是谁在调用 | `api.Caller(ctx)`，同步和异步通用 |
| 返回业务失败 | `&api.XJBAPIError{Code: 20001, Message: "…"}`；其他 error 都按内部故障处理 |
| 上报进度 | `api.AsyncTask(ctx).UpdateProgress(ctx, 50, "…")` |
| 所有方法执行完统一做点事 | `BeforeReturn` 回调，见下 |
| 桌面界面在进程内调用 | `api.Call(ctx, "order.get", arguments)` |

### 返回之前的统一回调

审计、计费、统一改写结果这类对所有方法都要做的事，写在 `BeforeReturn` 里，内置方法和自己的方法、同步和异步都会经过：

```go
BeforeReturn: func(ctx context.Context, result api.XJBAPIMethodResult) (interface{}, error) {
    if caller, err := api.Caller(ctx); err == nil {
        audit.Record(caller.UserID, result.Method, result.Elapsed, result.Err)
    }
    return result.Value, result.Err // 返回什么，调用方就收到什么
},
```

它在鉴权通过、方法执行完之后调用，所以不用再判断权限。`auth.*` 方法的参数和结果含密码、令牌，不要整体写日志。

### 分包与数值

方法多了以后按业务分包，每个包提供自己的 `APIMethods() []api.XJBAPIMethod`，由父包用 `slices.Concat` 汇总后传给 `Methods`。

超过 2^53 的整数（如雪花 ID）请用字符串传，JSON 数字会丢精度。

可编译的完整示例见 [xjb_api_services_example_test.go](./xjb_api_services_example_test.go)。

## 开发侧与成品侧

- 成品使用者只看得到自己能调用的方法：MCP 的 `tools/list` 按来访身份过滤，匿名只有公开方法，API key 看不到仅限登录的方法。
- 方法说明和参数说明会展示给调用方，不要写内部实现。
- `Methods` 的结果含准入方式，只供开发时查看，不要做成接口返回。
- 内部错误和 panic 的原因只进服务日志。

数据库由宿主打开后传入。用 [xjb_storage](../xjb_storage) 时：

```go
storage, err := xjb_storage.New(xjb_storage.XJBStorageDBTypeMysql, storageCfg) // 或 XJBStorageDBTypeSqlite
db, err := storage.DB(ctx)                                                   // 传给 XJBAPIOptions.DB
```

退出时先 `StopAPIServices()`，再 `storage.Close()`。

API 服务只使用传给它的这个库。业务功能域需要隔离时，各自再 `xjb_storage.New` 一个实例，在业务方法里用自己的 `DB(ctx)`，连不同的库时同名表也不冲突。连同一个库的实例共用一个连接池，不会多占连接。

连接数缺省不限制。并发较高时请设置 `ConnMaxOpen`，并低于数据库自身的上限（PostgreSQL 缺省 100），否则会报 `too many clients`。

## 调用流程

```mermaid
flowchart LR
    A[JSON-RPC / MCP / WebSocket / gRPC] -->|只解析协议外壳| B[统一处理权限]
    B -->|公开方法| E[统一执行层]
    B -->|JWT| C[账户体系校验]
    B -->|API key| D[API key 体系校验]
    C --> E
    D --> E
    E --> F[内置方法 / 宿主方法]
    F --> G[BeforeReturn 回调]
    G --> H[返回结果]
```

异步方法在统一执行层先写入任务并返回 `task_id`，方法和回调在后台执行，结果用 `task.get` 查询。

四种协议的字段编排都以 MCP `2026-07-28` 的 `tools/call` 和 `CallToolResult` 为准，同一次调用返回的 `result` 逐字段相同：

```json
{"jsonrpc":"2.0","id":"1","method":"tools/call","params":{"name":"order.get","arguments":{"order_id":"o-1"}}}
```

- 业务成功和业务失败都在 `result` 里，用 `isError` 区分。失败时 `content[0].text` 是 `{"error_code":…,"error_msg":…}`。
- 协议错误只用于请求外壳不合法或服务内部故障。内部故障固定返回 `internal service error`，原因只进服务日志。
- WebSocket 同一连接上的调用并发执行，响应按完成顺序返回，用 `id` 对应请求。
- 单次请求上限 4 MiB。

## 鉴权

`auth_type` 二选一：

| 取值 | 凭证 | `Caller` 额外带的内容 |
|---|---|---|
| `jwt`（缺省） | 自有客户端用 `Authorization: Bearer <JWT>`，第三方用 `Bearer <API key>` | `User`；来源是 API key 时还有 `APIKeyID` |
| `bridge` | 外部 IdP 签发的 ES256 令牌 | `BridgeClaims` |

账户和 API key 的管理方法已经内置，宿主不用再写：

| 要做的事 | 方法 |
|---|---|
| 注册、登录、刷新、退出 | `auth.register`、`auth.login.email`、`auth.jwt_token.refresh`、`auth.logout` |
| 新增、查看、吊销、删除 API key | `auth.api_key.issue`、`.list`、`.revoke`、`.delete` |
| 查当前凭证是谁的 | `auth.jwt_token.check` |

- API key 明文只在签发时返回一次，库里只存哈希。签发、吊销、删除必须登录，key 不能管理 key。
- API key 前缀缺省 `key_`，用 `api_key_prefix` 换成产品自己的，如 `shop_`。
- `Caller(ctx).UserID` 两种形态通用。
- `bridge` 形态不提供本地账户方法，也不建对应的表。配置里的 `RevocationStore` 保存登出记录，宿主的登出方法在 IdP 登出成功后调用 `RevokeBridgeUser`。
- `jwt` 形态会在主库建 `users`、`auth_*` 表。宿主已有同名表时，给 GORM 配置表前缀。

## 异步任务

方法设 `Async: true` 后，调用立即返回 `task_id`，SDK 在后台执行。内置 `task.get`、`task.list`、`task.cancel`，只能操作自己的任务。

- `run_status`：`queued` 排队、`running` 执行中、`done` 已结束。
- `process_status`：结束前为空；`success` 成功、`failed` 业务失败、`cancelled` 已取消、`system_error` 系统故障。
- 任务记录在主库里，断线和重启都不丢。进程中断时执行到一半的任务会重跑，**`Execute` 必须幂等或自行查重**。
- 参数和结果明文入库，不要放密码、令牌。
- 需要展示业务阶段时，在方法的 `Steps` 里声明，执行中用 `BeginStep`、`ReportStatus` 上报，`task.get` 会返回完整时间线。
- 停止服务时先等 5 秒，之后通过 `ctx` 取消，未完成的任务下次启动继续。
- **多个实例共用一个库时，只能有一个实例执行任务**，其余设 `dispatch_enabled: false`。
- MySQL 需要 8.0 以上。

## 包结构

父包带子包，名字逐级展开。目录、包、文件和结构体用同一条规则：`xjb_api_auth/xjb_api_auth_config` 里是 `XJBAPIAuthConfig`、`XJBAPIAuthConfigSession`。入口包只装配直属子包，更深的层级由各父包负责。`TestPackageTreeConvention` 会检查目录、文件、包名和入口包的装配层级。

改动涉及数据库事务时，先读后写的事务统一用 `xjb_api_database.WriteTransaction`，它处理了 SQLite 锁升级失败和 MySQL 间隙锁死锁。并发测试默认只跑 SQLite，设 `XJB_API_TEST_MYSQL_DSN` 指向一个空库后会加跑 MySQL。

`TestCallCube` 用“调用方 × 并发调用 × 轮次”的立方体检查身份、参数、响应、写入和任务不串、不丢、不重。缺省边长 8；改动并发、鉴权或任务相关代码后，用下面的命令跑满一百万次，`GOMAXPROCS` 可以限制占用：

```bash
GOMAXPROCS=5 XJB_API_TEST_CUBE=100 go test ./xjb_api_services -run TestCallCube -v -timeout 30m
```

内置方法和宿主方法是同一个类型、走同一次注册。新增业务不需要改这里的任何包。gRPC 生成文件只能用 `xjb_api_grpc/gen_proto.sh` 生成，手改会让引用方启动即崩溃。

## 平台

Windows、macOS、Linux 的 amd64 和 arm64 都能编译。`need_encryption` 依赖 C 静态库，需要 CGO，且不支持 Windows arm64；不满足时启动会报错。使用 SQLite 也需要 CGO。
