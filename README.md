# ZetaKit

ZetaKit 是一组可以按需导入的 Go 组件。模块路径为 `github.com/ZetaMat-AI/zetakit`，需要 Go 1.27 或更高版本。

## 项目脚手架

生成的项目用 `make lint` 检查 Go 规范，`make check` 自动包含该步骤。`init` 生成 `.golangci.yml`，工具版本在生成的 Makefile 中固定，通过 `go run` 运行，工具依赖与业务模块隔离。

执行 `go install github.com/ZetaMat-AI/zetakit/cmd/zetakit@v1.2.0` 安装 CLI。也可在本仓库根目录用 `go run ./cmd/zetakit`。新项目使用 Go 1.27，添加模块需要 Buf CLI。

```sh
zetakit init -module example.com/shop -dir shop
cd shop
zetakit add module order
zetakit add module inventory
go run ./cmd/server -check-fx
go run ./cmd/server
```

`init` 生成空 Server、纯远程 Gateway、Echo 与 Connect 挂载、Fx 启停、配置校验、客户端连接管理和 Buf 配置。默认使用已发布的 ZetaKit，目标目录内已有本地 `zetakit/` 仓库时可加 `-local`。两个命令都会执行 `go mod tidy`。

项目自带 `Makefile` 和调用 Make 的 `justfile`。用 `make help` 或 `just --list` 查看命令。AI 开发指令随脚手架一起生成。

| 命令 | 输出与维护方式 |
| --- | --- |
| `zetakit init` | [项目 AGENTS.md](cmd/zetakit/templates/project/AGENTS.md.tmpl) 指引 AI 定位任务。[.agent/](cmd/zetakit/templates/project/.agent) 提供开发入口、代码规范、Proto 与权限、领域模型、用例、装配指南 |
| `zetakit add module order` | 生成 `internal/modules/order/AGENTS.md` 和 `.agent/modules/order.md`。前者按 RPC 列出实现路径、权限和验证步骤，后者留给团队记录业务规则 |
| `make generate` | 从已注解的 Proto 更新[模块指令](cmd/zetakit/templates/inbound/AGENTS.md.tmpl)。保留团队的业务说明和已有未受管的模块指令。手改受管文件会触发冲突检查 |

`init` 为新项目生成 `.gitignore`，本地测试源码 `*_test.go`、测试二进制和覆盖率报告默认不提交。目标目录已有 `.gitignore` 时保留原文件，需核对忽略规则。新克隆的项目可用 `make generate` 恢复注解模块的权限测试，`doctor` 允许缺少本地测试文件。

新模块的用例文件只在缺失时生成。已有项目先用 `zetakit upgrade --dry-run` 检查模板差异，审核后手动合并项目级指南。

`add module` 生成独立入口、Proto、Go 客户端、读写用例、端口和适配器，注册本地与远程路由。只对当前模块执行 Buf，保留原有业务代码及手写配置。保留配置中的 `# zetakit:modules` 插入位置，不手改 `modules.gen.go`。重复名称和被手改的注册表会阻止生成。

| 运行方式 | 命令 |
| --- | --- |
| 全本地 | `go run ./cmd/server` |
| 独立服务 | 分别运行 `go run ./cmd/order` 和 `go run ./cmd/inventory` |
| 纯远程 Gateway | 启动两个独立服务后运行 `go run ./cmd/gateway` |
| 混合 Server | 启动 inventory 后运行 `go run ./cmd/server -config configs/server.mixed.yaml` |
| 全远程 Server | 启动两个独立服务后运行 `go run ./cmd/server -config configs/server.remote.yaml` |

每个模块提供一个 `command.Service` 和一个 `query.Service`。入站小接口按读写组合为 `inbound.Queries` 和 `inbound.Commands`。Handler 只注入这两个组合接口，新增用例时在对应服务上增加方法。

初始查询服务只依赖 `outbound.Reader`，写入服务只依赖 `outbound.Writer`。`outbound.Store` 组合这两个接口。Fx 将同一个内存仓储实例绑定到两个端口，写入后可立即查询。

每个模块的 `application/permission` 包含独立的读写权限码、操作策略和可运行的授权测试。初始业务使用进程内存和回环监听，默认允许匿名调用。生产部署前需替换存储、接入可信身份并在用例执行权限校验。

## 从 Proto 增加一个 RPC

新模块已经导入 [zetakit/v1/options.proto](cmd/zetakit/templates/project/api/proto/zetakit/v1/options.proto.tmpl)。例如在材料服务中增加查询，在 service 内声明方法，在 service 外定义对应消息。

```proto
// 只声明一次。现有和新增方法默认继承，方法可以单独关闭继承。
option (zetakit.v1.allow) = {audience: "staff" has: "material:admin"};

rpc GetDetail(GetDetailRequest) returns (GetDetailResponse) {
  option (zetakit.v1.method) = {
    operation: QUERY
    permission: {
      rules: [
        {audience: "consumer" authenticated: true},
        {audience: "staff" has: "material:record:read"}
      ]
    }
  };
}
```

在认证器中用 `identity.New(subject, codes...).WithAudience(audience)` 绑定已验证的身份和端别。名称由项目定义，按大小写精确匹配。不要从调用方自报的请求头读取端别。示例中 C 端登录后可查询，B 端需要读取权限或服务级授权。入口校验通过后，用例仍需检查记录归属和租户范围。

每个 RPC 必须声明一个 `permission` 模式。所有端共用同一规则时可以直接写 `permission: {has: "material:record:read"}`。

| 模式 | 条件 |
| --- | --- |
| `has`、`any`、`all` | 分别要求一个指定权限、列表中的任一权限或全部权限 |
| `authenticated: true` | 已登录 |
| `public: true` | 允许匿名访问 |
| `rules` | 按端别选择上述非公开模式，每个端别只写一条 |

只允许一个端别时，用 `audience` 搭配 `has`、`any`、`all` 或 `authenticated: true`，等价于一条 `rules`。端别不能为空，也不能与 `rules` 或 `public` 混用。

```proto
rpc Delete(DeleteRequest) returns (DeleteResponse) {
  option (zetakit.v1.method) = {
    operation: COMMAND
    permission: {
      audience: "staff"
      has: "material:record:delete"
      inherit: false
    }
  };
}
```

`(zetakit.v1.allow)` 必须同时限定端别和权限。默认或显式 `inherit: true` 时，满足任一服务级授权或该方法的规则即可访问。`inherit: false` 只关闭当前方法对服务授权的继承，也可与多端 `rules` 或无端别的权限组合。此例中，仅有 `material:admin` 不能删除，必须由 `staff` 持有 `material:record:delete`。

公开访问适用于该方法的全部协议。Gateway 对 Connect、gRPC、gRPC-Web 使用同一份策略。需要内部 gRPC 免用户鉴权时，可以将 Gateway 和业务服务分别部署，在 Gateway 注入 `auth.Authenticator` 并开启 `auth.enabled`。只有在网络访问受控、无需用户级授权的独立进程上，才考虑关闭该开关。关闭会放开该进程的所有协议和方法。不要把内部服务直接暴露给外部调用方。

已有项目先更新 ZetaKit CLI 并审核 `zetakit upgrade` 补丁，同步 `api/proto/zetakit/v1/options.proto` 后执行 `make generate`。已有 `rules` 仍然可用。使用端别规则需要带 `identity.Audience` 的 ZetaKit。若本地仓库位于相邻目录，可用 `go mod edit -replace github.com/ZetaMat-AI/zetakit=../zetakit` 和 `go mod tidy` 切换依赖。

1. 用 `QUERY` 声明只读方法，用 `COMMAND` 声明有写入或外部副作用的方法。
2. 执行 `make generate`。检查 `ports/inbound` 中的 Go 输入、输出、小接口和组合接口。空响应在用例中只返回 `error`。Connect Handler、权限策略、方法映射和 `internal/bootstrap/<模块>/inbound.gen.go` 会同步更新。
3. 打开 `internal/modules/<模块>/application/query/get_detail.go`，保留授权检查，实现查询。写方法在 `application/command`。新骨架在实现前返回 `FailedPrecondition`。仓储、领域规则、事务、资源级授权和业务测试由开发者维护。新依赖在 `service.go` 和 `internal/bootstrap/<模块>/module.go` 装配。
4. 运行 `make check` 和 `make doctor`。有 `Code generated` 标记的文件禁止手改。用例文件只在缺失时创建，变更签名、改名、删除方法或切换读写侧后，需自行迁移旧实现与测试。

未使用注解的已有服务保持手写模式。整个服务启用注解后，生成器只支持同模块 v1 下的顶层扁平标量消息和一元 RPC。流式方法、嵌套消息、枚举、列表、映射、oneof 和显式 optional 会报错。已有项目先备份并迁移定制过的入站文件，使用 `zetakit generate --dry-run` 检查冲突。生成器会拒绝覆盖手改的受管文件。

## 客户端和工程检查

```sh
zetakit add client inventory --to order --dry-run
zetakit add client inventory --to order
make generate
zetakit doctor
make check
dagger check
zetakit version
zetakit upgrade --dry-run
```

`add client` 注册调用方的直接依赖，每个下游只需声明一次。契约变化后执行 `make generate`，由 Buf 生成 Go 契约，再由 `zetakit generate` 扫描 Proto，同步简单一元方法的小接口、组合接口、Connect 适配器和 Fx 装配。复杂消息和流式方法需自行映射。独立进程在 `clients` 配置下游，Server 复用已有路由，纯 Gateway 只接受远程路由。

每个新项目包含独立检查源码和 Dagger 模块。`make check` 扫描全部 Fx 入口和配置变体。默认开启请求日志、请求 ID 和就绪探针，认证默认关闭。在生成项目的 `internal/bootstrap/extensions.go` 注入认证实现和观测扩展。

将 `zetakit.yaml` 纳入版本控制。新增模块和客户端均可使用 `--dry-run`。升级命令仅生成补丁和迁移说明，手改文件需单独核对。预检补丁后由开发者决定是否手动应用。参见[项目指南模板](cmd/zetakit/templates/project/README.md.tmpl)。

## 组件

| 包 | 什么时候用 |
| --- | --- |
| [apperr](apperr/error.go) | 定义错误类别、业务码和公开消息，保留内部错误链。仅依赖标准库。 |
| [httperr](httperr/echo.go) | 在 Echo v5 统一将应用错误转换为 HTTP 状态和 JSON 响应。 |
| [httpjson](httpjson/result.go) | 用泛型 `Result[T]` 传递 `code`、`msg` 和 `data`，可为 Echo v5 配置统一响应。 |
| [httpserver](httpserver/server.go) | 启动和停止 `net/http` 服务，按需开启 HTTP/2 和 TLS。 |
| [requestid](requestid/requestid.go) | 为每个请求生成本地 ID，通过 Context 传递。 |
| [logging](logging/logger.go) | 创建使用字段白名单的 JSON 日志，关联请求、追踪和耗时。 |
| [connectclient](connectclient/client.go) | 创建进程内或远程 gRPC 客户端，为并发的一元调用隔离元数据。 |
| [connectserver](connectserver/echo.go) | 将已注册的 Connect 服务挂载到 Echo v5，保留精确方法路径和服务级兜底路由。 |
| [connecterr](connecterr/connect.go) | 在服务边界转换应用错误与 Connect 状态码，避免对外暴露下游错误详情。 |
| [set](set/interface.go) | 对可比较的值去重、求并集、交集和差集。并发读写用 [SyncSet](set/sync_set.go)。 |
| [ipset](ipset/set.go) | 匹配 IPv4、IPv6 和 CIDR。先完成配置，再共享给多个协程读取。 |
| [jwt](jwt/verifier.go) | 用 HMAC 或 RS256 验签，返回带类型的 Claims，支持设置签发方、受众、密钥 ID 和时钟偏差。 |
| [identity](identity/policy.go) | 将已验证主体绑定到上下文，按精确权限码组合 `Any` 和 `All`。 |
| [aggregate](aggregate/root.go) | 保存聚合 ID、已提交版本和待提交的领域事件，供业务类型组合使用。 |
| [event](event/dispatcher.go) | 分发事务内事件和提交后通知，提供可选的 [Event Store 接口与回放](event/store.go)。 |
| [messaging](messaging/message.go) | 用统一消息契约封装发送、消费和 Outbox 转发，适配器由调用方提供。 |

`aggregate`、`event`、`set`、`ipset`、`identity` 和 `messaging` 只依赖标准库和本模块的基础包。使用它们无需启动 RPC 服务、消息队列或数据库。

## 运行第一个查询

在本目录运行[通讯录示例](examples/lookup/main.go)。服务和客户端运行在同一进程，无需启动其他服务或生成代码。

```sh
go run ./examples/lookup
```

```text
42 Ada
99 not_found USER_NOT_FOUND not found
```

第一次查询返回用户名。第二次查询找不到用户，客户端识别出业务码 `USER_NOT_FOUND`，并用 `apperr.Classify` 取得类别 `not_found` 和本地固定消息 `not found`。

## 自定义业务错误

应用层用 `WithCode` 区分同一类别下的不同错误。只传入经过审查的固定文案。

```go
const userNotFound = "USER_NOT_FOUND"

var ErrUserNotFound = apperr.New(
    apperr.NotFound, "user not found", apperr.WithCode(userNotFound),
)
```

直接返回 `ErrUserNotFound`，有内部原因时返回 `ErrUserNotFound.Wrap(cause)`。`Wrap(nil)` 返回 `nil`。本地用 `errors.Is(err, ErrUserNotFound)` 判断，也可以用 `errors.AsType[*apperr.Error](err)` 取出错误，读取 `Kind()`、`Code()` 和 `Message()`。

### 统一 JSON 响应

[httpjson](httpjson/echo.go) 将成功和失败响应一起接入 Echo。项目提供成功码、成功文案和错误映射。已有的 `Result[T]` 会原样输出，`data` 为 nil 时保留 `null`。

```go
var cfg echo.Config
httpjson.ConfigureEcho(&cfg, "OK", "成功", func(_ *echo.Context, err error) httpjson.Failure {
    if errors.Is(err, ErrUserNotFound) {
        return httpjson.NewFailure(http.StatusOK, userNotFound, "用户不存在")
    }
    if status := echo.StatusCode(err); status >= 400 && status < 500 {
        return httpjson.NewFailure(status, "REQUEST_ERROR", "请求错误")
    }
    return httpjson.NewFailure(http.StatusInternalServerError, "INTERNAL", "服务异常")
})
router := echo.NewWithConfig(cfg)
router.GET("/users", func(c *echo.Context) error {
    return c.JSON(http.StatusOK, []string{"alice"})
})
```

上例返回 `{"code":"OK","msg":"成功","data":["alice"]}`。失败时直接 `return err`，映射函数负责生成公开错误。也可独立使用 `httpjson.New("OK", "成功", data)` 构造带类型的响应。预编码的 JSON、文件和原生 RPC 不经过 Echo 的 JSON 序列化器。

### 仅转换 HTTP 错误

需要保留原始成功响应时，导入 `github.com/ZetaMat-AI/zetakit/httperr`，在创建路由器时注册一次。它和 `httpjson.ConfigureEcho` 分别设置 `HTTPErrorHandler`，同一路由器选一种。

```go
router := echo.NewWithConfig(echo.Config{
    HTTPErrorHandler: httperr.EchoHandler(httperr.WithChallenge("Bearer")),
})
router.GET("/users/99", func(*echo.Context) error {
    return ErrUserNotFound
})
```

访问 `GET /users/99` 会收到 HTTP 404 和 `{"code":"USER_NOT_FOUND","message":"user not found"}`。业务码和消息都会公开，请使用固定值。未指定业务码时使用错误类别。内部或未知错误统一返回 HTTP 500 和 `{"code":"internal","message":"internal error"}`。

`httperr.EchoHandler()` 默认不设置认证头。上例的 `WithChallenge("Bearer")` 会在应用返回 `apperr.Unauthenticated` 时设置 `WWW-Authenticate: Bearer`。Echo 原生路由错误仍由 Echo 处理。

### Connect 和 gRPC

跨服务传递业务码时，两端用同一域名和业务码表创建 [Mapper](connecterr/detail.go)。

```go
var mapper = connecterr.NewMapper("directory.example", map[string]apperr.Kind{
    userNotFound: apperr.NotFound,
})
```

服务端注册一次[错误拦截器](connecterr/interceptor.go)，Handler 直接返回应用错误。只需要协议状态时用 `connecterr.Interceptor()`，需要业务码时用 `mapper.Interceptor()`。二选一，Handler 无需再调用 `ToConnect`。有诊断和鉴权时按下列顺序注册，诊断层才能记录鉴权失败等错误的最终协议状态。

```go
server := connect.NewServer(diagnostics, mapper.Interceptor(), authorize)
```

客户端用 `apperr.IsCode(mapper.FromConnect(err), userNotFound)` 判断。业务码通过 `google.rpc.ErrorInfo.reason` 传输，需匹配 `^[A-Z][A-Z0-9_]{1,61}[A-Z0-9]$`。域名、业务码与状态必须匹配。未注册、无效或重复的详情会被忽略，客户端使用本地固定文案。

## 在本地项目中使用

假设调用方和 `zetakit` 位于同一父目录。在调用方的模块根目录运行以下命令，按实际目录调整相对路径。

```sh
go mod edit -require=github.com/ZetaMat-AI/zetakit@v0.0.0
go mod edit -replace=github.com/ZetaMat-AI/zetakit=../zetakit
```

在代码中导入需要的包，例如 `github.com/ZetaMat-AI/zetakit/connectclient`，再执行 `go mod tidy`。`v0.0.0` 用于本地替换。应用层和协议适配器要导入同一个 `apperr` 包，确保能识别同一错误类型。

## 把 Connect 服务挂载到 Echo

导入 `github.com/ZetaMat-AI/zetakit/connectserver`。先在同一个 `*connect.Server` 上注册各服务，再在监听端口前挂载一次。

```go
router := echo.New()
server := connect.NewServer(mapper.Interceptor())
directoryv1connect.RegisterDirectoryServiceHandler(server, handler)
connectserver.MountEcho(router, server)
```

示例中的 `directoryv1connect` 和 `handler` 分别代表项目生成的服务包和实现。普通 HTTP 路由仍在 `router` 上注册。调用方负责监听端口，为标准 gRPC 启用 HTTP/2，并在停机时关闭服务。

`MountEcho` 透传 `connecthttp.Option`。省略选项时使用 Connect 的默认值。要限制每条入站消息的大小，可将上面的挂载调用改为 `connectserver.MountEcho(router, server, connecthttp.WithReadMaxBytes(maxRequestBytes))`，其中 `maxRequestBytes` 的单位是字节。

挂载时按注册的 RPC 类型处理 HTTP 读写期限。服务端流保留读取单条请求的期限，解除响应写入期限。客户端流和双向流解除两者。普通 HTTP、一元 RPC、未知方法和读取请求头的期限保持不变。处理长流时检查 `ctx.Done()`，在调用方取消或截止时释放资源。

该行为依赖 `http.ResponseController`。自定义响应包装器应提供 `Unwrap() http.ResponseWriter`，否则底层读写期限可能仍然生效。直接使用 `connecthttp.Mount` 时需自行配置服务端期限。

## 启停 HTTP 服务

[httpserver.New](httpserver/server.go) 接受任意 `http.Handler`，可直接传入前面的 Echo 路由器。构造时不监听端口。默认监听地址为 `127.0.0.1:8080`，默认启用 HTTP/1.1，读请求头超时 5 秒、读写各 15 秒、空闲超时 1 分钟。可以通过 [Option](httpserver/options.go) 分别调整。

```go
srv, err := httpserver.New(router,
    httpserver.WithAddr("127.0.0.1:8080"),
    httpserver.WithHTTP2(),
    httpserver.WithErrorHandler(onServeError),
)
if err != nil {
    return err
}
lc.Append(fx.Hook{OnStart: srv.Start, OnStop: srv.Shutdown})
```

这里的 `lc` 是调用方的 Fx 生命周期，也可以自行调用 `Start(ctx)` 和 `Shutdown(ctx)`。启动时同步绑定端口，成功后可通过 `Addr()` 读取实际地址。启动上下文只控制启动过程。后台异常时 `onServeError` 应通知应用退出并尽快返回。未传回调时，调用方通过 `Shutdown` 取得后台错误。关闭时先等待在途请求，在期限耗尽时强制关闭连接。再次启动需创建新实例。

本地明文 HTTP/2 使用 `WithHTTP2()`。部署 TLS 服务时同时传入 `WithTLSConfig(cfg)`，由调用方配置服务证书或证书回调。

## 请求 ID 与日志

```go
logger := logging.New(os.Stdout,
    logging.WithServiceName("directory"),
    logging.WithField("region", slog.KindString),
)
ctx := requestid.New(r.Context())
w.Header().Set(requestid.Header, requestid.FromContext(ctx))
logger.InfoContext(ctx, "lookup.completed", "region", "east")
```

每次 `requestid.New` 都生成新的本地 ID。用带 Context 的日志方法自动写入 `request_id`。`logging.LogRequest` 接收 `time.Duration`，输出浮点毫秒。默认只接受预设字段，使用 `WithField` 增加经过审查的标量字段。请求 ID 和追踪字段不能通过普通属性覆盖。

其他日志目标可以用 `logging.Filter(handler, opts...)` 复用字段策略。使用 `logging.WithTraceIDs` 提供返回 Trace ID 和 Span ID 的并发安全函数。两者都有效时再返回，缺任意一项时日志会省略两者。日志包只依赖标准库和 `requestid`。

## 选择客户端

- 进程内调用使用 `connectclient.NewInProcess(server)`。先在 `*connect.Server` 注册服务，调用超时由传入的 `ctx` 控制。
- 远程调用使用 `connectclient.NewRemote(endpoint, opts...)`。端点只包含协议、主机和可选端口，明文 HTTP 仅允许回环 IP。

| [远程选项](connectclient/options.go) | 默认值 | 作用 |
| --- | --- | --- |
| `WithUnaryTimeout` | 3 秒 | 一元 RPC 的完整调用 |
| `WithStreamTimeout` | 0 | 三种流式 RPC 的总时长。0 表示只使用调用方的截止时间 |
| `WithDialTimeout` | 3 秒 | 建立 TCP 连接 |
| `WithTLSHandshakeTimeout` | 5 秒 | TLS 握手 |
| `WithIdleConnTimeout` | 90 秒 | 回收连接池中未使用的连接 |

```go
client, err := connectclient.NewRemote(endpoint,
    connectclient.WithUnaryTimeout(3*time.Second),
    connectclient.WithStreamTimeout(0),
)
```

同一个生成客户端可以同时发起一元和流式调用。调用方更早的截止时间始终优先。正数流超时从建流开始计算，收到消息不会重置计时。提前退出时关闭流或取消调用上下文。兼容选项 `WithTimeout(d)` 会同时设置两类 RPC 的超时，只想限制一元请求时请用 `WithUnaryTimeout(d)`。多次设置时后传值覆盖先传值。

将返回值的 `client.Connect` 传给生成的客户端构造函数。在进程启动时创建并复用，停止时调用 `client.CloseIdleConnections()` 释放空闲连接。

需要隔离并发请求的元数据时，使用 `connectclient.Unary(ctx, method, req)`，其中 `method` 是生成的一元方法。它保留上下文中的值和截止时间，但会创建新的客户端元数据。需要显式设置请求头或读取响应头时，使用 `connect.NewClientContext(ctx)` 并直接调用生成方法。

## JWT 验签

导入 `github.com/ZetaMat-AI/zetakit/jwt`。启动时创建一个[验签器](jwt/verifier.go)，各请求共用它。自定义 Claims 按值嵌入 `jwt.RegisteredClaims`。只需要标准字段时直接使用 `jwt.NewRS256[jwt.RegisteredClaims]`。

```go
type Claims struct {
    jwt.RegisteredClaims
    Scope []string `json:"scope"`
}

func newVerifier(publicKeyPEM []byte) (jwt.Verifier[Claims], error) {
    return jwt.NewRS256[Claims](publicKeyPEM,
        jwt.WithIssuer("example-issuer"),
        jwt.WithAudience("catalog"),
        jwt.WithKeyID("key-1"),
        jwt.WithLeeway(5*time.Second),
    )
}
```

传给 `verifier.Verify(ctx, raw)` 的是去掉 `Bearer ` 前缀的令牌。成功时从返回值读取 `Subject` 和 `Scope`。失败时返回零值和 `jwt.ErrInvalidToken`，已取消的上下文返回 `ctx.Err()`。令牌用途、渠道、权限码和协议响应由调用方处理。

- [Option](jwt/options.go) 按顺序覆盖，最后统一校验。`WithIssuer` 必填。`WithAudience` 指定的值必须包含在 `aud` 中，省略时只接受没有受众的令牌。`WithKeyID` 要求 `kid` 精确匹配。`WithLeeway` 默认零，不能为负。
- 必须有 `exp` 和非空 `sub`，同时检查存在的 `iat` 与 `nbf`。`NewRS256` 接受至少 2048 位的 PEM 格式 RSA 公钥。
- 共享密钥模式使用 `jwt.NewHMAC[Claims](secret, jwt.WithIssuer("example-issuer"))`。构造时复制原始密钥，按 JJWT 的签发规则固定算法。32–47 字节为 HS256，48–63 字节为 HS384，64 字节及以上为 HS512。不会根据请求切换算法。

## 组合权限

认证成功后，使用可信来源返回的主体和权限创建 `Principal`。下例中的 `ctx` 来自请求，业务自行定义权限码。

```go
const read identity.Code = "document:read"
const admin identity.Code = "document:admin"

principal := identity.New("alice", read)
ctx = identity.WithPrincipal(ctx, principal)
err := identity.Require(ctx, identity.Any(read, admin))
```

没有主体时，受保护的操作返回 `identity.ErrUnauthenticated`。主体缺少权限时返回 `identity.ErrForbidden`。空组合和包含无效条件的组合都拒绝访问。

## 记录领域事件

将 [aggregate.Root](aggregate/root.go) 作为聚合的私有字段。业务方法先检查规则，只有实际改变状态时才调用 `Raise`。下面用改名演示。

```go
type Renamed struct{ Name string }

func (Renamed) EventName() string { return "item.renamed" }

type Item struct {
    root aggregate.Root[string]
    name string
}

func Restore(id, name string, version int64) *Item {
    return &Item{root: aggregate.Restore(id, version), name: name}
}

func (i *Item) Rename(name string) {
    if i.name == name {
        return
    }
    i.name = name
    i.root.Raise(Renamed{Name: name})
}
```

- 新建时用 `aggregate.New(id)`，初始版本为 0。加载已有对象用 `Restore`，不触发创建事件。每个写用例持有自己的实例，使用后不复制、不并发修改。
- 聚合按需转发 `ID`、`Version`、`Events` 和 `MarkCommitted`。读取 `Events()` 只复制事件列表，载荷使用不可变值。事件 ID 和 UTC 时间在 `Raise` 时生成。
- 仓储用已提交版本执行条件更新，仅在需要可靠投递时注册 Outbox 处理器，将选中的事件转换为消息并在同一事务中追加到 Outbox。最外层事务提交成功后才调用 `MarkCommitted(version)`。回滚保留原事件，版本冲突后重新加载并判断业务条件。遇到提交结果未知，应先按事件 ID 核实落库情况。

## 选择事件处理时机

[event.Dispatcher](event/dispatcher.go) 仅依赖标准库。它接受项目定义的事务类型和事件类型，可以直接构造，也可以由 Fx 注入两组处理器。空分发器可直接使用，无需数据库、队列或后台任务。

```go
dispatcher, err := event.New(
    []event.Transactional[Transaction, Revision]{appendToOutbox},
    []event.AfterCommit[Revision]{invalidateCache},
    reportError,
)
```

上例中的 `Transaction` 和 `Revision` 由项目提供。只需进程内通知时可使用 `event.New[Transaction, Revision](nil, handlers, reportError)`。包含提交后处理器时，必须提供 `func(context.Context, error)` 类型的错误报告函数。

1. 对每次成功的状态写入，在**同一事务**调用 `dispatcher.InTransaction(ctx, tx, revision)`。返回错误时由事务所有者回滚，不运行提交后处理器。
2. 整批提交成功后，先确认聚合的已提交版本，再调用 `dispatcher.AfterCommit(ctx, revisions...)`。处理器同步执行，返回的错误交给 `reportError`，其余处理器继续执行。
3. 本地通知适合诊断和允许短暂不一致的缓存。跨服务投递或必须恢复的副作用通过事务内的 Outbox 处理器持久化。接收方以事件 ID 去重。多副本各自的内存缓存需要独立的失效机制。

同一批事件按调用方提供的顺序分发。不同请求可以并发执行。Fx 分组不保证处理器的排列顺序，有先后依赖的步骤放进同一个处理器。

### 按具体事件类型订阅

[Subscribe](event/subscription.go) 注册提交后处理器，`SubscribeTx` 注册事务内处理器。处理器直接接收原始事件封装和具体载荷。沿用上文的 `Renamed` 载荷，下面展示如何收集两个阶段的订阅。

```go
type Revision struct {
    aggregate.Event[string]
    Version int64
}

func subscriptions(tx []event.TxSubscription[Transaction, Revision],
    after []event.Subscription[Revision]) event.Option[Transaction, Revision] {
    return event.WithSubscriptions(func(r Revision) any { return r.Payload }, tx, after)
}

// 在装配函数中，两个方法的最后一个参数都是 Renamed。
tx := []event.TxSubscription[Transaction, Revision]{
    event.SubscribeTx[Renamed](handler.SaveRename),
}
after := []event.Subscription[Revision]{
    event.Subscribe[Renamed](handler.OnRenamed),
}
dispatcher, err := event.New(nil, nil, reportError, subscriptions(tx, after))
```

`SaveRename` 的参数依次是 `context.Context`、`Transaction`、`Revision`、`Renamed`，`OnRenamed` 省去事务参数。两者均返回 `error`。使用 Fx 时，由业务项目通过 `fx.Out` 分组提供订阅列表，再通过 `fx.In` 收集。ZetaKit 无需依赖 Fx。

分发器按精确的 Go 类型建立索引，`Renamed` 和 `*Renamed` 分开匹配。订阅类型必须是具体类型。同一类型可注册多个处理器。若同时提供全量处理器和类型订阅，每个阶段先执行全量处理器，再执行匹配的订阅。全量处理器仍可用于通用观测。

## 保存与回放事件

[event.Store](event/store.go) 组合 `Appender` 和 `Reader`。写侧在业务事务里注入 `Appender`，读侧只依赖 `Reader`。项目决定是否注册存储处理器，并负责数据库、事务和载荷编解码。仅使用本地通知时无需实现这两个接口。

- 以聚合类型和 ID 标识一条流。每次 `Append` 传入上一条序号，空流从 0 开始。适配器原子检查序号并追加一条记录，冲突返回 `event.ErrConflict`。追加失败须回滚整个业务事务。
- `Load` 返回从 1 开始的有序记录，包含指定位置。`event.Until{Sequence: 3}` 读取前三条，`event.Until{RecordedAt: t}` 读取截至记录时间 t 的事件，零值读取整条流。时间与序号只能选一个。
- `event.Replay(ctx, records, apply)` 从状态零值开始调用纯函数 `apply`。序号中断或记录时间倒退时返回 `event.ErrIncomplete`。适配器负责核对末尾是否缺失，业务代码负责兼容旧载荷。回放时不要调用写用例、发布事件或发送外部消息。

Event Store 保留历史，Outbox 跟踪消息投递进度。两者可独立启用。要将当前数据恢复到旧状态，先回放历史，再通过带并发检查的业务命令记下新的变更，保留原有记录。

## 选择消息接口

- 直接投递时，将传输实现交给 [NewSender](messaging/sender.go)。通过 `WithSenderMiddleware` 装饰发送动作。
- 需要与业务写入原子提交时，在同一事务中执行 [Outbox.Append](messaging/outbox.go)。[Relay](messaging/relay.go) 在事务外认领消息，发送成功后才调用 `MarkPublished`。存储实现负责让过期认领重新可用。
- [Consumer](messaging/consumer.go) 在处理成功后确认投递，失败时释放投递并返回错误。需要去重时，使用稳定的消息 ID，在同一事务内执行 [Inbox.Record](messaging/inbox.go) 和业务更新。重复消息跳过业务更新。

## 本地检查

```sh
go mod tidy -diff
go mod verify
go vet ./...
go test -race -count=1 ./...
go test -race -tags=integration -count=1 ./connectserver ./httpserver
go build ./...
```
