# ZetaKit

[![Go 1.27+](https://img.shields.io/badge/Go-1.27%2B-00ADD8?logo=go&logoColor=white)](go.mod)
[![Release](https://img.shields.io/github/v/release/ZetaMat-AI/zetakit)](https://github.com/ZetaMat-AI/zetakit/releases/latest)

ZetaKit 是一套 Go 服务脚手架和可单独使用的组件。用一份 Proto 定义 RPC 和访问策略，生成 Connect、gRPC 和 gRPC-Web 共用的服务入口。模块可以在同一进程内运行，也可以独立部署。

[创建第一个服务](#创建第一个服务) · [已有项目接入](#已有项目接入) · [开发指南](docs/scaffold.md) · [组件索引](#组件索引) · [版本记录](https://github.com/ZetaMat-AI/zetakit/releases)

## 创建第一个服务

需要 **Go 1.27+** 和支持 v2 配置的 **Buf CLI**。以下示例使用 [v1.2.0](https://github.com/ZetaMat-AI/zetakit/releases/tag/v1.2.0)，请将 Go 的二进制安装目录加入 `PATH`。

```sh
go install github.com/ZetaMat-AI/zetakit/cmd/zetakit@v1.2.0
zetakit init -module example.com/shop -dir shop
cd shop
zetakit add module order
go run ./cmd/server
```

保持服务运行，在另一个终端写入并查询同一条记录。

```sh
base=http://127.0.0.1:8080/order.v1.OrderService
curl -fsS "$base/Put" -H 'Content-Type: application/json' -d '{"id":"001","name":"sample"}'
curl -fsS "$base/Get" -H 'Content-Type: application/json' -d '{"id":"001"}'
```

`Put` 成功返回 `{}`，`Get` 返回以下数据。

```json
{"id":"001","name":"sample"}
```

> 默认配置只监听本机回环地址，关闭认证，重启后内存数据清空。对外部署前请[接入认证和授权](docs/scaffold.md#启用认证与授权)，并按业务需要替换存储。

## 从 Proto 开始开发

[注解定义](api/proto/zetakit/v1/options.proto) 随 CLI 内嵌到新项目。`zetakit init` 会按 `buf.lock` 导出第三方 Proto，`make generate` 会先同步这些文件。克隆仓库后可单独运行 `make proto-deps`，无需生成业务代码。若 IDEA 或 GoLand 仍提示找不到 `buf/validate/validate.proto`，在 Protocol Buffers 设置中将当前项目的 `api/proto` 和 `api/third_party` 分别设为导入根目录。打开多个工程时只配置当前项目的两条路径。

打开 `api/proto/order/v1/order.proto`。下面的注解将 `Get` 声明为查询，启用认证后要求调用者拥有 `order:record:read` 权限。

```proto
rpc Get(GetRequest) returns (GetResponse) {
  option (zetakit.v1.method) = {
    operation: QUERY
    permission: {has: "order:record:read"}
  };
}
```

修改契约后执行 `make generate`。生成器负责协议转换、入站接口、权限映射和 Fx 装配。启用认证后，Connect 的 `ServerInterceptor` 在 Handler 前统一校验方法权限。新用例只在文件缺失时创建，后续生成保留手写实现。

| 要做什么 | 在生成项目中从哪里开始 |
| --- | --- |
| 新增查询或写操作 | 修改 Proto，生成后在 `application/query` 或 `application/command` 实现业务。见[新增一个 RPC](docs/scaffold.md#新增一个-rpc) |
| 修改领域规则或替换内存存储 | 在 `internal/modules/order/domain` 写规则，在 `ports/outbound` 定义能力，在 `adapters/outbound` 实现 |
| 让订单调用库存 | 添加 `inventory` 模块，执行 `zetakit add client inventory --to order`。见[跨模块调用](docs/scaffold.md#跨模块调用) |
| 将模块拆成独立服务 | 用 Server 组合本地和远程模块，或用 Gateway 转发到独立进程。见[部署方式](docs/scaffold.md#部署方式) |
| 让 AI 定位修改点 | 先读项目 `AGENTS.md`，再读模块下按 RPC 生成的 `AGENTS.md`。团队维护的业务规则保存在 `.agent/modules/order.md` |

生成项目将端口和依赖写入 `zetakit.yaml`，由 CLI 在 `zetakit.lock` 维护模板版本和文件哈希。请[将两份文件一起提交](docs/scaffold.md#项目清单与锁文件)。

生成项目自带 Makefile 和 justfile。`make check` 执行静态检查、竞态测试、构建、架构和 Fx 校验。更多命令见[检查与升级](docs/scaffold.md#检查与升级)。

## 已有项目接入

已有 Go 项目可以直接导入需要的包。下面的[通讯录示例](examples/lookup/main.go)在进程内调用 Connect，演示正常返回和跨 RPC 识别业务错误。只需要 Go。

```sh
go run github.com/ZetaMat-AI/zetakit/examples/lookup@v1.2.0
```

```text
42 Ada
99 not_found USER_NOT_FOUND not found
```

要在自己的项目中使用相同的错误类型，在 Go 模块根目录执行 `go get github.com/ZetaMat-AI/zetakit/apperr@v1.2.0`，然后导入 `github.com/ZetaMat-AI/zetakit/apperr`。

```go
var ErrUserNotFound = apperr.New(
    apperr.NotFound, "user not found", apperr.WithCode("USER_NOT_FOUND"),
)
```

用例可直接返回 `ErrUserNotFound`。服务端拦截器和客户端映射器负责[转换协议状态并保留业务码](docs/components.md#connect-和-grpc)。

## 组件索引

只用到聚合、事件、消息、权限、集合或 IP 匹配时，可以直接导入对应的包，无需启动 RPC 服务、消息队列或数据库。

| 场景 | 包 | 示例 |
| --- | --- | --- |
| Connect 客户端与服务端 | [connectclient](connectclient) · [connectserver](connectserver) · [connecterr](connecterr) · [connectvalidate](connectvalidate) | [一元与流式超时](docs/components.md#选择客户端) · [挂载到 Echo](docs/components.md#把-connect-服务挂载到-echo) · [参数校验与翻译](docs/components.md#请求参数校验) |
| HTTP 与应用错误 | [httpserver](httpserver) · [apperr](apperr) · [httpjson](httpjson) · [i18n](i18n) | [服务启停](docs/components.md#启停-http-服务) · [统一 JSON 响应](docs/components.md#统一-json-响应) · [中英文响应](docs/components.md#中英文响应) |
| 身份与授权 | [Gnosys JWT](contrib/gnosys) · [auth](auth) · [jwt](jwt) · [identity](identity) | [Connect 与 Echo 鉴权](docs/components.md#connect-与-echo-鉴权) · [JWT 验签](docs/components.md#jwt-验签) · [组合权限](docs/components.md#组合权限) |
| 配置中心（开发版） | [configcenter](configcenter) · [Nacos](contrib/nacos) | [运行时配置、订阅和文件轮询](docs/configuration.md) |
| 服务注册与发现（开发版） | [registry](registry) · [balancer](balancer) · [Nacos](contrib/nacos) | [Nacos、静态地址、DNS 与内存注册中心](docs/discovery.md) |
| 日志与请求关联 | [logging](logging) · [requestid](requestid) | [请求 ID 与结构化日志](docs/components.md#请求-id-与日志) |
| 快照、索引与共享订阅 | [cache](cache) | [Store、Indexer 和 SharedInformer](docs/cache.md) · [Reflector](docs/cache.md#版本化快照同步) |
| 聚合、领域事件与消息 | [aggregate](aggregate) · [event](event) · [messaging](messaging) | [按类型订阅](docs/events.md#按具体事件类型订阅) · [历史回放](docs/events.md#保存与回放事件) · [Outbox](docs/events.md#选择消息接口) |
| 数据结构与地址匹配 | [set](set) · [ipset](ipset) | [并发集合](set/sync_set.go) · [IP 与 CIDR 匹配](ipset/set.go) |

## 本地开发

在 ZetaKit 仓库根目录运行。集成测试需要允许监听本机回环端口。

```sh
go run ./cmd/zetakit version
go mod tidy -diff
go mod verify
go vet ./...
go test -race -count=1 ./...
go test -race -tags=integration -count=1 ./connectserver ./httpserver
go build ./...
```
