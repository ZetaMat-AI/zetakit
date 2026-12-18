# HTTP、Connect 与身份组件

[返回首页](../README.md) · [业务错误](#自定义业务错误) · [Echo 示例](#统一-json-响应) · [RPC 错误](#connect-和-grpc) · [参数校验](#请求参数校验) · [翻译](#中英文响应) · [服务端](#把-connect-服务挂载到-echo) · [日志](#请求-id-与日志) · [客户端](#选择客户端) · [JWT](#jwt-验签) · [鉴权](#connect-与-echo-鉴权)

本页使用 Go 1.27+ 和 ZetaKit `v1.7.0`。已有项目可直接导入 `github.com/ZetaMat-AI/zetakit/<包名>`，无需生成项目。示例使用 Echo v5 和 Connect v2。

| 接入位置 | 选用组件 | 用途 |
| --- | --- | --- |
| 业务用例 | [apperr](../apperr)、[identity](../identity) | 返回业务错误，读取已验证的主体，检查资源归属 |
| 普通 HTTP 路由 | [httpjson](../httpjson)、[auth](../auth) | 统一 JSON 响应，为指定 Echo 路由绑定权限 |
| RPC 入口 | [connectserver](../connectserver)、[connecterr](../connecterr)、[connectvalidate](../connectvalidate) | 挂载服务、转换错误、校验 Protobuf 消息 |
| RPC 调用方 | [connectclient](../connectclient)、[connecterr](../connecterr) | 选择进程内或远程调用，把协议错误转回应用错误 |

使用脚手架时，先查 [`newRouter` 和 `newConnectServer`](../cmd/zetakit/templates/project/internal/bootstrap/module.go.tmpl) 已注册的处理器，避免再次包装响应或重复鉴权。

## 自定义业务错误

应用层用 `WithCode` 区分同一类别下的不同错误。只传入经过审查的固定文案。

```go
const userNotFound = "USER_NOT_FOUND"

var ErrUserNotFound = apperr.New(
	apperr.NotFound, "user not found", apperr.WithCode(userNotFound),
)
```

直接返回 `ErrUserNotFound`，有内部原因时返回 `ErrUserNotFound.Wrap(cause)`。`Wrap(nil)` 返回 `nil`。本地用 `errors.Is(err, ErrUserNotFound)` 判断，也可以用 `errors.AsType[*apperr.Error](err)` 取出错误，读取 `Kind()`、`Code()` 和 `Message()`。

对外响应先用 [`apperr.Classify`](../apperr/classify.go) 提取类别和公开文案。它识别被包装的应用错误，也识别 `context.Canceled` 和 `context.DeadlineExceeded`。业务分支用 `apperr.IsCode(err, userNotFound)` 匹配错误链上第一个应用错误的业务码。底层原因只供本地诊断。

| `apperr.Kind` | [普通 HTTP 默认状态](../httpjson/error.go) | [Connect 状态](../connecterr/connect.go) |
| --- | ---: | --- |
| `InvalidArgument` | 400 | `invalid_argument` |
| `FailedPrecondition` | 400 | `failed_precondition` |
| `Unauthenticated` | 401 | `unauthenticated` |
| `PermissionDenied` | 403 | `permission_denied` |
| `NotFound` | 404 | `not_found` |
| `AlreadyExists` | 409 | `already_exists` |
| `Aborted` | 409 | `aborted` |
| `ResourceExhausted` | 429 | `resource_exhausted` |
| `Canceled` | 499 | `canceled` |
| `Internal` 或未识别的应用类别 | 500 | `internal` |
| `Unavailable` | 503 | `unavailable` |
| `DeadlineExceeded` | 504 | `deadline_exceeded` |

### 统一 JSON 响应

[httpjson](../httpjson/echo.go) 统一处理普通 Echo 路由的 JSON 成功响应和返回的错误。下面用 `httptest` 在进程内发送两次请求，无需监听端口。在一个空目录初始化示例模块。

```sh
go mod init example.com/echo-demo
go get github.com/ZetaMat-AI/zetakit/httpjson@v1.7.0
```

将下面的程序保存为 `main.go`。已有 Echo 服务只需在创建路由器前配置一次 `httpjson.ConfigureEcho`。

```go
package main

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"

	"github.com/ZetaMat-AI/zetakit/apperr"
	"github.com/ZetaMat-AI/zetakit/httpjson"
	"github.com/labstack/echo/v5"
)

func main() {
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

	for _, path := range []string{"/users?name=alice", "/users"} {
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
		fmt.Println(rec.Code, strings.TrimSpace(rec.Body.String()))
	}
}
```

运行 `go run .`。第一次请求返回用户列表，第二次缺少 `name`，响应保留 `data: null` 并在 `detail` 中标明缺失的字段。

```text
200 {"code":"common.success","msg":"成功","data":["alice"]}
400 {"code":"NAME_REQUIRED","msg":"请输入姓名","data":null,"detail":{"field":"name","reason":"required"}}
```

- 默认映射保留应用错误的 HTTP 状态和业务码，缺少业务码时使用错误类别。原生路由错误使用 `http_404`、`http_405` 等状态码和标准文案。未知错误与 `apperr.Internal` 返回 HTTP 500 和 `{"code":"internal","msg":"internal error","data":null}`。
- `WithChallenge("Bearer")` 为 401 添加 `WWW-Authenticate: Bearer`。只需要错误处理器时可单独注册 `httpjson.EchoHandler(httpjson.WithChallenge("Bearer"))`。旧版独立的 HTTP 错误包已合并到 `httpjson`。
- 项目自定义错误映射时，将第四个参数换成 `func(*echo.Context, error) httpjson.Failure`。可用 `httpjson.NewFailure(status, code, msg).WithDetail(detail)` 显式返回公开详情。仅传入可序列化的公开数据，禁止传入原始错误、请求内容和凭据。
- 已有的 `httpjson.Result[T]` 和直接返回的 `httpjson.Failure` 不会重复包装。文件、探针、预编码 JSON 和 Connect 原生响应保持原有格式。Connect 的字段校验错误仍使用 `details` 和 `google.rpc.BadRequest`。

### Connect 和 gRPC

脚手架默认用 `connecterr.Interceptor()` 和 `connecterr.FromConnect(err)` 传递协议状态。例如调用方能识别 `not_found`，但无法凭这个状态区分用户和订单。若调用方还要判断 `USER_NOT_FOUND`，两端用相同的错误域和业务码表创建 [Mapper](../connecterr/detail.go)。

```go
var mapper = connecterr.NewMapper("directory.example", map[string]apperr.Kind{
	userNotFound: apperr.NotFound,
})
```

服务端将默认的[错误拦截器](../connecterr/interceptor.go)替换为 `mapper.Interceptor()`，只注册一次。Handler 直接返回应用错误，无需再调用 `ToConnect`。将诊断层放在最外面，它才能记录鉴权和校验失败的最终协议状态。

```go
server := connect.NewServer(
	connectserver.Diagnostics(logger),
	mapper.Interceptor(),
	guard.Interceptor(rules),
	connectvalidate.Interceptor(),
)
```

客户端在处理 RPC 原始错误的位置用 `mapper.FromConnect(err)` 转换，再通过 `apperr.IsCode(appErr, userNotFound)` 判断。转换会保留原始错误供本地诊断，公开文案取自调用方的固定映射。业务码通过 `google.rpc.ErrorInfo.reason` 传输，需匹配 `^[A-Z][A-Z0-9_]{1,61}[A-Z0-9]$`。错误域、业务码与状态必须匹配。未注册、无效或重复的 `ErrorInfo` 会被忽略。

运行[完整示例](../examples/lookup/main.go)可查看进程内调用的结果。第一个用户存在，第二次调用收到 `not_found`，并且客户端识别出了已注册的业务码。

```sh
go run github.com/ZetaMat-AI/zetakit/examples/lookup@v1.7.0
```

```text
42 Ada
99 not_found USER_NOT_FOUND not found
```

## 请求参数校验

[connectvalidate](../connectvalidate/interceptor.go) 使用 Protovalidate 逐条检查入站消息。[connecterr](../connecterr/validation.go) 将本地校验失败转换为 `InvalidArgument`，使用标准 `google.rpc.BadRequest` 描述字段。业务错误和远端返回的任意详情不会自动成为对外字段错误。

```go
server := connect.NewServer(
	connecterr.Interceptor(),
	guard.Interceptor(rules),
	connectvalidate.Interceptor(),
)
```

`connectvalidate` 每次最多发布 16 项校验失败，字段路径保留列表下标，省略 map 键。规则 ID 的点号和连字符转成下划线并转为大写。无法作为 `BadRequest` 原因码的 ID 回退到 `INVALID_VALUE`。消息级规则的 `Field` 为空。

Go 客户端用 `connecterr.FieldViolations(err)` 从 `invalid_argument` 的第一个 `google.rpc.BadRequest` 详情读取字段。没有可解析的详情时返回 `nil`。例如[订单示例](scaffold.md#从-proto-校验请求)的 `Get` 收到空白 ID 时，默认可读到 `Field="id"`、`Reason="STRING_NOT_BLANK"` 和 `Description="must not be blank"`。界面可按方法、字段和规则码翻译，用 `Description` 兜底。

手写校验需要发布字段详情时，使用 `connecterr.InvalidRequest(cause, fields...)` 并仅传入可公开的 `connecterr.FieldViolation`。普通 HTTP 使用 `apperr.WithDetail`，分别遵循各自的响应格式。

## 中英文响应

脚手架默认关闭翻译。在需要的进程配置中启用，Fx 会加载 `internal/bootstrap/locales/*.yaml` 并共享一个只读词库。修改内嵌文件后重新编译。

```yaml
i18n:
  enabled: true
  default_language: zh-CN
```

`zh-CN.yaml` 的每个键对应一条公开消息。英文使用相同键写入 `en-US.yaml`。以下展示常见键，合并到现有文件时按键更新，避免重复。

```yaml
common.success: 成功
invalid_argument: 请求参数错误
order.name.required: 订单名称不能为空
order.v1.OrderService.Put.name.STRING_NOT_BLANK: 订单名称不能为空
validation.STRING_MAX_LEN: "长度不能超过 {{.max}} 个字符"
```

普通 Echo 路由校验失败时直接返回应用错误。顶层按业务码翻译，未设置业务码时按错误类别翻译。动态参数用 `apperr.WithParams`，只传可公开的值。多字段错误可传入 `[]apperr.FieldViolation`，字段的 `Key` 和 `Params` 仅参与翻译。省略 `Key` 时按 `validation.原因` 查找。

```go
return apperr.New(apperr.InvalidArgument, "invalid request",
	apperr.WithDetail([]apperr.FieldViolation{
		{Field: "name", Reason: "STRING_NOT_BLANK", Msg: "name is required", Key: "order.name.required"},
	}),
)
```

Connect 保留原生状态码和 `google.rpc.BadRequest`。顶层按应用码或类别翻译。字段依次查询 `包.服务.方法.字段.原因`、`包.服务.字段.原因`、`validation.原因`，消息级规则省略字段。字符串长度限制从规则读取 `max` 或 `min`，不会将请求值传给模板。自定义的 `connectvalidate.MessageFunc` 优先，返回空字符串时继续查词库。

直接使用 [i18n](../i18n/catalog.go) 时，词库默认语言是 `en-US`。在包级声明 `//go:embed locales/*.yaml` 和 `var files embed.FS`，再按下面的方式指定中文为默认语言。脚手架已完成这项装配。Connect 的外层错误拦截器负责读取语言偏好，内层校验拦截器负责翻译字段，两处都要传入词库。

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

这里的 `lc` 是调用方的 Fx 生命周期，也可以自行调用 `Start(ctx)` 和 `Shutdown(ctx)`。

1. `Start` 同步绑定端口。测试中可使用 `127.0.0.1:0`，成功后通过 `Addr()` 读取实际地址。启动上下文只控制启动过程。
2. 后台异常时，`onServeError` 在服务协程中运行，应通知应用退出并尽快返回。在回调中同步调用 `Shutdown` 会等待当前协程结束。未传回调时，调用方通过 `Shutdown` 取得后台错误。
3. 启动成功后，即使服务已异常退出，也要用独立的停机上下文执行 `Shutdown`。关闭时先等待在途请求，在期限耗尽时强制关闭连接。再次启动需创建新实例。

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

每次 `requestid.New` 都生成新的本地 ID。将新的 `ctx` 传给 `InfoContext` 等日志方法即可自动写入 `request_id`。在 HTTP 中间件里用 `next.ServeHTTP(w, r.WithContext(ctx))` 把 ID 传给后续处理器。RPC 已启用 [`connectserver.Diagnostics`](../connectserver/diagnostics.go) 时可直接使用它创建的 ID。

[`logging.New`](../logging/logger.go) 默认输出 Info 及以上级别的 JSON，并保留以下字段。

| 来源 | 写入字段 |
| --- | --- |
| `logging.LogRequest` | `procedure`、`status_code`、`outcome` 和 `duration_ms`。耗时由 `time.Duration` 转换成浮点毫秒 |
| 内置字符串属性 | `component`、`protocol`、`address`，以及上面的前三个字段 |
| 构造选项和上下文 | `service`、`request_id`、`trace_id`、`span_id`，普通属性无法覆盖 |

自定义属性使用 `WithField` 按名称和标量类型注册。名称或类型不匹配的字段会被丢弃。日志消息本身会原样保留，使用固定事件名，避免拼接请求体、凭据或未审查的错误文本。

其他日志目标可以用 `logging.Filter(handler, opts...)` 复用字段策略，此时日志级别和服务名由目标 handler 设置。使用 `logging.WithTraceIDs` 提供返回 Trace ID 和 Span ID 的并发安全函数。缺任意一项时日志会省略两者。

## 选择客户端

| 场景 | 构造函数 | 生命周期 |
| --- | --- | --- |
| 同一进程 | `connectclient.NewInProcess(server)` | 复用已注册服务的 `*connect.Server`，只支持客户端拦截器选项，调用期限由 `ctx` 控制 |
| 固定地址 | `connectclient.NewRemote(endpoint, opts...)` | 构造时只校验配置，首次 RPC 才连接。停机时用 `CloseIdleConnections()` 关闭空闲连接 |
| [服务发现](discovery.md) | `connectclient.NewDiscovered(name, opts...)` | 首次调用前执行 `Start(ctx, source)`，停机时用 `Close()` 关闭订阅和空闲连接 |

远程客户端通过 HTTP/2 发送 gRPC 请求。[端点](../connectclient/endpoint.go)只包含协议、主机和可选端口，例如 `https://catalog.example`（默认 443）或 `http://127.0.0.1:9001`。允许末尾的 `/`，禁止账号信息、业务路径、查询参数和片段。明文 HTTP 仅允许回环 IP，`http://localhost:9001` 会被拒绝。

| [远程选项](../connectclient/options.go) | 默认值 | 作用 |
| --- | --- | --- |
| `WithUnaryTimeout` | 3 秒 | 一元 RPC 的完整调用 |
| `WithStreamTimeout` | 0 | 三种流式 RPC 的总时长。0 表示只使用调用方的截止时间 |
| `WithDialTimeout` | 3 秒 | 建立 TCP 连接 |
| `WithTLSHandshakeTimeout` | 5 秒 | TLS 握手 |
| `WithIdleConnTimeout` | 90 秒 | 回收连接池中未使用的连接 |
| `WithMaxIdleConns` | `http.DefaultMaxIdleConnsPerHost` | 每个地址的连接池中保留的空闲连接数 |
| `WithTLSConfig` | 未设置 | 指定 HTTPS 客户端的 TLS 配置。构造时浅拷贝，后续保持证书、密钥和证书池只读 |

```go
client, err := connectclient.NewRemote(endpoint,
	connectclient.WithUnaryTimeout(3*time.Second),
	connectclient.WithStreamTimeout(0),
)
if err != nil {
	return err
}
```

同一个生成客户端可以同时发起一元和流式调用。调用方更早的截止时间始终优先。正数流超时从建流开始计算，收到消息不会重置计时。提前退出时关闭流或取消调用上下文。兼容选项 `WithTimeout(d)` 会同时设置两类 RPC 的超时，只想限制一元请求时请用 `WithUnaryTimeout(d)`。多次设置时后传值覆盖先传值。

将返回值的 `client.Connect` 传给生成的客户端构造函数，在进程启动时创建并复用。`WithInterceptors` 可多次追加客户端拦截器，先注册的在外层。`WithBalancer` 只用于服务发现。

### 管理请求元数据

需要隔离并发请求的元数据时，使用 `connectclient.Unary(ctx, method, req)`，其中 `method` 是生成的一元方法。它保留上下文中的值和截止时间，为每次调用创建新的客户端元数据，原先设置的客户端请求头不会沿用。

需要显式设置请求头或读取响应头时，用 `connect.NewClientContext(ctx)` 并直接调用生成方法。以下以 [`shop` 项目](../README.md#创建第一个服务)为例，`pb` 和 `v1` 分别指 `example.com/shop/gen/go/order/v1/orderv1connect` 和 `example.com/shop/gen/go/order/v1`。

```go
orders := pb.NewOrderServiceClient(client.Connect)
callCtx, info := connect.NewClientContext(ctx)
info.RequestHeader().Set("Accept-Language", "zh-CN")
order, err := orders.Get(callCtx, &v1.GetRequest{Id: "001"})
if err != nil {
	return connecterr.FromConnect(err)
}
fmt.Println(order.GetName(), info.ResponseHeader().Get(requestid.Header))
```

## JWT 验签

导入 `github.com/ZetaMat-AI/zetakit/jwt`。启动时创建一个[验签器](../jwt/verifier.go)，各请求共用它。自定义 Claims 按值嵌入 `jwt.RegisteredClaims`。只需要标准字段时直接使用 `jwt.NewRS256[jwt.RegisteredClaims]`。

```go
type Claims struct {
	jwt.RegisteredClaims
	Purpose string   `json:"type"`
	Scope   []string `json:"scope"`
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
- 多把公钥并存时使用 `jwt.NewRS256KeySet[Claims](publicKeys, jwt.WithIssuer("example-issuer"), jwt.WithAudience("catalog"))`。传入 `map[string][]byte`，按 `kid` 索引 PEM 公钥。不能同时指定 `WithKeyID`，缺少或无法识别 `kid` 的令牌会被拒绝。
- 共享密钥模式使用 `jwt.NewHMAC[Claims](secret, jwt.WithIssuer("example-issuer"))`。构造时复制原始密钥，按 JJWT 的签发规则固定算法。32–47 字节为 HS256，48–63 字节为 HS384，64 字节及以上为 HS512。不会根据请求切换算法。

### 从验签结果创建请求身份

`jwt.Verifier` 负责验签，`auth.Authenticator` 负责解释业务声明并返回身份。假设自己的签发方约定 `type=access`，`scope` 是当前令牌允许的权限码数组。可将上面 `newVerifier` 成功返回的结果放进 `tokenAuth`，传给 `auth.New`。

```go
type tokenAuth struct {
	tokens jwt.Verifier[Claims]
}

func (a tokenAuth) Authenticate(ctx context.Context, raw string) (identity.Principal, error) {
	claims, err := a.tokens.Verify(ctx, raw)
	if errors.Is(err, jwt.ErrInvalidToken) {
		return identity.Principal{}, identity.ErrUnauthenticated
	}
	if err != nil {
		return identity.Principal{}, err
	}
	if claims.Purpose != "access" {
		return identity.Principal{}, identity.ErrUnauthenticated
	}
	grants := make([]identity.Code, len(claims.Scope))
	for i, code := range claims.Scope {
		grants[i] = identity.Code(code)
	}
	return identity.New(claims.Subject, grants...), nil
}
```

该实现按令牌签发时的权限授权。需要即时撤权时，在认证器中查询当前授权。JWT 的 `aud` 限定接收服务，`identity.Audience` 匹配业务端别。上例没有绑定端别，因此不会通过下面的 `staff` 条件。需要端别时，从可信来源取得后调用 `WithAudience`。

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

权限码精确匹配、区分大小写。仅要求有已验证主体时用 `identity.Authenticated()`。没有主体时，受保护的操作返回 `identity.ErrUnauthenticated`。主体缺少权限时返回 `identity.ErrForbidden`。空组合和包含无效条件的组合都拒绝访问。

脚手架项目可在 [Proto 中声明多端权限](scaffold.md#方法权限与服务授权)，由生成器同步方法策略与 Procedure 映射。

## Connect 与 Echo 鉴权

使用 Java `gnosys-security-core` 的项目可直接注入 [Gnosys JWT 认证器](../contrib/gnosys/README.md)，支持 HMAC 访问令牌和 RS256 内部令牌。

脚手架已装配 [auth](../auth/guard.go) 和 [connectserver.Diagnostics](../connectserver/diagnostics.go)。业务项目需实现 `auth.Authenticator`，在 Fx 注册后启用 `auth.enabled`。例如项目已有一个 `NewTokenAuth` 构造函数，返回上面的 `tokenAuth` 具体类型，可以在 `Extensions` 返回以下选项。

```go
return fx.Provide(fx.Annotate(NewTokenAuth, fx.As(new(auth.Authenticator))))
```

认证器实现 `Authenticate(context.Context, string) (identity.Principal, error)`。传入的是去掉 Bearer 前缀的令牌。认证器验证令牌、查询当前权限并绑定可信端别。无效凭证返回 `identity.ErrUnauthenticated`，认证服务故障保留原始错误供内部诊断。资源归属和租户范围由用例校验。

已有服务也可以直接接入。下面的 `authenticator` 实现 `auth.Authenticator`，`pb` 是生成的 Connect 包，`download` 是普通 Echo Handler。

```go
guard, err := auth.New(authenticator)
if err != nil {
	return err
}

read := identity.Has("document:read")
rules := auth.Rules{pb.DocumentServiceGetProcedure: read}
server := connect.NewServer(
	connectserver.Diagnostics(logger),
	connecterr.Interceptor(),
	guard.Interceptor(rules),
	connectvalidate.Interceptor(),
)
pb.RegisterDocumentServiceHandler(server, handler)
connectserver.MountEcho(router, server)
router.GET("/documents/:id/download", download, guard.HTTP(read))
```

- 启用认证后，拦截器在注册时复制策略表。缺失映射默认拒绝。需要公开的方法显式绑定 `identity.Public()`。公开方法可以省略凭证，携带无效凭证的外部请求仍会被拒绝。
- Connect JSON、gRPC、gRPC-Web 和进程内 Connect 客户端共享同一条链路。在普通 Echo 路由单独使用 `guard.HTTP`，避免对 RPC 重复鉴权。
- 每个 RPC 使用新的 `X-Request-ID`。用 `logging.New` 或 `logging.Filter` 创建日志器，将响应头中的 ID 与 `request.completed` 日志关联。
- 进程内调用可复用已验证的上下文身份。直接调用 Go 接口不会触发拦截器，消息消费者和定时任务须在各自入口授权。

### 排查认证失败

| 现象 | 检查位置 |
| --- | --- |
| 未带凭证也能访问 | 确认实际入口已开启 `auth.enabled`、普通 Echo 路由已绑定 `guard.HTTP`，并检查公开规则和[服务级授权](scaffold.md#方法权限与服务授权) |
| 401 / `unauthenticated` | 需要登录时只传一个 `Authorization: Bearer <token>` 请求头。检查令牌用途、签发者、接收方、有效期以及返回的主体是否为空 |
| 403 / `permission_denied` | 核对 Procedure 映射、端别和权限码。主体已绑定租户时，非空的 `X-Tenant-Id` 必须与之相符，重复请求头也会被拒绝 |
| 503 / `unavailable` | 检查认证器依赖。无效令牌要映射成 `identity.ErrUnauthenticated`，直接返回 `jwt.ErrInvalidToken` 会被 Guard 当作认证服务故障 |

用例通过 `identity.Current(ctx)` 读取 `Subject`、`AccountID`、`PersonaID` 和 `TenantID`。可选标识缺失时为空字符串，`X-Tenant-Id` 不能为主体设置租户。需要租户隔离的操作应先核验身份和租户，再按授权范围访问数据。
