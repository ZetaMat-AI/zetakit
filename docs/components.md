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

[httpjson](../httpjson/echo.go) 将成功和失败响应一起接入 Echo。项目提供成功码、成功文案和错误映射。已有的 `Result[T]` 会原样输出，`data` 为 nil 时保留 `null`。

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

跨服务传递业务码时，两端用同一域名和业务码表创建 [Mapper](../connecterr/detail.go)。

```go
var mapper = connecterr.NewMapper("directory.example", map[string]apperr.Kind{
    userNotFound: apperr.NotFound,
})
```

服务端注册一次[错误拦截器](../connecterr/interceptor.go)，Handler 直接返回应用错误。只需要协议状态时用 `connecterr.Interceptor()`，需要业务码时用 `mapper.Interceptor()`。二选一，Handler 无需再调用 `ToConnect`。有诊断和鉴权时按下列顺序注册，诊断层才能记录鉴权失败等错误的最终协议状态。

```go
server := connect.NewServer(diagnostics, mapper.Interceptor(), authorize)
```

客户端用 `apperr.IsCode(mapper.FromConnect(err), userNotFound)` 判断。业务码通过 `google.rpc.ErrorInfo.reason` 传输，需匹配 `^[A-Z][A-Z0-9_]{1,61}[A-Z0-9]$`。域名、业务码与状态必须匹配。未注册、无效或重复的详情会被忽略，客户端使用本地固定文案。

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

脚手架项目可在 [Proto 中声明多端权限](scaffold.md#方法权限与服务授权)，由生成器同步入口和用例策略。
