# 配置中心

[返回首页](../README.md) · [本地文件](#在生成项目中启用) · [Nacos 配置](#改用-nacos) · [故障排查](#故障排查) · [独立使用](#在其他-go-项目中使用) · [服务注册与发现](discovery.md)

每个进程先从本地 YAML 读取启动参数，再按需绑定一份运行时文档。当前模板生成的项目已包含两种配置源和 Fx 生命周期钩子。`config_center.enabled` 与 `registry.enabled` 默认都为 `false`，可以分别启用。

| 配置 | 读取时机 | 管理的内容 |
| --- | --- | --- |
| 启动文件，如 `configs/server.yaml` | 启动时，从 `-config` 指定的文件或默认的 `configs/<入口名>.yaml` 加载 | 监听地址、证书、认证、语言、路由、注册中心和配置源 |
| 运行时文档，如 `configs/runtime/server.yaml` | 启用后在启动时读取，开启 `watch` 后继续刷新 | 模板只支持 `log_level`，每次读取整份文档，替换上一次的有效值 |

两种文件都要求单份非空 YAML 文档，拒绝未知字段。启动文件改动需要重启。启用配置中心后，运行时文档必须提供 `log_level`，允许 `debug`、`info`、`warn`、`error`，不区分大小写。关闭配置中心时，脚手架的结构化日志级别是 `info`。

## 在生成项目中启用

在[首页创建的 shop 项目](../README.md#创建第一个服务)根目录操作。先停止占用 8080 端口的示例进程。本地文件示例只需要默认的 `order` 模块。

先在进程工作目录下创建运行时文件。相对路径从该目录开始解析。

```sh
mkdir -p configs/runtime
printf 'log_level: info\n' > configs/runtime/server.yaml
```

将下面的启动配置保存为 `configs/server.file.yaml`。如果订单模块已依赖库存，沿用当前 `configs/server.yaml` 的整个 `modules` 和所需的 `clients` 配置。

```yaml
server:
  address: "127.0.0.1:8080"
modules:
  order:
    mode: local
config_center:
  enabled: true
  provider: file
  file: configs/runtime/server.yaml
  watch: true
  poll_interval: 1s
```

先校验启动文件和 Fx 依赖图，然后在同一终端启动 Server。`-check-fx` 不执行 Fx 启动钩子，运行时文件缺失、Nacos 不可用等问题要在实际启动时验证。

```sh
APP_ENV=local go run ./cmd/server -config configs/server.file.yaml -check-fx
APP_ENV=local go run ./cmd/server -config configs/server.file.yaml
```

在另一个终端进入 `shop` 根目录，调用一次写入接口。

```sh
curl -fsS -w '\n' http://127.0.0.1:8080/order.v1.OrderService/Put \
  -H 'Content-Type: application/json' -d '{"id":"001","name":"sample"}'
```

写入成功会返回 `{}`，服务端打印一条 INFO 级别的 `request.completed`。用同目录的临时文件原子替换配置，避免读取尚未写完的文档。

```sh
printf 'log_level: warn\n' > configs/runtime/server.next
mv configs/runtime/server.next configs/runtime/server.yaml
```

等一个轮询周期后重复同一请求。响应仍为 `{}`，成功请求的 INFO 日志被过滤。把 `warn` 改回 `info`，用相同方式替换并再次请求，即可看到日志恢复。观察的是应用请求日志，Fx 自身的日志不受这一配置控制。

## 改用 Nacos

若已有可用的 Nacos，在目标命名空间的 `DEFAULT_GROUP` 中准备 Data ID 为 `server.yaml` 的文档。文档内容只有运行时参数。

```yaml
log_level: info
```

把本地启动文件的 `config_center` 整段替换为以下配置，重启 Server。这里假设 Nacos 在本机，远程环境使用相应的 `host:port`。切换配置源不会开启服务注册。

```yaml
config_center:
  enabled: true
  provider: nacos
  watch: true
  nacos:
    servers: ["127.0.0.1:8848"]
    group: DEFAULT_GROUP
    data_id: server.yaml
```

- `config_center.nacos.servers` 至少有一个地址，不带协议和路径。自定义命名空间将 ID 填入 `config_center.nacos.namespace`。省略分组时使用 `DEFAULT_GROUP`。
- 生成的 Server 各配置默认使用 `server.yaml`，Gateway 使用 `gateway.yaml`，独立库存进程使用 `inventory.yaml`。同进程内的模块共享该进程的快照。
- 需要鉴权时通过部署环境成对注入 `NACOS_USERNAME` 和 `NACOS_PASSWORD`。脚手架中的命名客户端和配置客户端分别创建，读取相同的两个环境变量。运行时文档不要存放密钥。
- [Nacos 适配器](../contrib/nacos/options.go)默认在 `os.UserCacheDir()` 下的 `zetakit/nacos` 保存 SDK 日志和缓存，确保运行用户能写入并限制目录访问。配置客户端禁用了 SDK 的本地快照回退。

### 刷新与失败处理

| 本地启动设置 | 文件源 | Nacos 源 |
| --- | --- | --- |
| `watch: false` 或省略 `watch` | 启动时读取一次 | 启动时读取一次 |
| `watch: true`，省略 `poll_interval` 或设为 `0s` | 每秒重新读取 | 订阅变更通知，每 30 秒额外读取一次 |
| `watch: true`，显式指定正数周期 | 按指定周期轮询 | 保留通知订阅，按指定周期补读 |

生成的启动文件预填了 `watch: true`。关闭监听时应省略 `poll_interval` 或设为 `0s`。周期不允许为负。

首次打开、订阅、读取或校验失败时，进程启动失败。运行中只有通过校验的新值才能替换快照。文件读取失败会在下一次轮询重试。Nacos 订阅模式下，读取失败还会从 1 秒开始退避重试，最长 30 秒。内容校验失败时，相同字节不会反复解码或报警，修正内容后再发布。

## 故障排查

| 现象 | 检查方式 |
| --- | --- |
| `config_center: cannot open source` | 检查 Nacos 客户端初始化、环境变量是否成对提供、SDK 目录能否访问 |
| `config_center: initial load or validation failed` | 对照进程工作目录确认文件路径，或核对 Nacos 的命名空间 ID、分组、Data ID、网络和权限。确认文档中只有支持的字段 |
| `configuration read failed, keeping previous settings` | 来源读取失败。检查文件权限、Nacos 可用性及连接，恢复后观察下一次读取 |
| `configuration update rejected, keeping previous settings` | 文档已读到但未通过校验。修正 YAML、未知字段或不支持的日志级别 |
| 配置变更后没有生效 | 确认当前进程加载的 `-config`、`watch` 和实际文档。修改监听端口或路由需要重启相应进程 |

新增可动态更新的业务参数时，修改生成项目的 [`config.Runtime` 和 `Validate`](../cmd/zetakit/templates/project/internal/platform/config/center.go.tmpl)，再让消费者从 Fx 注入的 `*configcenter.Snapshot[config.Runtime]` 读取。每次操作只读一次 `Current()`，同一操作中的所有判断使用同一版本。扩展前确认新旧进程都能读取发布的文档，严格解码会拒绝未知字段。

## 在其他 Go 项目中使用

[configcenter](../configcenter) 只依赖标准库。要使用 Nacos，再引入独立的 [contrib/nacos](../contrib/nacos) 模块。当前源码的[项目模板](../cmd/zetakit/templates/project/go.mod.tmpl)已声明核心模块 `v1.7.1` 和适配器 `v0.1.0`。以下代码适用于已有项目，`Settings` 和整份文档的解码校验函数由应用提供。

```go
import (
	"context"
	"log/slog"
	"os"
	"time"

	"github.com/ZetaMat-AI/zetakit/configcenter"
	"github.com/ZetaMat-AI/zetakit/contrib/nacos"
)

func start[Settings any](
	ctx context.Context,
	settings *configcenter.Snapshot[Settings],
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

用 [`configcenter.New(defaults)`](../configcenter/snapshot.go) 创建快照。每个快照只绑定一个源，返回值及其中的切片和映射均按只读数据处理。

- `Bind` 同步完成首次读取与校验，接管配置源并在初始化失败时关闭它。成功后保存返回的停止函数，在退出时调用并处理错误。取消启动上下文不会停止已建立的订阅。
- 自定义[配置源](../configcenter/source.go)实现 `Load(context.Context) ([]byte, error)` 和 `Close() error`。能推送通知的源再实现 `Watch(func()) error`。通知可合并，后台任务按顺序读取最新文档。错误回调可用 `errors.Is(err, configcenter.ErrLoad)` 识别来源读取失败，避免直接记录可能含敏感内容的原始错误。
- 文件源使用 `configcenter.File(path)` 和 `WithPollInterval`，省略 `WithWatch()`。直接使用 Go API 时，`WithPollInterval(0)` 关闭轮询。上表的默认周期由[生成项目的配置校验](../cmd/zetakit/templates/project/internal/platform/config/center.go.tmpl)填入。
