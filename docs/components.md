# HTTP、Connect 与身份组件

[返回首页](../README.md) · [业务错误](#自定义业务错误) · [Echo 挂载](#把-connect-服务挂载到-echo) · [客户端超时](#选择客户端) · [JWT 验签](#jwt-验签) · [组合权限](#组合权限)

按需导入 `github.com/ZetaMat-AI/zetakit/<包名>`。下面的片段分别展示各组件的接入点。想先运行一遍服务端和客户端的错误转换，可以直接看[完整的进程内调用示例](../examples/lookup/main.go)。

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

[httpjson](../httpjson/echo.go) 统一处理普通 Echo 路由的 JSON 成功响应和返回的错误。脚手架已在 `internal/bootstrap/module.go` 的 `newRouter` 中完成注册。已有项目在创建路由器前配置一次即可。

```go
var cfg echo.Config
httpjson.ConfigureEcho(&cfg, "common.success", "成功", nil, httpjson.WithChallenge("Bearer"))
router := echo.NewWithConfig(cfg)

router.GET("/users", func(c *echo.Context) error {
    if c.QueryParam("name") == "" {
        return apperr.New(apperr.InvalidArgument, "请输入姓名",
            apperr.WithCode("NAME_REQUIRED"),
            apperr.WithDetail(map[string]string{"field": "name", "reason": "required"}),
        )
    }
    return c.JSON(http.StatusOK, []string{"alice"})
})
```

`GET /users?name=alice` 返回 HTTP 200。未设置详情时省略 `detail`。

```json
{"code":"common.success","msg":"成功","data":["alice"]}
```

`GET /users` 返回 HTTP 400。失败保留 `data: null`，公开的结构化信息放在 `detail`。

```json
{"code":"NAME_REQUIRED","msg":"请输入姓名","data":null,"detail":{"field":"name","reason":"required"}}
```

- 默认映射保留应用错误的 HTTP 状态和业务码，缺少业务码时使用错误类别。原生路由错误使用 `http_404`、`http_405` 等状态码和标准文案。未知错误与 `apperr.Internal` 返回 HTTP 500 和 `{"code":"internal","msg":"internal error","data":null}`。
- `WithChallenge("Bearer")` 为 401 添加 `WWW-Authenticate: Bearer`。只需要错误处理器时可单独注册 `httpjson.EchoHandler(httpjson.WithChallenge("Bearer"))`。旧版独立的 HTTP 错误包已合并到 `httpjson`。
- 项目自定义错误映射时，将第四个参数换成 `func(*echo.Context, error) httpjson.Failure`。可用 `httpjson.NewFailure(status, code, msg).WithDetail(detail)` 显式返回公开详情。仅传入可序列化的公开数据，禁止传入原始错误、请求内容和凭据。
- 已有的 `httpjson.Result[T]` 和直接返回的 `httpjson.Failure` 不会重复包装。文件、探针、预编码 JSON 和 Connect 原生响应保持原有格式。Connect 的字段校验错误仍使用 `details` 和 `google.rpc.BadRequest`。

### Connect 和 gRPC

跨服务传递业务码时，两端用同一域名和业务码表创建 [Mapper](../connecterr/detail.go)。

```go
var mapper = connecterr.NewMapper("directory.example", map[string]apperr.Kind{
    userNotFound: apperr.NotFound,
})
```

服务端注册一次[错误拦截器](../connecterr/interceptor.go)，Handler 直接返回应用错误。只需要协议状态时用 `connecterr.Interceptor()`，需要业务码时用 `mapper.Interceptor()`。二选一，Handler 无需再调用 `ToConnect`。有诊断和鉴权时按下列顺序注册，诊断层才能记录鉴权失败等错误的最终协议状态。

```go
server := connect.NewServer(connectserver.Diagnostics(logger), mapper.Interceptor(), guard.Interceptor(rules))
```

客户端用 `apperr.IsCode(mapper.FromConnect(err), userNotFound)` 判断。业务码通过 `google.rpc.ErrorInfo.reason` 传输，需匹配 `^[A-Z][A-Z0-9_]{1,61}[A-Z0-9]$`。域名、业务码与状态必须匹配。未注册、无效或重复的详情会被忽略，客户端使用本地固定文案。

## 请求参数校验

[connectvalidate](../connectvalidate/interceptor.go) 使用 Protovalidate 逐条检查入站消息。[connecterr](../connecterr/validation.go) 将本地校验失败转换为 `InvalidArgument`，使用标准 `google.rpc.BadRequest` 描述字段。业务错误和远端返回的任意详情不会自动成为对外字段错误。

```go
server := connect.NewServer(
    connecterr.Interceptor(),
    guard.Interceptor(rules),
    connectvalidate.Interceptor(),
)
```

Go 客户端使用 `connecterr.FieldViolations(err)` 获取 `Field`、`Reason` 和 `Description`。返回最多 16 项，保留列表下标，省略 map 键。规则 ID 的点号和连字符转成下划线并转为大写。无法作为 `BadRequest` 原因码的 ID 回退到 `INVALID_VALUE`。消息级规则的 `Field` 为空。客户端可直接按方法、字段和规则码翻译，使用 `Description` 兜底。

## 中英文响应

脚手架默认关闭翻译。在需要的进程配置中启用，Fx 会加载 `internal/bootstrap/locales/*.yaml` 并共享一个只读词库。修改内嵌文件后重新编译。

```yaml
i18n:
  enabled: true
  default_language: zh-CN
```

`zh-CN.yaml` 的每个键对应一条公开消息。英文使用相同键写入 `en-US.yaml`。

```yaml
common.success: 成功
invalid_argument: 请求参数错误
order.name.required: 订单名称不能为空
order.v1.OrderService.Put.name.STRING_NOT_BLANK: 订单名称不能为空
validation.STRING_MAX_LEN: "长度不能超过 {{.max}} 个字符"
```

普通 Echo 路由校验失败时直接返回应用错误。顶层按业务码翻译，未设置业务码时按错误类别翻译。动态参数用 `apperr.WithParams`，只传可公开的值。多字段错误可传入 `[]apperr.FieldViolation`，字段的 `Key` 和 `Params` 仅参与翻译。

```go
return apperr.New(apperr.InvalidArgument, "invalid request",
    apperr.WithDetail([]apperr.FieldViolation{
        {Field: "name", Reason: "STRING_NOT_BLANK", Msg: "name is required", Key: "order.name.required"},
    }),
)
```

Connect 保留原生状态码和 `google.rpc.BadRequest`。顶层按应用码或类别翻译。字段依次查询 `包.服务.方法.字段.原因`、`包.服务.字段.原因`、`validation.原因`，消息级规则省略字段。字符串长度限制从规则读取 `max` 或 `min`，不会将请求值传给模板。自定义的 `connectvalidate.MessageFunc` 优先，返回空字符串时继续查词库。

直接使用 [i18n](../i18n/catalog.go) 时，在包级声明 `//go:embed locales/*.yaml` 和 `var files embed.FS`。下面的装配由脚手架自动完成。

```go
catalog, err := i18n.New(files, i18n.WithDirectory("locales"), i18n.WithDefaultLanguage("zh-CN"))
if err != nil {
    return err
}
var cfg echo.Config
httpjson.ConfigureEcho(&cfg, "common.success", "成功", nil, httpjson.WithTranslator(catalog))
server := connect.NewServer(
    connecterr.Interceptor(connecterr.WithTranslator(catalog)),
    guard.Interceptor(rules),
    connectvalidate.Interceptor(connectvalidate.WithTranslator(catalog)),
)
```

`Accept-Language` 支持权重，例如 `en-US, zh-CN;q=0.7`。无法匹配时使用默认语言。缺少键或模板参数时先尝试默认语言，再回退到安全文案。默认语言文件缺失或模板语法错误会阻止词库初始化。独立使用时可通过 `i18n.WithAcceptLanguage(ctx, header)` 写入语言偏好，也可以实现并发安全的 `i18n.Translator`。

## 在本地项目中使用

调试本地源码时，假设调用方和 `zetakit` 位于同一父目录。在调用方导入需要的包后，从模块根目录执行以下命令。

```sh
go mod edit -replace=github.com/ZetaMat-AI/zetakit=../zetakit
go mod tidy
```

发布前用 `go mod edit -dropreplace=github.com/ZetaMat-AI/zetakit` 移除本地路径，确认依赖指向已发布版本，再运行 `go mod tidy` 和项目检查。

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

[httpserver.New](../httpserver/server.go) 接受任意 `http.Handler`，可直接传入前面的 Echo 路由器。构造时不监听端口。默认监听地址为 `127.0.0.1:8080`，默认启用 HTTP/1.1，读请求头超时 5 秒、读写各 15 秒、空闲超时 1 分钟。可以通过 [Option](../httpserver/options.go) 分别调整。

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

| [远程选项](../connectclient/options.go) | 默认值 | 作用 |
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

导入 `github.com/ZetaMat-AI/zetakit/jwt`。启动时创建一个[验签器](../jwt/verifier.go)，各请求共用它。自定义 Claims 按值嵌入 `jwt.RegisteredClaims`。只需要标准字段时直接使用 `jwt.NewRS256[jwt.RegisteredClaims]`。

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

- [Option](../jwt/options.go) 按顺序覆盖，最后统一校验。`WithIssuer` 必填。`WithAudience` 指定的值必须包含在 `aud` 中，省略时只接受没有受众的令牌。`WithKeyID` 要求 `kid` 精确匹配。`WithLeeway` 默认零，不能为负。
- 必须有 `exp` 和非空 `sub`，同时检查存在的 `iat` 与 `nbf`。`NewRS256` 接受至少 2048 位的 PEM 格式 RSA 公钥。
- 共享密钥模式使用 `jwt.NewHMAC[Claims](secret, jwt.WithIssuer("example-issuer"))`。构造时复制原始密钥，按 JJWT 的签发规则固定算法。32–47 字节为 HS256，48–63 字节为 HS384，64 字节及以上为 HS512。不会根据请求切换算法。

## 组合权限

认证成功后，用可信来源返回的主体、端别和权限创建 `Principal`。下面的策略要求调用者来自 `staff` 端，且持有读取或管理权限中的任意一项。

```go
const read identity.Code = "document:read"
const admin identity.Code = "document:admin"

principal := identity.New("alice", read).WithAudience("staff")
ctx = identity.WithPrincipal(ctx, principal)
policy := identity.All(identity.Audience("staff"), identity.Any(read, admin))
err := identity.Require(ctx, policy)
```

没有主体时，受保护的操作返回 `identity.ErrUnauthenticated`。主体缺少权限时返回 `identity.ErrForbidden`。空组合和包含无效条件的组合都拒绝访问。

脚手架项目可在 [Proto 中声明多端权限](scaffold.md#方法权限与服务授权)，由生成器同步方法策略与 Procedure 映射。

## Connect 与 Echo 鉴权

使用 Java `gnosys-security-core` 的项目可直接注入 [Gnosys JWT 认证器](../contrib/gnosys/README.md)，支持 HMAC 访问令牌和 RS256 内部令牌。

脚手架已装配 [auth](../auth/guard.go) 和 [connectserver.Diagnostics](../connectserver/diagnostics.go)。业务项目只需实现 `auth.Authenticator`，在 Fx 注册后启用 `auth.enabled`。例如项目已有一个 `NewVerifier` 构造函数，返回实现该接口的具体类型，可以在 `Extensions` 返回以下选项。

```go
return fx.Provide(fx.Annotate(NewVerifier, fx.As(new(auth.Authenticator))))
```

认证器实现 `Authenticate(context.Context, string) (identity.Principal, error)`。传入的是去掉 Bearer 前缀的令牌。认证器验证令牌、查询当前权限并绑定可信端别。无效凭证返回 `identity.ErrUnauthenticated`，认证服务故障保留原始错误供内部诊断。资源归属和租户范围由用例校验。

已有服务也可以直接接入。下面的 `verifier` 由项目提供，`pb` 是生成的 Connect 包，`download` 是普通 Echo Handler。

```go
guard, err := auth.New(verifier)
if err != nil {
    return err
}

read := identity.Has("document:read")
rules := auth.Rules{pb.DocumentServiceGetProcedure: read}
server := connect.NewServer(
    connectserver.Diagnostics(logger),
    connecterr.Interceptor(),
    guard.Interceptor(rules),
)
pb.RegisterDocumentServiceHandler(server, handler)
connectserver.MountEcho(router, server)
router.GET("/documents/:id/download", download, guard.HTTP(read))
```

- 拦截器在注册时复制策略表。缺失映射默认拒绝。需要公开的方法显式绑定 `identity.Public()`。公开方法可以省略凭证，携带无效凭证的外部请求仍会被拒绝。
- Connect JSON、gRPC、gRPC-Web 和进程内 Connect 客户端共享同一条链路。在普通 Echo 路由单独使用 `guard.HTTP`，避免对 RPC 重复鉴权。
- 每个 RPC 使用新的 `X-Request-ID`。用 `logging.New` 或 `logging.Filter` 创建日志器，将响应头中的 ID 与 `request.completed` 日志关联。
- 进程内调用可复用已验证的上下文身份。直接调用 Go 接口不会触发拦截器，消息消费者和定时任务须在各自入口授权。
