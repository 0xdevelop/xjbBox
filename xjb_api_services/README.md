# xjb_api_services

一套方法，四种协议。宿主注册业务方法，JSON-RPC、MCP、WebSocket、gRPC 同时可用，鉴权、异步任务和错误处理由 SDK 完成。

可编译的完整示例见 [xjb_api_services_example_test.go](./xjb_api_services_example_test.go)。

数据库由宿主打开后传入。用 [xjb_storage](../xjb_storage) 时：

```go
storage, err := xjb_storage.New(xjb_storage.XJBStorageDBTypeMysql, storageCfg) // 或 XJBStorageDBTypeSqlite
db, err := storage.DB(ctx)                                                   // 传给 XJBAPIOptions.DB
```

退出时先 `StopApiServices()`，再 `storage.Close()`。

## 调用流程

```mermaid
flowchart LR
    A[JSON-RPC / MCP / WebSocket / gRPC] -->|只解析协议外壳| B[APIExecuter]
    B --> C{Public?}
    C -- 否 --> D[鉴权：JWT 或 API key]
    C -- 是 --> E{Async?}
    D --> E
    E -- 否 --> F[执行并返回结果]
    E -- 是 --> G[写入任务，返回 task_id]
    G --> H[后台执行，task.get 查询]
```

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

| 取值 | 凭证 | 读取身份 |
|---|---|---|
| `jwt`（缺省） | `Authorization: Bearer <JWT>` 给自有客户端；`Bearer key_…` 给第三方，只能调用 `APIKeyAllowed: true` 的方法 | `AuthenticatedUser` |
| `bridge` | 外部 IdP 签发的 ES256 令牌 | `AuthenticatedBridgeClaims` |

- `AuthenticatedOwnerID` 两种形态通用。
- 方法缺省受保护，`Public: true` 才跳过鉴权。
- `bridge` 形态不注册本地注册、登录和 API key 方法，也不建对应的表。宿主的登出方法在 IdP 登出成功后调用 `RevokeBridgeUser`，启动前用 `SetupRevocation` 装配存储。
- `jwt` 形态会在主库建 `users`、`auth_*` 表。宿主已有同名表时，给 GORM 配置表前缀。

## 异步任务

方法设 `Async: true` 后，调用立即返回 `task_id`，SDK 在后台执行。内置 `task.get`、`task.list`、`task.cancel`，只能操作自己的任务。

- 任务记录在主库里，断线和重启都不丢。进程中断时执行到一半的任务会重跑，**`Execute` 必须幂等或自行查重**。
- 参数和结果明文入库，不要放密码、令牌。
- 停止服务时先等 5 秒，之后通过 `ctx` 取消，未完成的任务下次启动继续。
- **多个实例共用一个库时，只能有一个实例执行任务**，其余设 `dispatch_enabled: false`。
- MySQL 需要 8.0 以上。

## 包结构

父包带子包，名字逐级展开。目录、包、文件和结构体用同一条规则：`xjb_api_auth/xjb_api_auth_config` 里是 `XJBAPIAuthConfig`、`XJBAPIAuthConfigSession`。入口包只装配直属子包，更深的层级由各父包负责。`TestPackageTreeConvention` 会检查目录、文件、包名和入口包的装配层级。

改动涉及数据库事务时，先读后写的事务统一用 `xjb_api_database.WriteTransaction`，它处理了 SQLite 锁升级失败和 MySQL 间隙锁死锁。并发测试默认只跑 SQLite，设 `XJB_API_TEST_MYSQL_DSN` 指向一个空库后会加跑 MySQL。

新增业务只需要注册方法，不需要改这里的任何包。gRPC 生成文件只能用 `xjb_api_grpc/gen_proto.sh` 生成，手改会让引用方启动即崩溃。
