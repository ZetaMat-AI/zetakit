# 服务注册与发现

[返回首页](../README.md) · [本地验证](#本地验证) · [Nacos 注册与订阅](#nacos-注册与订阅) · [路由与选址](#路由与选址) · [故障排查](#故障排查) · [已有项目](#已有项目) · [配置中心](configuration.md)

当前模板生成的项目默认关闭 `registry.enabled`。同进程的 `local` 模块直接通过 Connect 调用。远程模块默认连接固定的 `endpoint`，需要按服务名查找实例时才启用注册中心。

## 选择发现方式

| 方式 | 如何找到实例 | 能否注册本进程 |
| --- | --- | --- |
| 固定地址 | 在目标上写一个 `endpoint`，无需注册中心 | 无需注册 |
| `static` | 在 `registry.static` 指定每个服务的地址和权重 | 否 |
| `dns` | 用完整 SRV 名查询，按 `registry.dns_interval` 刷新，默认 30 秒 | 否 |
| `memory` | 进程内测试，生产者与消费者必须持有同一个 `*registry.Memory` | 是 |
| `nacos` | 订阅服务名，按命名空间 ID、分组和集群筛选 | 是，注册临时实例 |

注册与发现可分开使用。仅订阅时省略 `registry.register`。启用 `registry` 不会开启[配置中心](configuration.md)，也不会自动修改已有路由。修改启动配置需要重启对应进程。实例列表变化由订阅处理，无需再生成代码。

## 本地验证

以下示例从[首页的 shop 项目](../README.md#创建第一个服务)继续，先创建 `order`，再创建带 `Put` 和 `Get` 的 `inventory`。已创建库存模块时跳过添加命令。示例使用同机回环地址和内存存储，不依赖 Nacos。

在 `shop` 根目录打开第一个终端，启动库存服务。

```sh
zetakit add module inventory
APP_ENV=local go run ./cmd/inventory
```

此时 `configs/inventory.yaml` 的监听地址应为 `127.0.0.1:9002`。若创建顺序不同，以生成的地址为准，同步调整以下配置和验证命令。

将下列完整的 Gateway 配置保存为 `configs/gateway.static.yaml`。这个入口只转发库存模块，静态地址表中只有一个实例。

```yaml
server:
  address: "127.0.0.1:8081"
registry:
  enabled: true
  provider: static
  static:
    inventory:
      - endpoint: http://127.0.0.1:9002
        weight: 1
modules:
  inventory:
    mode: remote
    service: inventory
    balancer: round_robin
    timeout: 3s
    stream_timeout: 0s
```

在第二个终端进入 `shop`，校验启动参数和依赖关系，再启动网关。

```sh
APP_ENV=local go run ./cmd/gateway -config configs/gateway.static.yaml -check-fx
APP_ENV=local go run ./cmd/gateway -config configs/gateway.static.yaml
```

在第三个终端经 Gateway 写入，直接从库存服务读回同一条记录，核对实际路由。

```sh
curl -fsS -w '\n' http://127.0.0.1:8081/inventory.v1.InventoryService/Put \
  -H 'Content-Type: application/json' -d '{"id":"sku-1","name":"sensor"}'
curl -fsS -w '\n' http://127.0.0.1:9002/inventory.v1.InventoryService/Get \
  -H 'Content-Type: application/json' -d '{"id":"sku-1"}'
```

预期分别返回以下两行。重启库存服务会清空记录。多个示例实例的内存仓储彼此独立，测试负载均衡时应查看各进程的请求日志，或先接入共享存储。

```text
{}
{"id":"sku-1","name":"sensor"}
```

## Nacos 注册与订阅

下面在相同端口复用库存服务和 Gateway。先停掉上一节的两个进程。假设已有可用的同机 Nacos，确保 SDK 能访问其服务端口和 gRPC 端口。地址列表使用 `host:port` 格式，省略协议和路径。自定义命名空间填写 `registry.nacos.namespace` 的 ID。

在 `configs/inventory.yaml` 中替换 `registry` 段，注册名为 `inventory` 的实例。保留原有监听地址和 `clients` 等其他配置。

```yaml
registry:
  enabled: true
  provider: nacos
  nacos:
    servers: ["127.0.0.1:8848"]
    group: DEFAULT_GROUP
    cluster: DEFAULT
  register:
    name: inventory
    weight: 1
```

把上节的 `configs/gateway.static.yaml` 复制为 `configs/gateway.nacos.yaml`，只替换其中的 `registry` 段。Gateway 订阅的 `modules.inventory.service` 保持为 `inventory`，与库存服务的 `register.name` 一致。

```yaml
registry:
  enabled: true
  provider: nacos
  nacos:
    servers: ["127.0.0.1:8848"]
    group: DEFAULT_GROUP
    cluster: DEFAULT
```

需要鉴权时，在两个进程的部署环境中成对注入 `NACOS_USERNAME` 和 `NACOS_PASSWORD`。省略分组和集群时分别使用 `DEFAULT_GROUP` 和 `DEFAULT`。先启动库存服务，随后在另一个终端启动 Gateway。

```sh
APP_ENV=local go run ./cmd/inventory
```

```sh
APP_ENV=local go run ./cmd/gateway -config configs/gateway.nacos.yaml
```

在 Nacos 核对 `inventory` 的 IP、端口、分组、集群及健康状态，再重复[上节的读写请求](#本地验证)。在只有一个实例的测试环境中，停止库存进程后等待订阅更新，此时经网关的请求应得到 `Unavailable`。重启库存进程，待实例重新出现再验证写入。

### 生命周期与网络边界

- 每个进程共享一个[命名客户端](../cmd/zetakit/templates/project/internal/platform/discovery/directory.go.tmpl)。配置了 `register.name` 时，Fx 在监听成功并通过就绪检查后注册。注册失败会关闭监听并终止启动。正常退出时先标记未就绪，再注销并关闭服务。运行中的就绪状态变化不会自动触发重新注册。
- [Nacos 适配器](../contrib/nacos/client.go)将协议写入元数据 `zetakit.scheme`，缺省时按 HTTPS 解析。只选健康、启用、权重大于零、IP 和端口有效的实例。注册时权重为零按 1 提交，不能据此将实例下线。
- 非回环监听必须同时配置 `server.cert_file` 和 `server.key_file`。绑定 `0.0.0.0` 或 `[::]` 并注册时，用 `registry.register.advertise_ip` 指定消费者能到达的具体 IP，可使用 `${POD_IP}`。监听具体 IP 时，发布地址必须与它一致。
- 客户端通过系统信任根验证证书。实例用 IP 发布、证书用域名签发时，在远程目标配置 `server_name`。业务 RPC 的 TLS 设置只作用于业务连接。对外部署还需分别配置[入口认证与授权](scaffold.md#启用认证与授权)以及客户端到下游的身份传递。

## 路由与选址

| 生成项目中的位置 | 允许的目标 |
| --- | --- |
| Server 的 `modules` | `mode: local` 只接受这一个字段，`mode: remote` 使用固定地址或发现 |
| Gateway 的 `modules` | 只接受 `mode: remote`，不接受额外的 `clients` |
| 独立服务的 `clients` | 只配置已声明的下游，可省略 `mode`。例如 `zetakit add client inventory --to order` 后配置 `configs/order.yaml` 的 `clients.inventory` |
| Server 的 `clients` | 补充本地模块依赖且未在 `modules` 声明的下游。不会为这些客户端公开路由 |

[目标配置](../cmd/zetakit/templates/project/internal/platform/config/config.go.tmpl)中，远程调用需要从 `endpoint` 和 `service` 中选择一个。两者同时配置会被拒绝。

- `endpoint` 只包含协议、主机和可选端口。HTTP 仅接受回环 IP，例如 `http://127.0.0.1:9002`，`http://localhost:9002` 也会被拒绝。其他目标使用 HTTPS。
- `service` 要求 `registry.enabled: true`，不能等于本进程的注册名。只有按服务名发现时才能指定 `balancer`。默认 `round_robin` 逐个轮转，`weighted_round_robin` 按权重分配。静态列表中省略权重或设为零时按 1 处理。
- `timeout` 约束一元 RPC，默认 3 秒。流式 RPC 使用 `stream_timeout` 约束整个流的生命周期，默认 `0s`，由调用方的上下文控制。每个 RPC 只选一次实例，长流不切换实例，选址器不会自动重试。
- [DNS 发现](../registry/dns.go)使用完整 SRV 名作为 `service`，例如 `_grpc._tcp.inventory.default.svc.cluster.local`。选择最低可用优先级对应的记录，构建 HTTPS 地址。后续刷新失败时清空旧列表，下次刷新成功后恢复。
- CLI 只在当前配置已启用 Nacos 时为**新增**的远程模块或客户端写入 `service`。已有固定地址需逐项切换。保留主配置中的 `# zetakit:modules` 和 `# zetakit:clients` 插入标记。自定义配置变体中的路由由项目维护。

## 故障排查

| 现象 | 优先检查 |
| --- | --- |
| `service requires registry.enabled` | 在**调用方**实际加载的启动文件启用注册中心，或恢复固定 `endpoint` |
| `no static endpoints for inventory` | 对照 `modules.inventory.service` 与 `registry.static` 的键名，至少提供一个合法端点 |
| 启动检查通过，RPC 报 `no available instances` | `-check-fx` 不连接注册中心。首次快照允许为空，核对服务名、命名空间 ID、分组、集群、实例健康和协议 |
| `/readyz` 成功但下游不可达 | 默认探针只检查本进程已启动和已注册的 `ReadyCheck`。实际调用目标 RPC，按需在 `internal/bootstrap/extensions.go` 注册依赖检查 |
| 连接或证书校验失败 | 检查发布 IP 对调用方是否可达、元数据协议、证书信任链和 `server_name`。回环 IP 只适用于同一网络命名空间 |

## 已有项目

[registry.Registrar](../registry/registry.go) 负责注册和注销，`registry.Discovery` 提供一次查询和持续订阅。核心包不引入 Nacos SDK。当前源码的[项目模板](../cmd/zetakit/templates/project/go.mod.tmpl)默认依赖 ZetaKit `v1.7.1` 和 [contrib/nacos](../contrib/nacos/go.mod) `v0.1.0`。已有项目仅在使用 Nacos 时需要后者。

下面的函数返回已启动的发现客户端。应用在初始化时调用一次，把 `client.Connect` 传给生成的客户端构造函数，如 `inventoryv1connect.NewInventoryServiceClient(client.Connect)`。示例中的两个域名需要替换为真实服务地址。

```go
import (
	"context"
	"time"

	"github.com/ZetaMat-AI/zetakit/balancer"
	"github.com/ZetaMat-AI/zetakit/connectclient"
	"github.com/ZetaMat-AI/zetakit/registry"
)

func openInventory(ctx context.Context) (*connectclient.Discovered, error) {
	source, err := registry.NewStatic(
		registry.Instance{Name: "inventory", Endpoint: "https://inventory-a.example.com", Weight: 1},
		registry.Instance{Name: "inventory", Endpoint: "https://inventory-b.example.com", Weight: 3},
	)
	if err != nil {
		return nil, err
	}
	client, err := connectclient.NewDiscovered("inventory",
		connectclient.WithBalancer(balancer.Weighted),
		connectclient.WithUnaryTimeout(3*time.Second),
		connectclient.WithStreamTimeout(0),
	)
	if err != nil {
		return nil, err
	}
	if err := client.Start(ctx, source); err != nil {
		return nil, err
	}
	return client, nil
}
```

[`Start`](../connectclient/discovery.go) 等待首次快照，启动上下文的截止时间不会限制后续 RPC。每个实例复用独立的 HTTP/2 连接池，实例移除时只清理空闲连接。全部调用结束后执行 `client.Close()` 并处理错误。使用 `nacos.New` 作为发现源时，先关闭所有订阅，再关闭命名客户端。

自定义 `Watcher` 应先交付初始全量列表，后续也返回完整快照。临时故障由实现自行处理。`Next` 返回错误会终止当前订阅并清空端点。`Close` 必须能解除阻塞中的 `Next`。回调型 SDK 可用 [`registry.NewSubscription`](../registry/subscription.go) 合并重复更新。

在 ZetaKit 仓库根目录可分别检查核心包与独立适配器。若输出 `[no test files]`，该包只得到编译检查，实际注册与转发仍需按前文验证。

```sh
go test -race ./registry ./balancer ./connectclient
go -C contrib/nacos test -race ./...
```
