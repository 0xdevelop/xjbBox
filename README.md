<!-- TOC -->

- [1. 使用说明](#1-使用说明)
    - [1.1. 测试](#11-测试)
- [2. 使用 (静态库版本)](#2-使用-静态库版本)
    - [2.1. 引入 `go mod`](#21-引入-go-mod)
    - [2.2. macOS 编译 Linux](#22-macos-编译-linux)
    - [2.3. 数据库](#23-数据库)
- [3. 更新记录](#3-更新记录)
- [4. 必要支持](#4-必要支持)
- [5. 功能](#5-功能)
- [6. 感谢](#6-感谢)

<!-- /TOC -->

# 1. 使用说明

- Go 1.26.10，或 1.27.3 及以上，使用 Go Modules 管理依赖（[CVE-2026-111943 修复版本](https://pkg.go.dev/vuln/GO-2026-6809)）。
- 需要安装 `git`。
- 仅维护静态库，保留两个可运行版本。

## 1.1. 测试

```bash
go test ./...
```

测试平台、发版步骤和 runner 的选择见[测试与发版流水线](docs/runner.md)。

修改 SDK 内部实现前先看[维护约束](docs/maintenance.md)。

# 2. 使用 (静态库版本)

## 2.1. 引入 `go mod`

```bash
go get -u github.com/0xdevelop/xjbBox@latest
```


## 2.2. macOS 编译 Linux

```bash
brew install filosottile/musl-cross/musl-cross
```

在 `~/.bash_profile` 或 `~/.zshrc` 中配置：

```bash
export MUSL_CROSS_ROOT=$(brew --prefix musl-cross)
export PATH=$MUSL_CROSS_ROOT/bin:$PATH
```

## 2.3. 数据库

MySQL、PostgreSQL、SQLite 使用 GORM：`New(cfg)` 创建独立实例，`Instance().OpenWithConfig(cfg)` 打开默认单例，`Close()` 关闭连接池。

需要在 MySQL、SQLite、PostgreSQL 之间切换时用 [xjb_storage](./xjb_storage)：`New(xjb_storage.XJBStorageDBTypeMysql, cfg)` 传入数据库类型枚举，业务代码只用 `DB(ctx)`，换库只改这一个值。传 `XJBStorageDBTypeUnknown` 时由配置里的 `primary` 决定。一个程序可以 `New` 多个实例，每个功能域用自己的，互不影响；连同一个库的实例自动共用一个连接池。SQLite 的写入在进程内[先来先得地排队](./xjb_orm/xjb_orm_write_queue)，大量协程同时写也不会报 `database is locked`。判断唯一键冲突用 [xjb_orm_error](./xjb_orm/xjb_orm_error) 的 `IsDuplicateKey`，三种库通用。示例见 [xjb_storage_example_test.go](./xjb_storage/xjb_storage_example_test.go)。

Redis 使用 `New(cfg, prefix)` 创建独立实例，`SetupRedisConnection(cfg, prefix)` 初始化默认实例。

驱动、配置和连接池由 xjbBox 统一提供。项目复用 SDK 配置，启用开关由项目管理，已有配置键名保留原映射。

SQL 默认按需建连，不限制总数；显式配置的连接上限仍生效。SQLite 同库单写，私有内存库默认保留单连接。事务内只用事务句柄。

# 3. 更新记录

[ChangeList](./ChangeList.md)

# 4. 必要支持

- CGO 支持。
- macOS 需要 Xcode 及 Command Line Tools。

# 5. 功能

- ✅ [MySQL](./xjb_orm/xjb_orm_mysql)（GORM）
- ✅ [PostgreSQL](./xjb_orm/xjb_orm_postgres)（GORM）
- ✅ [SQLite](./xjb_orm/xjb_orm_sqlite)（GORM）
- ✅ [Redis](./xjb_redis)
- ✅ [统一存储](./xjb_storage)：初始化时传枚举选择 MySQL、SQLite 或 PostgreSQL
- ✅ 对象存储：AWS S3、阿里云 OSS
- ✅ 日志分片、异步写入
- ✅ HTTP 请求
- ✅ [API 服务](./xjb_api_services)：一套方法同时提供 JSON-RPC、MCP、WebSocket、gRPC，含鉴权和异步任务
- ✅ SSH 客户端、SCP 文件传输
- ✅ 加密、解密
- ✅ Excel 创建、写入
- ✅ PDF 文本提取、Markdown 转换
- ✅ 时间、字符串、数组工具
- ✅ 系统信息
- ✅ 高精度数值运算
- ✅ Bit、Byte 单位换算
- ✅ CGO 支持

# 6. 感谢

感谢 [JetBrains](https://jb.gg/OpenSourceSupport) 提供开源许可证支持。

![JetBrains logo](./resource/img/jetBrains.svg)
