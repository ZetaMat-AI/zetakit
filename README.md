# ZetaKit

[![Go 1.27+](https://img.shields.io/badge/Go-1.27%2B-00ADD8?logo=go&logoColor=white)](go.mod)
[![ZetaKit v1.9.0](https://img.shields.io/badge/ZetaKit-v1.9.0-blue)](https://github.com/ZetaMat-AI/zetakit/tree/v1.9.0)
[![MIT + NO CLAUDE (MITNC-1.0)](https://img.shields.io/badge/License-MITNC--1.0-green)](LICENSE)

ZetaKit 是一套 Go 服务脚手架和可独立使用的 Go 组件。用 Proto 定义 RPC、参数校验和访问权限，CLI 生成服务入口、客户端、Go 接口、协议转换和 Fx 装配。你在用例中实现业务规则，决定如何存储数据和调用下游。

同一个服务入口支持 **Connect、gRPC 和 gRPC-Web**。可以先在一个进程中运行全部模块，随后把部分模块拆到独立进程。调用方仍依赖同一个 Go 接口。

[快速开始](#创建第一个服务) · [项目结构](#项目结构与请求路径) · [批量查询](#新增批量查询) · [鉴权](#校验认证与授权) · [跨模块调用](#跨模块调用) · [部署](#运行与部署) · [已有项目](#已有项目接入) · [组件索引](#组件索引) · [CLI](#cli-命令) · [排障](#常见问题)

| 你的目标 | 建议从这里开始 |
| --- | --- |
| 从零搭建 API | 按下文创建 `shop`，先跑通 `Put` 和 `Get`，再实现 `BatchGet` |
| 在生成的项目里开发 | [新增 RPC、权限、存储和跨模块用例](docs/scaffold.md) · [命令、生成规则与升级](docs/cli.md) |
| 给已有 Go 项目加一项能力 | [直接导入组件](#已有项目接入)，无需使用脚手架或调整目录结构 |
| 维护 ZetaKit 本身 | [从源码构建与测试](#本地开发) · [版本标签](https://github.com/ZetaMat-AI/zetakit/tags) |

## 创建第一个服务

示例用两个终端和一份内存仓储。只需 **Go 1.27+**、支持 v2 配置的 **Buf CLI** 和 `curl`。后续重新生成代码和运行检查需要 Make。首次运行需能下载 Go 模块和 Buf 锁定的依赖，无需启动数据库或 Nacos。

### 1. 安装 CLI

在终端一执行。以下命令适用于 Bash 和 Zsh，`export` 只影响当前终端。

```sh
go version
buf --version
go install github.com/ZetaMat-AI/zetakit/cmd/zetakit@v1.9.0
bin=$(go env GOBIN)
export PATH="${bin:-$(go env GOPATH)/bin}:$PATH"
zetakit version
```

预期输出为 `zetakit v1.9.0, template 1.5.0`。从模板 `1.5.0` 起，架构检查由项目自行维护，升级时请[核对检查入口](docs/cli.md#升级已有项目)。新版模板生成的 [go.mod](cmd/zetakit/templates/project/go.mod.tmpl) 依赖核心库 `v1.7.1` 和独立的 Nacos 模块 `v0.1.0`。Go 代码生成插件由项目的 `go tool` 管理。

### 2. 创建并启动订单服务

选择一个没有同名 `shop` 项目的目录。`-module` 指定新项目的 Go 模块路径，`-dir` 指定写入位置。

```sh
zetakit init -module example.com/shop -dir shop
cd shop
zetakit add module order
APP_ENV=local go run ./cmd/server
```

只有显式设置 `APP_ENV=local` 才允许关闭鉴权。变量缺失、值未知或处于其他环境时，各服务入口必须配置 `auth.enabled: true` 并通过 `Extensions` 注入 `auth.Authenticator`，否则启动和 Fx 检查都会失败。

`init` 创建 Server 和 Gateway。`add module order` 添加订单模块、客户端、独立入口和默认读写示例。看到 `service listening` 后保持进程运行。

### 3. 写入并读回记录

在终端二通过 Connect JSON 调用。先验证服务就绪，再对同一条记录写入和查询。

```sh
curl -fsS -o /dev/null -w '%{http_code}\n' http://127.0.0.1:8080/readyz
base=http://127.0.0.1:8080/order.v1.OrderService
curl -fsS -w '\n' "$base/Put" -H 'Content-Type: application/json' -d '{"id":"001","name":"sample"}'
curl -fsS -w '\n' "$base/Get" -H 'Content-Type: application/json' -d '{"id":"001"}'
```

```text
204
{}
{"id":"001","name":"sample"}
```

`Put` 按 ID 新增或替换记录，成功返回空消息。`Get` 查询不存在的 ID 时返回 HTTP 404 和 `not_found`。只含空白的 ID 或名称会触发参数校验，返回 HTTP 400 和 `invalid_argument`。

> 默认只监听 `127.0.0.1:8080`，认证关闭，进程退出后记录清空。对外提供服务前需要[配置身份验证和权限](#校验认证与授权)，并按业务要求替换存储。

## 项目结构与请求路径

以下为 `shop` 的主要目录。开发业务通常从 `api/proto` 和 `internal/modules/order` 开始。

```text
shop/
├── api/proto/                       业务契约和 zetakit/v1/options.proto
├── api/third_party/                 从 buf.lock 导出的 IDE 依赖副本
├── gen/go/                          Buf 生成的消息和 Connect 代码
├── cmd/{server,gateway,order}/      进程入口
├── configs/                         每个入口的启动配置和配置变体
├── internal/
│   ├── bootstrap/                   Fx 装配、生命周期、探针、扩展点
│   ├── clients/                     本地和远程客户端
│   ├── gateway/router/              RPC 转发
│   ├── platform/                    配置加载与服务发现
│   └── modules/order/
│       ├── domain/                  业务对象和规则
│       ├── application/             command、query、permission
│       ├── ports/                   inbound 接口和 outbound 依赖
│       └── adapters/                Connect 入口、存储和下游适配器
├── dagger/                          Fx 依赖检查
├── zetakit.yaml                     模块、端口和调用关系
└── zetakit.lock                     模板版本和文件基线
```

请求从 Echo 进入 Connect。服务端记录请求 ID，处理错误映射、方法鉴权和消息校验，再由 Handler 把 Proto 消息转成 Go 输入。订单模块的读写共用一份仓储。

| RPC | 入站接口 | 业务实现（相对于 `internal/modules/order/`） | 出站调用 |
| --- | --- | --- | --- |
| `Put` | `inbound.Commands` | `application/command/put.go` | `Writer.Save` |
| `Get` | `inbound.Queries` | `application/query/get.go` | `Reader.Find` |

**什么可以改？** 在 `domain` 写业务规则，在 `application` 实现用例，在 `ports/outbound` 声明业务需要的依赖。要替换内存仓储，在 `adapters/outbound` 实现 `Reader` 和 `Writer`，然后替换 `internal/bootstrap/order/module.go` 里的 `memory.New`。事务、数据库表和资源归属校验由业务维护。

**什么会重新生成？** 修改 Proto 后执行 `make generate`。带 `Code generated` 标记的接口、Handler、权限映射和装配文件由工具维护。用例文件只在缺失时创建，改签名时需要手动迁移实现和调用方。[文件归属和冲突处理](docs/cli.md#生成器会修改哪些文件)列出了不同情况。

## 新增批量查询

接着上面的项目，在终端一按 Ctrl+C 停服，留在 `shop` 根目录。下面给订单服务增加 `BatchGet`。示例约定每次查询 1 到 50 个非空白 ID，按输入顺序返回命中的记录，保留重复项，跳过不存在的 ID。

### 1. 声明契约

在 `api/proto/order/v1/order.proto` 的 `service OrderService { ... }` **内部**加上这个方法。保留原来的 `Put` 和 `Get`。

```proto
rpc BatchGet(BatchGetRequest) returns (BatchGetResponse) {
  option (zetakit.v1.method) = {
    operation: QUERY
    permission: {has: "order:record:read"}
  };
}
```

在同一文件的 service **外部**追加消息。默认模块已导入校验规则和 ZetaKit 注解。

```proto
message BatchGetRequest {
  repeated string ids = 1 [(buf.validate.field).repeated = {
    min_items: 1
    max_items: 50
    items: {
      cel: {
        id: "string.not_blank"
        message: "must not be blank"
        expression: "this.trim() != ''"
      }
    }
  }];
}

message BatchGetResponse {
  repeated OrderView records = 1;
}

message OrderView {
  string id = 1;
  string name = 2;
}
```

### 2. 生成代码并实现用例

```sh
zetakit generate --dry-run
make generate
```

第一条命令预览 ZetaKit 将修改的文件。第二条命令同步 Proto 依赖，运行 Buf 检查和代码生成，再更新 Go 接口、Handler、权限和 Fx 装配。

把新生成的 `internal/modules/order/application/query/batch_get.go` **完整替换**为以下内容。若初始化时用了不同的 Go 模块路径，请同步替换 `example.com/shop`。生成的 `ids` 字段名是 `Ids`，单个 `id` 的字段名是 `ID`。

```go
package query

import (
	"context"

	"example.com/shop/internal/modules/order/ports/inbound"
)

// BatchGet returns matching records in request order.
func (s *Service) BatchGet(ctx context.Context, in inbound.BatchGetInput) (inbound.BatchGetOutput, error) {
	var out inbound.BatchGetOutput
	for _, id := range in.Ids {
		record, found, err := s.reader.Find(ctx, id)
		if err != nil {
			return inbound.BatchGetOutput{}, err
		}
		if !found {
			continue
		}
		out.Records = append(out.Records, inbound.OrderView{
			ID: record.ID, Name: record.Name,
		})
	}
	return out, nil
}
```

这里复用 `Get` 的内存读取接口。遇到存储错误，整个查询返回错误。若换成数据库，可在出站接口中增加批量读取方法，再按请求顺序组装结果，避免每个 ID 都访问一次数据库。

### 3. 检查和验证

```sh
gofmt -w internal/modules/order/application/query/batch_get.go
APP_ENV=local make check
APP_ENV=local make doctor
APP_ENV=local go run ./cmd/server
```

在终端二重新写入数据，再请求一个存在的 ID、一个缺失的 ID 和一个重复的 ID。

```sh
base=http://127.0.0.1:8080/order.v1.OrderService
curl -fsS "$base/Put" -H 'Content-Type: application/json' -d '{"id":"001","name":"sample"}' -o /dev/null
curl -fsS -w '\n' "$base/BatchGet" -H 'Content-Type: application/json' -d '{"ids":["001","999","001"]}'
```

```json
{"records":[{"id":"001","name":"sample"},{"id":"001","name":"sample"}]}
```

把请求改成 `{"ids":[]}` 或 `{"ids":[" "]}` 可验证拒绝路径。用 `curl -i` 查看 HTTP 400 和字段错误。全部未命中时，默认的 Proto JSON 编码会省略空列表，响应为 `{}`。

## 从 Proto 开始开发

- 用 `QUERY` 表达只读查询，用 `COMMAND` 表达写入或其他业务副作用。服务一旦启用[方法注解](api/proto/zetakit/v1/options.proto)，每个 RPC 都要声明操作类型和权限。空响应的用例只返回 `error`。
- 生成器支持本模块 v1 包的一元 RPC。请求和响应使用顶层消息，字段可包含枚举、`optional`、`repeated`、嵌套消息、`map` 和 `oneof`。跨包字段和流式方法需要手写边界，见[字段映射与限制](docs/scaffold.md#生成边界)。
- 如果要删除或改名 RPC、切换读写类型，修改契约后先运行 `zetakit generate --dry-run`。核对 `remove` 和警告后再运行 `make generate`。生成器只清理能从旧接口确认归属且与锁文件基线一致的骨架，保留修改过的实现并提示路径。
- 新模块不需要示例代码时，可以用 `--empty` 跳过读写示例和内存仓储。参见[给空模块添加第一个方法](docs/cli.md#新增模块)。后面的部署示例按 `order`、`inventory` 的顺序分配端口。

## 校验、认证与授权

订单服务默认已经校验请求字段。`auth.enabled: false` 只跳过身份和权限检查。开启认证后，`Get` 和 `BatchGet` 需要 `order:record:read`，`Put` 需要 `order:record:write`。

1. 在 `internal/bootstrap/extensions.go` 用 Fx 提供 [`auth.Authenticator`](auth/guard.go)。认证器负责验证凭证、加载权限，构造可信的 [`identity.Principal`](identity/principal.go)。可参考[自定义 JWT 验签](docs/components.md#从验签结果创建请求身份)或 [Gnosys JWT](contrib/gnosys/README.md)。
2. 在实际接收请求的进程配置中设置 `auth.enabled: true`。执行 `make fx-all` 检查各入口装配，并分别测试匿名、权限不足和成功请求。缺少认证器会导致依赖检查失败。
3. 在用例和仓储中按租户、记录归属和可见范围约束数据。普通 Echo 路由需要显式绑定 `guard.HTTP(policy)`，直接调用 Go 方法的消费者和定时任务也要自行授权。

方法的 `permission` 可以要求登录、单个权限、任一或全部权限，也可以按 `audience` 区分调用端。所有方法默认继承服务级 `(zetakit.v1.allow)`。调用者满足服务级授权或方法规则中的任一项即可访问。敏感写操作可用 `inherit: false` 关闭继承。见[方法权限与服务授权](docs/scaffold.md#方法权限与服务授权)。

## 跨模块调用

停止示例进程。在 `shop` 根目录创建带示例数据接口的库存模块，再声明 **订单 → 库存** 的依赖。`--to` 后面是调用方。

```sh
zetakit add module inventory
zetakit add client inventory --to order --dry-run
zetakit add client inventory --to order
make generate
```

生成器更新 `zetakit.yaml`、`configs/order.yaml` 和订单模块的 Fx 装配。`order` 可以注入 `outbound.InventoryGetter` 调用库存的 `Get`，也可以注入 `outbound.InventoryWriter` 调用 `Put`。注册客户端不会自动发起请求。

[跨模块实战](docs/scaffold.md#跨模块调用)给出可直接接入的 `OrderService.GetItem` 完整实现。订单用例只依赖出站接口，库存模块仍然拥有自己的仓储。调用时传递原始 `ctx`。远程客户端默认不转发用户令牌，需要在受信目标上显式配置身份传递和下游验证。

## 运行与部署

以下配置假设按顺序创建了 `order` 和 `inventory`。在 `shop` 根目录运行，每个进程使用独立终端。默认三个 Server 配置共用 8080 端口，一次启动其中一个。

| 模式 | 先启动 | 对外入口 | 模块在哪个进程执行 |
| --- | --- | --- | --- |
| 全本地 | 无 | `APP_ENV=local go run ./cmd/server` | 订单和库存都在 Server 内 |
| 混合 | `APP_ENV=local go run ./cmd/inventory` | `APP_ENV=local go run ./cmd/server -config configs/server.mixed.yaml` | 订单在 Server 内，库存走 9002 |
| 独立订单服务 | `APP_ENV=local go run ./cmd/inventory` | `APP_ENV=local go run ./cmd/order` | 订单监听 9001，可调用库存，不挂载库存路由 |
| 全远程 | 先启动库存，再启动订单 | `APP_ENV=local go run ./cmd/server -config configs/server.remote.yaml` | Server 将两个模块转发到独立进程 |
| 纯网关 | 先启动库存，再启动订单 | `APP_ENV=local go run ./cmd/gateway` | Gateway 监听 8081，只转发远程模块 |

例如选择混合模式，在第三个终端通过 Server 写入，再直连库存进程读取。这可以确认请求确实落在独立库存进程里。

```sh
curl -fsS -w '\n' http://127.0.0.1:8080/inventory.v1.InventoryService/Put \
  -H 'Content-Type: application/json' -d '{"id":"sku-1","name":"sensor"}'
curl -fsS -w '\n' http://127.0.0.1:9002/inventory.v1.InventoryService/Get \
  -H 'Content-Type: application/json' -d '{"id":"sku-1"}'
```

预期返回 `{}` 和 `{"id":"sku-1","name":"sensor"}`。各进程的内存仓储相互独立，重启或切换本地与远程模式时，已有数据不会随路由迁移。

### 配置与观测

入口默认读取 `configs/<入口名>.yaml`，也可以用 `-config` 指定文件。只接受一份非空 YAML，拒绝未知字段。启动文件与运行时文档分开维护。

| 配置或探针 | 行为 |
| --- | --- |
| `server.address` | 使用 IP 和非零端口。非回环地址必须同时配置 `server.cert_file` 和 `server.key_file` |
| `modules` / `clients` | 前者挂载路由，后者只提供下游客户端。同一名称只能出现一次。`local` 只接受 `mode`，远程目标在 `endpoint` 和 `service` 中二选一 |
| `timeout` / `stream_timeout` | 远程一元调用默认 3 秒，流式调用默认不设总时长限制。调用方的上下文仍可提前结束请求 |
| `auth.enabled` / `i18n.enabled` | 示例关闭鉴权，仅允许 `APP_ENV=local`。开启[中英文响应](docs/components.md#中英文响应)后按 `Accept-Language` 选取内嵌译文 |
| `config_center` | [文件轮询或 Nacos](docs/configuration.md)刷新运行时 `log_level`。修改路由、端口或认证需要重启 |
| `registry` | 可选 [Nacos、静态地址、DNS 或进程内发现](docs/discovery.md)，支持轮询和加权轮询 |
| `GET /healthz` / `GET /readyz` | 前者返回 204，后者在进程就绪且注册的依赖检查通过时返回 204，未就绪返回 503。默认不会逐个调用下游 |
| `X-Request-ID` | 在 RPC 响应头取出请求 ID，查找同一进程的 `request.completed` [结构化日志](docs/components.md#请求-id-与日志) |

部署前先用 `APP_ENV=local go run ./cmd/server -config configs/server.mixed.yaml -check-fx` 校验配置和依赖图，再实际启动并请求业务接口。`-check-fx` 不监听端口，不执行启动钩子，也无法确认远端依赖可用。更多限制见[部署与验证](docs/scaffold.md#部署方式)。

## 已有项目接入

只需 Go 就能运行[通讯录示例](examples/lookup/main.go)。服务端和客户端在同一进程内通信，展示正常返回和跨 RPC 识别业务码。

```sh
go run github.com/ZetaMat-AI/zetakit/examples/lookup@v1.7.1
```

```text
42 Ada
99 not_found USER_NOT_FOUND not found
```

第二行的 `not_found` 是错误类别，`USER_NOT_FOUND` 是业务码。在自己的 Go 模块中，用 `go get github.com/ZetaMat-AI/zetakit/apperr@v1.7.1` 引入应用错误，在业务包中定义错误。

```go
import "github.com/ZetaMat-AI/zetakit/apperr"

var ErrUserNotFound = apperr.New(
	apperr.NotFound, "user not found", apperr.WithCode("USER_NOT_FOUND"),
)
```

用例直接返回 `ErrUserNotFound`，调用方用 `apperr.IsCode(err, "USER_NOT_FOUND")` 判断。跨 RPC 默认传递协议状态。若要像示例一样保留业务码，需要为两端[配置相同的错误域和业务码映射](docs/components.md#connect-和-grpc)。

## 组件索引

主模块中的包按 `github.com/ZetaMat-AI/zetakit/<包名>` 导入。`contrib/gnosys` 随主模块发布，`contrib/nacos` 有[独立的 go.mod](contrib/nacos/go.mod)。组件的可用范围由项目依赖的库版本决定。例如 `cache` 从 `v1.6.0` 开始提供，默认生成的项目要用它时，需显式[更新核心库依赖](docs/cache.md#store-和-indexer)。

| 场景 | 包 | 示例和参考 |
| --- | --- | --- |
| Connect 客户端与服务端 | [connectclient](connectclient) · [connectserver](connectserver) | [选择客户端、超时和关闭](docs/components.md#选择客户端) · [挂载到 Echo](docs/components.md#把-connect-服务挂载到-echo) |
| 错误处理与校验 | [apperr](apperr) · [connecterr](connecterr) · [connectvalidate](connectvalidate) | [错误状态表](docs/components.md#自定义业务错误) · [校验与字段详情](docs/components.md#请求参数校验) |
| HTTP 与翻译 | [httpserver](httpserver) · [httpjson](httpjson) · [i18n](i18n) | [服务启停](docs/components.md#启停-http-服务) · [可运行的 Echo 示例](docs/components.md#统一-json-响应) · [中英文响应](docs/components.md#中英文响应) |
| 身份与授权 | [auth](auth) · [jwt](jwt) · [identity](identity) · [Gnosys JWT](contrib/gnosys) | [Connect 与 Echo 鉴权](docs/components.md#connect-与-echo-鉴权) · [JWT 验签](docs/components.md#jwt-验签) · [组合权限](docs/components.md#组合权限) |
| 配置中心 | [configcenter](configcenter) · [Nacos](contrib/nacos) | [本地文件、订阅与热更新](docs/configuration.md) |
| 服务注册与发现 | [registry](registry) · [balancer](balancer) · [Nacos](contrib/nacos) | [静态地址实战](docs/discovery.md#本地验证) · [Nacos 注册与订阅](docs/discovery.md#nacos-注册与订阅) |
| 日志与请求关联 | [logging](logging) · [requestid](requestid) | [请求 ID 与日志字段](docs/components.md#请求-id-与日志) |
| 本地缓存 | [cache](cache) | [Store 与 Indexer](docs/cache.md) · [SharedInformer](docs/cache.md#sharedinformer) · [版本化快照](docs/cache.md#版本化快照同步) |
| 聚合与领域事件 | [aggregate](aggregate) · [event](event) | [记录事件](docs/events.md#记录领域事件) · [提交后订阅](docs/events.md#按具体事件类型订阅) · [历史回放](docs/events.md#保存与回放事件) |
| 消息投递 | [messaging](messaging) | [Outbox、Relay、Inbox 与失败处理](docs/events.md#选择消息接口) |
| 集合与地址匹配 | [set](set) · [ipset](ipset) | [并发集合、集合运算和 IP 匹配](docs/collections.md) |

## CLI 命令

运行 `zetakit help` 查看语法。除初始化外，以下项目操作都在生成的项目根目录执行，也可用 `-dir` 指定目录。

| 命令 | 作用 |
| --- | --- |
| `zetakit version` | 显示 CLI 与项目模板版本 |
| `zetakit init -module example.com/shop -dir shop` | 初始化 Go 模块、启动入口、配置、工具和项目说明 |
| `zetakit add module order` | 生成业务模块、独立服务和客户端，注册到 Server 与 Gateway。加 `--empty` 跳过示例 |
| `zetakit add client inventory --to order` | 让订单依赖库存，同步调用方端口、适配器、配置和 Fx 绑定 |
| `zetakit proto-deps` | 按 `buf.lock` 恢复第三方 Proto 副本，供 IDE 索引 |
| `zetakit generate` | 从当前契约同步入站和出站代码。日常修改 Proto 使用 `make generate`，同时更新 `gen/go` |
| `zetakit doctor` | 检查工具、契约、生成文件、模块和 Fx 装配。会运行项目代码，只在可信项目中执行 |
| `zetakit upgrade` | 生成 `zetakit-upgrade.patch` 和 `zetakit-migration.md` 供审核，补丁需要手动应用 |

`add module`、`add client`、`proto-deps`、`generate` 和 `upgrade` 支持 `--dry-run`。生成项目提供 `make help` 和 `just --list`。完整参数、Make 目标和本地源码模式见 [CLI 参考](docs/cli.md)。

### 日常开发与升级

- **克隆业务项目后**，先核对测试文件。手写 `*_test.go` 随业务代码提交。`make generate` 可恢复本地 Proto 依赖和注解模块的权限测试，无法恢复手写断言。已有项目应检查 `.gitignore`，用 `git ls-files "*_test.go"` 核对已跟踪的测试。
- **提交变更前**，运行 `make check`。它覆盖格式检查、静态分析、竞态测试、构建、Fx 和 Go 模块检查。契约或装配变更另跑 `make doctor`，并实际调用受影响的方法。将 [`zetakit.yaml` 和 `zetakit.lock`](docs/scaffold.md#项目清单与锁文件) 一起提交。
- **升级时**，先保存当前工作，更新 CLI 并执行 `zetakit upgrade --dry-run`。审阅迁移说明和非空补丁，核对配置、依赖和手写代码，再[应用并验证](docs/cli.md#升级已有项目)。
- **与 AI 协作时**，先读项目 `AGENTS.md`，再按 `internal/modules/order/AGENTS.md` 的方法表定位代码。团队规则与验收条件写在 `.agent/modules/order.md`。[说明文件的维护方式](docs/scaffold.md#ai-开发指南)

## 常见问题

| 现象 | 先检查什么 |
| --- | --- |
| `zetakit: command not found` 或版本不对 | 执行 `command -v zetakit`、`go env GOBIN GOPATH`，确认当前终端使用安装时的目录，再运行 `zetakit version` |
| IDE 找不到 `buf/validate/validate.proto` | 运行 `make proto-deps`，将当前项目的 `api/proto` 和 `api/third_party` 分别设为 Proto 导入根目录 |
| `missing or stale` 或找不到新字段 | 先运行 `make generate`，检查 Buf 输出和 `gen/go`。单独运行 `zetakit generate` 不会更新协议类型 |
| `refusing to overwrite` | 先保存本地改动，核对受管文件和版本控制中的基线，把业务逻辑迁到手写文件。[不要手改锁文件](docs/cli.md#生成器会修改哪些文件) |
| 新 RPC 返回 `failed_precondition` | 默认骨架返回 `use case not implemented`。打开模块 `AGENTS.md` 找到对应的用例文件，补全实现并重启 |
| 认证启用后收到 401、403 或 503 | 分别检查凭证、权限与端别、认证器依赖，见[认证排障](docs/components.md#排查认证失败) |
| 探针成功但远程 RPC 失败 | 核对正在使用的配置、下游实际地址、证书和注册中心实例，直接请求下游验证。见[服务发现排障](docs/discovery.md#故障排查) |

## 本地开发

以下命令在 **ZetaKit 源码仓库**根目录运行。集成测试需要允许监听本机回环端口。`contrib/nacos` 是独立 Go 模块，需单独检查。

```sh
go run ./cmd/zetakit version
go mod tidy -diff
go mod verify
go vet ./...
go test -race -count=1 ./...
go test -race -tags=integration -count=1 ./connectserver ./httpserver
go build ./...
go -C contrib/nacos vet ./...
go -C contrib/nacos test -race -count=1 ./...
```

修改生成器时，用[本地源码模式](docs/cli.md#使用本地源码)创建独立示例项目，确认新建、重复生成和已有项目迁移的行为。
