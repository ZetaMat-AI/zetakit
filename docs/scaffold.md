# 用 ZetaKit 开发服务

[返回首页](../README.md) · [新增一个 RPC](#新增一个-rpc) · [启用认证与授权](#启用认证与授权) · [跨模块调用](#跨模块调用) · [部署方式](#部署方式) · [检查与升级](#检查与升级)

以下示例接着[首页的 shop 项目](../README.md#创建第一个服务)操作，只要已有默认的 `order` 模块即可。是否已实现首页的 `BatchGet` 不影响本页示例。在运行服务的终端按 Ctrl+C 停服，进入 `shop` 根目录。下面的 `make` 命令需要安装 Make，使用 Just 的项目可用 `just --list` 查看对应命令。

## 从哪里改代码

`zetakit init` 创建空 Server 和纯远程 Gateway，配置 Echo、Connect、Fx、Buf 和检查工具。`zetakit add module order` 创建订单模块、独立服务和客户端，并把模块注册到 Server 和 Gateway。使用 `zetakit add module inventory --empty` 可直接创建空服务，跳过 Put、Get、Record 和内存仓储。添加模块或客户端前可加 `--dry-run` 预览文件变化。

一次本地查询依次经过 Connect 服务端拦截器、Handler、`inbound.Queries`、`query.Service` 和 `outbound.Reader`，最后由内存仓储执行。写入走 `inbound.Commands`、`command.Service` 和 `outbound.Writer`。Fx 将同一个仓储实例绑定到两个出站端口，读写共享数据。

| 位置 | 如何修改 |
| --- | --- |
| `api/proto/order/v1/order.proto` | 定义消息、RPC、操作类型和方法权限 |
| `internal/modules/order/application/{query,command}` | 在现有 `Service` 上实现用例，依赖放在各自的 `service.go` |
| `internal/modules/order/domain` | 实现业务规则和状态变化，复杂写入可使用[聚合和领域事件](events.md) |
| `internal/modules/order/ports/outbound` | 声明用例需要的读写接口，按需组合 |
| `internal/modules/order/adapters/outbound` | 实现存储、外部服务访问和数据转换 |
| `internal/bootstrap/order/module.go` | 绑定项目自定义的存储和依赖 |

## 新增一个 RPC

给 `OrderService` 增加 `Exists`，查询指定 ID 是否存在。未命中时返回布尔值，存储错误继续向上传递。

### 1. 声明契约

`zetakit init` 会按 `buf.lock` 导出第三方 Proto，`make generate` 会先同步这些文件。克隆仓库后可单独运行 `make proto-deps`，无需生成业务代码。若 IDEA 或 GoLand 仍提示找不到 `buf/validate/validate.proto`，在 Protocol Buffers 设置中将当前项目的 `api/proto` 和 `api/third_party` 分别设为导入根目录。打开多个工程时只配置当前项目的两条路径。

编辑 `api/proto/order/v1/order.proto`。新模块已导入 [zetakit/v1/options.proto](../api/proto/zetakit/v1/options.proto)。把下面的方法加到 `service OrderService` 内。

```proto
rpc Exists(ExistsRequest) returns (ExistsResponse) {
  option (zetakit.v1.method) = {
    operation: QUERY
    permission: {has: "order:record:read"}
  };
}
```

在同一文件的 service 外声明请求和响应。

```proto
message ExistsRequest {
  string id = 1;
}

message ExistsResponse {
  bool exists = 1;
}
```

`QUERY` 表示只读，`COMMAND` 用于写入或触发业务副作用。启用注解后，同一服务的每个 RPC 都要声明一组 `(zetakit.v1.method)`。

### 2. 生成接口和用例骨架

```sh
make generate
```

Buf 检查契约并更新 `gen/go`，随后 ZetaKit 更新入站 DTO、小接口及组合接口、Connect Handler、权限策略、方法映射、Fx 装配和模块级 `AGENTS.md`。首次生成的用例在实现前返回 `FailedPrecondition`。空响应的用例只返回 `error`。

### 3. 实现查询

打开 `internal/modules/order/application/query/exists.go`，在 import 中加上标准库 `"strings"`。用以下方法替换生成的骨架。方法权限由 Connect 服务端拦截器检查。

```go
// Exists reports whether an order with the given ID exists.
func (s *Service) Exists(ctx context.Context, in inbound.ExistsInput) (inbound.ExistsOutput, error) {
	if strings.TrimSpace(in.ID) == "" {
		return inbound.ExistsOutput{}, apperr.New(apperr.InvalidArgument, "id is required")
	}
	_, found, err := s.reader.Find(ctx, in.ID)
	if err != nil {
		return inbound.ExistsOutput{}, err
	}
	return inbound.ExistsOutput{Exists: found}, nil
}
```

这个查询复用 `Get` 已注入的 `Reader`。需要按租户或所有者限制访问时，也要约束存在性查询的可见范围。

### 4. 验证结果

```sh
gofmt -w internal/modules/order/application/query/exists.go
APP_ENV=local make check
APP_ENV=local make doctor
APP_ENV=local go run ./cmd/server
```

重启后内存为空。在另一个终端重新写入，再调用新方法。

```sh
base=http://127.0.0.1:8080/order.v1.OrderService
curl -fsS "$base/Put" -H 'Content-Type: application/json' -d '{"id":"001","name":"sample"}' -o /dev/null
curl -fsS "$base/Exists" -H 'Content-Type: application/json' -d '{"id":"001"}'
```

预期返回 `{"exists":true}`。查询不存在的 ID 时，Go 值是 `false`，默认的 Proto JSON 编码省略零值字段，响应为 `{}`。同样的 ID 只在当前服务进程内有效。

### 生成边界

`order` 的 Proto 包为 `order.v1`，服务为 `OrderService`，消息的 Go 导入路径为 `example.com/shop/gen/go/order/v1`。RPC 的请求和响应必须是该包的顶层消息。字段可引用同一 Go 包的消息和枚举，包括嵌套和递归定义。

| Proto 字段 | 入站或出站 Go 类型 | 注意事项 |
| --- | --- | --- |
| `string id`、`int64 count` | `ID string`、`Count int64` | 末尾的 `Id`、`Url`、`Http`、`Rpc` 转为大写缩写。`ids` 生成 `Ids` |
| `optional int32 amount` | `Amount *int32` | `nil` 表示未传，指向零值的指针表示显式传入 0 |
| `optional bytes data` | `Data []byte` | 用 `nil` 表示缺省 |
| 同包枚举、可选枚举 | `int32`、`*int32` | 保留未知数值，需要时在契约中限定取值 |
| `Item item`、`repeated Item items` | `*Item`、`[]Item` | 单条可为空。解码消息列表时，空指针元素映射为零值 |
| `repeated string tags` | `[]string` | 对请求列表可限制数量和元素内容，见[批量查询](../README.md#新增批量查询) |
| `map<string, Item> items` | `map[string]*Item` | 标量值直接使用对应的 Go 类型 |
| `oneof` | 每组一个封闭接口，每个分支一个包装类型 | `nil` 表示未选分支，使用类型分支判断具体值 |

以上类型按入站接口举例。出站接口中的 DTO 加上下游模块名前缀，以免不同服务的同名类型冲突。以生成的 `ports/inbound` 和 `ports/outbound` 为准。生成器不会替你深拷贝所有切片、映射和指针。若要在请求结束后持有数据，需明确谁负责复制。

注解服务遇到流式方法、跨包字段或冲突的 Go 字段名时会停止生成。已存在且未接管的无注解服务可以继续手写。为它生成下游适配器时，遇到不支持的 RPC 会提示 `native client only`，使用原生客户端并在独立文件中实现出站接口。协议支持流式调用与 CLI 能否生成业务接口是两件事。

### 删除和迁移 RPC

- 显式声明 `service InventoryService {}` 时，生成器维护 Handler、空权限表、入站端口和 Fx 装配。删除最后一个 RPC 时保留对应的 service 声明，移除未使用的导入和服务授权。首个 RPC 要声明 `(zetakit.v1.method)`。每次修改后执行 `make generate`。
- 用例文件只在缺失时创建。调整签名后手动迁移已有实现和调用方。不要直接修改带生成标记的文件。
- 删除 RPC、改名或切换读写侧后，先用 `zetakit generate --dry-run` 预览，再执行 `make generate`。生成器比对新旧入站接口，只删除已移除方法对应、且内容与 `zetakit.lock` 基线一致的业务骨架，包括默认的 `put.go` 和 `get.go`。没有可核对的旧接口时不推测文件归属。
- 已修改或未受管的实现会保留并提示路径，旧基线随本次生成解除。按提示迁移或手动删除相关实现，再检查旧 DTO、调用方和测试。若已托管服务缺失，或仍有 RPC 却移除了所有方法注解，生成器仍会停止，避免误清理整个服务。
- 已有手写服务迁移前先备份定制逻辑，再用 `zetakit generate --dry-run` 检查冲突。生成器拒绝覆盖手改的受管文件。

## 从 Proto 校验请求

`zetakit init` 生成 Buf 依赖声明、`buf.lock` 和校验拦截器。`zetakit add module order` 给 `Put` 的 `id`、`name` 以及 `Get` 的 `id` 加上非空白规则。用 `make generate` 更新已有契约。字段和消息规则的写法见生成项目的 `.agent/proto.md` 及[批量请求示例](../README.md#新增批量查询)，字段错误与翻译示例见[组件指南](components.md#请求参数校验)。

升级已有项目时先审查 `zetakit upgrade` 的补丁。确认使用包含 `connectvalidate` 的 ZetaKit 源码，将 `buf.build/bufbuild/protovalidate` 合并进 `buf.yaml` 的 `deps` 并运行 `buf dep update`。保留项目的其他依赖。在方法授权与路由转发之间挂载校验拦截器，给已有请求显式补充规则，运行 `go mod tidy`、`make generate`、`make doctor`。

## 启用认证与授权

使用 [Gnosys JWT 认证器](../contrib/gnosys/README.md) 时，直接将 `gnosys.NewRS256` 或 `gnosys.NewHMAC` 返回的 `auth.Authenticator` 注入 Fx，复用脚手架已有的拦截器。

只有显式设置 `APP_ENV=local` 才允许关闭鉴权。变量缺失、值未知或处于其他环境时，各服务入口必须配置 `auth.enabled: true` 并通过 `Extensions` 注入 `auth.Authenticator`，否则启动和 Fx 检查都会失败。关闭后，同一进程中通过 `auth.Guard` 保护的 RPC 和普通 HTTP 路由都跳过检查。

1. 在 `internal/bootstrap/extensions.go` 导入 `github.com/ZetaMat-AI/zetakit/auth`，通过 `fx.Provide` 注入 `auth.Authenticator`。认证器验证凭证，加载当前授权，通过 `identity.New(subject, codes...).WithAudience(audience)` 绑定可信身份和端别。
2. 在实际接收请求的入口配置中开启 `auth.enabled`，执行 `make fx-all`。普通 Echo 业务路由显式绑定 `guard.HTTP(policy)`。
3. 用例还要校验租户、资源归属和数据范围。验证匿名、错误端别、权限不足和成功请求。认证和权限注解不会自动注册 IAM 权限或生成数据过滤条件。

### RPC 入口授权

Connect 的 `ServerInterceptor` 按 Procedure 检查方法权限，覆盖网关转发、独立服务和进程内 Connect 客户端。Fx 直接绑定用例接口。直接调用 Go 方法不会触发拦截器，消费者和定时任务须在各自入口授权。普通 Echo 路由显式绑定 `guard.HTTP(policy)`。

`make generate` 更新 `application/permission/permission.go` 中的策略、`adapters/inbound/permission.go` 中的 Procedure 映射和 Fx 装配。脚手架在 `internal/bootstrap/module.go` 装配 [ZetaKit 中间件](components.md#connect-与-echo-鉴权)。请求日志在最外层记录最终状态，鉴权在转发之前执行。

```go
chain := []connect.ServerInterceptor{
	connectserver.Diagnostics(p.Logger),
	connecterr.Interceptor(connecterr.WithTranslator(p.Translator)),
}
chain = append(chain, p.Observe...)
chain = append(chain,
	p.Guard.Interceptor(p.Rules),
	connectvalidate.Interceptor(connectvalidate.WithMessage(p.Message), connectvalidate.WithTranslator(p.Translator)),
)
chain = append(chain, p.Routes...)
return connect.NewServer(chain...)
```

启用认证后，缺少有效策略的 RPC 默认拒绝。进程内调用要保留原请求的 ctx。跨进程调用需要目标服务可验证的身份，默认不透传用户令牌。

旧项目先审阅 `zetakit upgrade` 的补丁。先确认所用 ZetaKit 已包含 `auth` 和 `connectserver.Diagnostics`。将自定义认证器、Fx 装配与测试中的 `internal/platform/auth` 导入切换到 `github.com/ZetaMat-AI/zetakit/auth`。合并手改逻辑，核对直接调用用例的入口已显式授权，再应用补丁并运行 `make generate`。手写业务方法保留租户和资源归属校验。

### 方法权限与服务授权

每个 `permission` 选择一种模式。单端加 `audience`，多端使用 `rules`。端别名称和权限码由项目定义，区分大小写。

| 模式 | 访问条件 |
| --- | --- |
| `has`、`any`、`all` | 分别持有指定权限、任意一项或全部权限 |
| `authenticated: true` | 已登录 |
| `public: true` | 允许匿名访问，不能限定端别 |
| `rules` | 每个端别一条非公开规则，不能再同时设置外层 `audience` |

以下是独立的权限示例，后续跨模块演示仍使用默认权限和关闭认证的本地配置。把下列服务授权放入 `OrderService`，并替换现有 `Get` 方法。C 端登录即可进入查询，B 端需要读取权限或服务级授权。

```proto
option (zetakit.v1.allow) = {audience: "staff" has: "order:manager"};

rpc Get(GetRequest) returns (GetResponse) {
  option (zetakit.v1.method) = {
    operation: QUERY
    permission: {
      rules: [
        {audience: "consumer" authenticated: true},
        {audience: "staff" has: "order:record:read"}
      ]
    }
  };
}
```

服务授权必须同时限定端别和权限。**所有方法默认继承服务授权**，满足服务授权或方法条件之一即可访问。上面的 `order:manager` 也会放行 `Put`、`Exists` 及其他继承授权的方法。若写入必须单独授权，将 `Put` 中的权限改为以下内容，再执行 `make generate`。

```proto
permission: {
  inherit: false
  audience: "staff"
  has: "order:record:write"
}
```

生成后运行 `go test -race -v ./internal/modules/order/application/permission` 验证策略。按以上配置，开启认证后的预期结果如下。表中每一行只持有列出的权限。

| 调用者 | `Get` | `Put` |
| --- | --- | --- |
| 未登录 | 需要认证 | 需要认证 |
| `consumer`，已登录 | 允许 | 拒绝 |
| `staff`，仅 `order:manager` | 允许，继承服务授权 | 拒绝，已关闭继承 |
| `staff`，仅 `order:record:read` | 允许 | 拒绝 |
| `staff`，仅 `order:record:write` | 拒绝 | 允许 |

权限测试直接检查策略。接入真实认证器后，还需通过实际入口验证令牌解析、身份传递和数据范围。同一入口的 Connect、gRPC 和 gRPC-Web 共享权限策略。远程客户端默认不转发用户凭证。需要用户身份时，为受信目标配置客户端拦截器并由下游重新验证。

## 跨模块调用

订单录入页需要按商品 ID 查库存中的名称。下面给 `OrderService` 添加 `GetItem`。订单只声明自己需要的读取接口，库存服务负责查询记录。这个例子用默认的 `Put` 和 `Get` 模拟库存目录，不涉及扣减库存或创建订单。

### 1. 注册下游

先停掉之前启动的 Server。在 `shop` 下执行。若已按[首页](../README.md#跨模块调用)创建了库存模块并声明依赖，直接进入下一步。若曾使用 `--empty`，需要先定义并实现库存的 `Get` 与 `Put`，或在新示例项目中使用默认模块。

```sh
zetakit add module inventory
zetakit add client inventory --to order --dry-run
zetakit add client inventory --to order
make generate
```

`inventory` 是被调用方，`--to order` 是调用方。CLI 会校验库存的 Go 契约，把调用关系记录到 `zetakit.yaml`，并为独立的订单进程补充 `configs/order.yaml` 的 `clients.inventory`。下游依赖只声明一次。后续新增方法时运行 `make generate` 即可。

| 调用方文件 | 生成内容 |
| --- | --- |
| `internal/modules/order/ports/outbound/inventory.gen.go` | `InventoryGetter`、`InventoryWriter`、组合接口 `Inventory` 和输入输出类型 |
| `internal/modules/order/adapters/outbound/connect/inventory.gen.go` | 从本模块的 Go 类型转换为下游消息，调用客户端，将下游错误转回应用错误 |
| `internal/bootstrap/order/clients.gen.go` | 客户端和适配器的 Fx 绑定，一个适配器实例可满足多个小接口 |

### 2. 声明订单侧的查询

在 `api/proto/order/v1/order.proto` 的 `OrderService` 内增加方法。本例在订单入口同样要求库存读取权限，避免通过新入口绕开权限检查。

```proto
rpc GetItem(GetItemRequest) returns (GetItemResponse) {
  option (zetakit.v1.method) = {
    operation: QUERY
    permission: {has: "inventory:record:read"}
  };
}
```

在 service 外追加消息，并在项目根目录运行 `make generate`。

```proto
message GetItemRequest {
  string id = 1 [(buf.validate.field).string.min_len = 1];
}

message GetItemResponse {
  string name = 1;
}
```

### 3. 注入客户端并调用

打开 `internal/modules/order/application/query/service.go`，保留 package、import 和 `Service` 的注释。从 `type Service struct` 开始，将文件余下部分替换为以下代码。若已有其他依赖，请保留它们并合并构造参数。

```go
type Service struct {
	reader    outbound.Reader
	inventory outbound.InventoryGetter
}

var _ inbound.Queries = (*Service)(nil)

// New binds order reads and the inventory query client.
func New(reader outbound.Reader, inventory outbound.InventoryGetter) *Service {
	return &Service{reader: reader, inventory: inventory}
}
```

将 `internal/modules/order/application/query/get_item.go` 替换为以下完整文件。保留原始 `ctx`，以便传递调用方的取消信号和截止时间。

```go
package query

import (
	"context"

	"example.com/shop/internal/modules/order/ports/inbound"
	"example.com/shop/internal/modules/order/ports/outbound"
)

// GetItem looks up the inventory record for an order form.
func (s *Service) GetItem(ctx context.Context, in inbound.GetItemInput) (inbound.GetItemOutput, error) {
	item, err := s.inventory.Get(ctx, outbound.InventoryGetInput{ID: in.ID})
	if err != nil {
		return inbound.GetItemOutput{}, err
	}
	return inbound.GetItemOutput{Name: item.Name}, nil
}
```

### 4. 验证调用方向

```sh
gofmt -w internal/modules/order/application/query/service.go internal/modules/order/application/query/get_item.go
APP_ENV=local make check
APP_ENV=local make doctor
APP_ENV=local go run ./cmd/server
```

用另一个终端把数据写到库存服务，再通过订单服务读取。

```sh
url=http://127.0.0.1:8080
curl -fsS -w '\n' "$url/inventory.v1.InventoryService/Put" \
  -H 'Content-Type: application/json' -d '{"id":"sku-1","name":"sensor"}'
curl -fsS -w '\n' "$url/order.v1.OrderService/GetItem" \
  -H 'Content-Type: application/json' -d '{"id":"sku-1"}'
```

```text
{}
{"name":"sensor"}
```

把第二个请求改成不存在的 ID，预期返回 HTTP 404 和 `not_found`。在日志中可看到 `/order.v1.OrderService/GetItem` 和 `/inventory.v1.InventoryService/Get` 两个 Procedure。各自的请求 ID 独立生成。

切换到混合模式时，先启动库存进程，再启动 `server.mixed.yaml` 对应的 Server。重新执行上面的两次请求，代码和客户端地址都不用改。独立库存进程会打印 `InventoryService/Get` 日志。若独立进程也开启鉴权，请按[身份传递规则](#rpc-入口授权)配置受信的下游凭证。

## 部署方式

下表假设先创建 `order`，再创建 `inventory`。每个进程在独立终端运行。使用相同端口的 Server 配置只能同时选择一种。

| 方式 | 先启动 | 入口命令 |
| --- | --- | --- |
| 全本地 | 无 | `APP_ENV=local go run ./cmd/server` |
| 独立订单服务 | `APP_ENV=local go run ./cmd/inventory` | `APP_ENV=local go run ./cmd/order` |
| 混合 Server | `APP_ENV=local go run ./cmd/inventory` | `APP_ENV=local go run ./cmd/server -config configs/server.mixed.yaml` |
| 全远程 Server | 两个独立服务 | `APP_ENV=local go run ./cmd/server -config configs/server.remote.yaml` |
| 纯远程 Gateway | 两个独立服务 | `APP_ENV=local go run ./cmd/gateway` |

Server 默认使用 8080，Gateway 使用 8081。独立服务从 9001 起按创建顺序分配端口。Gateway 只允许远程路由。独立进程在 `clients` 中声明下游，Server 复用已有路由。保留配置里的 `# zetakit:modules` 和 `# zetakit:clients` 插入标记。

### 如何选择路由

- **Server** 读取 `modules`，为每个公开的模块提供客户端。`local` 加载业务实现，`remote` 将原 Procedure 转发到目标服务。只需要调用而不应公开的下游放进 `clients`。
- **Gateway** 只允许 `mode: remote` 的 `modules`，不接受 `clients`。内置转发器用 `X-ZetaKit-Relay` 标记一次转发，遇到重复转发会返回 `RPC forwarding loop`。应直接路由到提供业务实现的入口。
- **独立服务** 只公开当前模块，拒绝配置 `modules`。使用 `clients` 声明直接依赖，省略 `mode` 即按远程处理。缺少、重复或未声明的客户端会导致装配失败。

例如，只允许调用订单入口，库存通过内部客户端访问。把以下内容单独保存为 `configs/server.private.yaml`，先启动 `APP_ENV=local go run ./cmd/inventory`，再执行 `APP_ENV=local go run ./cmd/server -config configs/server.private.yaml`。以下配置仅用于本机演示。

```yaml
server:
  address: "127.0.0.1:8080"
modules:
  order:
    mode: local
clients:
  inventory:
    endpoint: http://127.0.0.1:9002
    timeout: 3s
```

此时直接向 9002 写入商品，再向 8080 调用 `OrderService/GetItem`。8080 上不挂载 `InventoryService`。CLI 更新标准配置时依赖 `# zetakit:modules` 和 `# zetakit:clients` 插入标记，应保留原缩进和位置。新增配置变体需自行维护。

### 运行时扩展

[启动装配](../cmd/zetakit/templates/project/internal/bootstrap/module.go.tmpl)加载配置，组装所选模块和 Fx 提供者。通过 `internal/bootstrap/extensions.go` 的 `Extensions` 扩展项目。每个进程独立装配，有外部依赖的提供者要按配置启用。

| 需要增加的能力 | Fx 注入方式 |
| --- | --- |
| 验证 Bearer 凭证 | 提供一个 `auth.Authenticator`，由 `auth.enabled` 决定是否使用 |
| 请求追踪 | 将 `connect.ServerInterceptor` 放入 `server_interceptors` 分组，执行位置见[入口授权](#rpc-入口授权) |
| 跨进程凭证和追踪 | 在 `client_interceptors` 分组提供 `clients.InterceptorFactory`，根据目标名和地址选取拦截器，不匹配时返回 `nil` |
| 就绪探测 | 向 `ready_checks` 分组提供 `bootstrap.ReadyCheck`，函数签名为 `func(context.Context) error` |

`/healthz` 返回 204。`/readyz` 在已启动且检查通过时返回 204，否则返回 503。就绪检查逐个执行，共用一秒的上下文期限，检查函数必须响应取消。没有自定义检查时，请另行验证下游 RPC。

启动配置支持 [TLS、服务发现与负载均衡](discovery.md#路由与选址)。运行时的日志级别可通过[本地文件或 Nacos](configuration.md)刷新。每条 RPC 的响应头含 `X-Request-ID`，可通过该 ID 定位 `request.completed` 日志。

## AI 开发指南

| 文件 | 如何维护 |
| --- | --- |
| [项目 AGENTS.md](../cmd/zetakit/templates/project/AGENTS.md.tmpl) 和 [.agent/](../cmd/zetakit/templates/project/.agent) | `init` 生成项目流程、Go 风格、Proto 权限、领域建模、用例和装配规范 |
| [模块 AGENTS.md](../cmd/zetakit/templates/inbound/AGENTS.md.tmpl) | `add module` 创建，`make generate` 按 Proto 同步 RPC、用例文件、端别和授权条件 |
| `.agent/modules/order.md` | 由团队补充数据来源、业务规则和验收方法，重新生成时保留手写内容 |

## 项目清单与锁文件

将 `zetakit.yaml` 和 `zetakit.lock` 一起提交。查看模块端口和调用关系时，只需读 `zetakit.yaml`。例如执行 `zetakit add client inventory --to order` 后，库存服务会出现在订单模块的 `clients` 中。

```yaml
version: 2
modules:
  order:
    port: 9001
    clients:
      - inventory
  inventory:
    port: 9002
```

用 `zetakit add module` 和 `zetakit add client` 同步创建代码、装配和运行配置。已生成服务的监听地址和下游地址由 `configs/` 控制。CLI 从 `go.mod` 中指向本地目录的 `replace github.com/ZetaMat-AI/zetakit` 识别本地开发模式，无需配置 `local`。

`zetakit.lock` 保存 `template_version` 和 `baseline`。CLI 用基线哈希识别手改文件，生成和升级时据此保护已有实现。不要编辑或忽略锁文件。丢失时请从版本控制恢复。

保留原始基线的旧版 v2 单文件项目可先用 `zetakit generate --dry-run` 查看变化。若 CLI 提示模板需要迁移，先走[升级流程](cli.md#升级已有项目)，否则运行 `zetakit generate`。CLI 沿用原有文件哈希。旧项目自带的 Dagger 检查也需要识别新格式，可通过下方升级补丁同步。v1 项目先走升级流程。

## 检查与升级

[CLI 参考](cli.md)提供各命令的参数、检查范围、常见错误和升级步骤。

| 命令 | 用途 |
| --- | --- |
| `zetakit version` | 查看 CLI 和模板版本 |
| `make lint` | 检查格式、Go 静态分析和 Proto 规范 |
| `make check` | 运行 lint、竞态测试、构建、架构检查、Fx 和依赖检查 |
| `make doctor` | 校验工具、生成物、模块依赖与各入口装配。只在可信项目中运行 |
| `dagger check` | 使用 Docker 和 Dagger 检查架构和 Fx。本地示例可分开运行 `dagger call architecture` 和 `dagger call --app-env=local fx` |

项目自带架构检查与 Fx 检查源码，规则可独立维护。Go 检查规则在 `.golangci.yml` 中，Makefile 固定了 golangci-lint 的版本。更多命令见[生成项目的 README 模板](../cmd/zetakit/templates/project/README.md.tmpl)。

新项目仅忽略测试二进制、覆盖率报告等本地产物。手写 `*_test.go` 随业务代码提交。`make generate` 可恢复本地 Proto 依赖和注解模块的权限测试，无法恢复手写断言。已有项目应检查 `.gitignore`，用 `git ls-files "*_test.go"` 核对已跟踪的测试。

升级前先更新 CLI，运行 `zetakit upgrade --dry-run` 预览，再用 `zetakit upgrade` 生成补丁与迁移说明。阅读 `zetakit-migration.md`，对非空补丁执行 `git apply --check zetakit-upgrade.patch`。手工核对冲突和 `api/proto/zetakit/v1/options.proto`，确认后再应用补丁、生成代码并运行检查。命令不会自动改写业务项目。

开发脚手架本身时，可从 ZetaKit 仓库运行 `go run ./cmd/zetakit`。若新项目目录内已有本地 `zetakit/` 源码，可在初始化时添加 `-local`。已有项目的本地依赖配置见[组件指南](components.md#在本地项目中使用)。
