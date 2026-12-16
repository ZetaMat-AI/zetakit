# 配置中心

[返回首页](../README.md) · [服务注册与发现](discovery.md) · [配置源](../configcenter/source.go) · [快照](../configcenter/snapshot.go) · [Nacos 实现](../contrib/nacos/config.go)

此功能在开发版中提供。使用本地 CLI 的 `init -local` 和 `add module` 时，脚手架会生成启动配置和 Fx 生命周期钩子。已发布的 v1.2.0 不含此功能。

## 在生成项目中启用

`config_center.enabled` 和 `registry.enabled` 默认关闭，可以独立启用。每个进程读取一份运行时文档。以库存服务为例，先在 Nacos 默认命名空间、`DEFAULT_GROUP` 发布 Data ID 为 `inventory.yaml` 的 YAML 文档，内容只需一行。

```yaml
log_level: info
```

在本地启动配置中替换 `config_center` 段，再启动服务。需要鉴权时从进程环境注入 `NACOS_USERNAME` 和 `NACOS_PASSWORD`。自定义命名空间用 `nacos.namespace` 填写 ID。

```yaml
config_center:
  enabled: true
  provider: nacos
  watch: true
  nacos:
    servers: ["127.0.0.1:8848"]
    group: DEFAULT_GROUP
    data_id: inventory.yaml
```

- `watch: true` 订阅变更，默认每 30 秒重新读取一次，补偿漏掉的通知。用 `poll_interval` 调整周期。只在启动时加载一次可设 `watch: false` 并省略轮询周期。
- 首次加载或校验失败时启动中止。运行中读取失败会重试，校验失败保留上一份有效配置。文档必须完整，未知字段、多份 YAML 和不支持的日志级别都会被拒绝。
- 当前支持 `log_level` 的 `debug`、`info`、`warn`、`error`。监听地址、认证、路由和注册中心仍在本地配置，变更后重启进程。不要把完整的启动文件或密钥发布到运行时文档。

本地开发可将同一份运行时文档保存到 `configs/runtime/inventory.yaml`，改用文件轮询。路径相对进程工作目录。

```yaml
config_center:
  enabled: true
  provider: file
  file: configs/runtime/inventory.yaml
  watch: true
  poll_interval: 1s
```

## 在其他 Go 项目中使用

核心包只依赖标准库。调用方负责解码和校验，`Bind` 接管配置源，在初始化失败时关闭它。成功后由调用方保存并调用返回的停止函数。

```go
func start(ctx context.Context, settings *configcenter.Snapshot[Settings],
    decode func([]byte) (Settings, error),
) (func() error, error) {
    source, err := nacos.NewConfig("inventory.yaml",
        nacos.WithServers("127.0.0.1:8848"),
        nacos.WithGroup("DEFAULT_GROUP"),
        nacos.WithCredentials(os.Getenv("NACOS_USERNAME"), os.Getenv("NACOS_PASSWORD")),
    )
    if err != nil {
        return nil, err
    }
    return settings.Bind(ctx, source, decode,
        configcenter.WithWatch(),
        configcenter.WithPollInterval(30*time.Second),
        configcenter.WithErrorHandler(func(error) {
            slog.Error("configuration update failed")
        }),
    )
}
```

- 用 `configcenter.New(defaults)` 创建快照。一次业务操作只读一次 `settings.Current()`，其中的切片和映射也应视为只读。
- 在 Fx 的 `OnStart` 里调用 `start`，在 `OnStop` 调用停止函数。启动上下文的取消不会结束已建立的订阅。停止时先等待后台读取退出，再关闭客户端。
- 自定义源实现 `Load(context.Context) ([]byte, error)` 和 `Close() error`。支持推送的源再实现 `Watch(func()) error`，通知只表示文档可能变化。绑定会串行读取最新值，合并重复通知。使用 `errors.Is(err, configcenter.ErrLoad)` 区分读取失败和校验失败。
- 文件源使用 `configcenter.File(path)` 加 `WithPollInterval`。更新时先写临时文件再原子替换，避免读取写入中的内容。Nacos SDK 会维护本地缓存和日志，需限制目录权限，可用 `nacos.WithDirectory` 指定目录。
