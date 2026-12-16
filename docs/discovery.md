# 服务注册与发现

[返回首页](../README.md) · [注册接口](../registry/registry.go) · [连接与选址](../connectclient/discovery.go) · [Nacos 独立模块](../contrib/nacos) · [配置中心](configuration.md)

当前开发版包含两个 Go 模块。使用本地源码时，将 ZetaKit 放在待初始化项目的 `zetakit/` 下，在项目根目录运行 `go run -C zetakit ./cmd/zetakit init -dir .. -module example.com/shop -local`。核心模块和 `contrib/nacos` 都会使用本地替换。已发布的 v1.2.0 不含这些功能。

## 服务注册与发现

默认 `registry.enabled: false`，本地模块仍走进程内调用，远程模块使用固定 `endpoint`。按进程启用注册中心。命名客户端由 Fx 管理，同一进程内共享。注册和订阅使用同一套 Nacos 地址、命名空间 ID、分组和集群。

下面的库存服务在本地监听 9002。把这段配置合并到 `configs/inventory.yaml`，替换已有的同名字段。

```yaml
server:
  address: "127.0.0.1:9002"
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

Gateway 只订阅库存服务，省略 `registry.register`。在 Gateway 的 YAML 中保留自己的监听地址，把目标的 `endpoint` 替换为 `service`。

```yaml
registry:
  enabled: true
  provider: nacos
  nacos:
    servers: ["127.0.0.1:8848"]
modules:
  inventory:
    mode: remote
    service: inventory
    balancer: round_robin
    timeout: 3s
    stream_timeout: 0s
  # zetakit:modules
```

- 独立订单服务使用 `clients.inventory.service`，省略 `mode`。只声明实际调用的下游。Server 和 Gateway 使用 `modules`，只有 `remote` 支持服务发现。启用 Nacos 后新增的远程路由和客户端默认使用服务名，已存在的固定地址保留。
- 选择 `round_robin` 或 `weighted_round_robin`。每次调用选一次实例，长流保持原连接。空列表返回 `Unavailable`，不会自动重试。订阅只更新已声明服务的实例，无法自动新增路由或权限。
- Nacos 鉴权从进程环境读取 `NACOS_USERNAME` 和 `NACOS_PASSWORD`。自定义命名空间填写 `registry.nacos.namespace` 的 ID。确认 SDK 能访问 Nacos 服务端口和对应 gRPC 端口。示例使用同机回环地址。
- 跨主机服务需填写 `server.cert_file`、`server.key_file`，绑定 `0.0.0.0` 时必须提供 `registry.register.advertise_ip`，可填 `${POD_IP}`。客户端按系统信任根验证证书，若证书使用域名，在目标设置 `server_name`。对外服务另需配置认证和访问范围。

| 提供者 | 可注册 | 适用场景 |
| --- | --- | --- |
| `nacos` | 是 | 临时实例注册，订阅健康、启用且权重大于零的实例 |
| `memory` | 是 | 进程内测试，必须共享同一个注册中心实例 |
| `static` | 否 | 在 YAML 的 `registry.static.<服务名>` 声明多条 `endpoint` 和 `weight` |
| `dns` | 否 | `service` 填完整 SRV 名，如 `_grpc._tcp.inventory.default.svc.cluster.local`，按 `registry.dns_interval` 刷新，默认 30 秒，使用 HTTPS |

仅发现的提供者应删除 `register` 段。修改 YAML 后重启相应进程，Nacos 实例变化由订阅自动同步。

## 已有项目

`registry.Registrar` 负责注册和注销，`registry.Discovery` 提供一次查询和持续订阅。应用可以只依赖其中一个接口。单独使用 ZetaKit 核心包不会引入 Nacos SDK。生成的项目内置 Nacos 适配器，关闭时不连接命名服务。

下面的代码放在应用的资源管理逻辑中。独立使用时调用方负责结束订阅，生成项目已经在 Fx 中完成。

```go
source, err := registry.NewStatic(
    registry.Instance{Name: "inventory", Endpoint: "https://inventory-a.example.com", Weight: 1},
    registry.Instance{Name: "inventory", Endpoint: "https://inventory-b.example.com", Weight: 3},
)
if err != nil {
    return err
}
client, err := connectclient.NewDiscovered("inventory",
    connectclient.WithBalancer(balancer.Weighted),
    connectclient.WithUnaryTimeout(3*time.Second),
    connectclient.WithStreamTimeout(0),
)
if err != nil {
    return err
}
if err := client.Start(ctx, source); err != nil {
    return err
}
defer client.Close()
inventory := inventoryv1connect.NewInventoryServiceClient(client.Connect)
```

把 `inventory` 注入实际使用它的组件，确保上述资源在所有调用完成后才关闭。每个实例独立复用连接池。移除实例只清理空闲连接，新请求从更新后的列表选择。实现自定义 `Watcher` 时先返回初始全量列表，再按变更返回完整快照。临时故障应在实现内处理，`Next` 返回错误会终止这次订阅并清空端点。

## 本地验证

```sh
go test -race ./registry ./balancer ./connectclient
go -C contrib/nacos test -race ./...
```
