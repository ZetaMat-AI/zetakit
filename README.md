# ZetaKit

ZetaKit 是一组可以按需导入的 Go 组件。模块路径为 `github.com/ZetaMat-AI/zetakit`，需要 Go 1.27 或更高版本。

| 包 | 什么时候用 |
| --- | --- |
| [apperr](apperr/error.go) | 定义错误类别、业务码和公开消息，保留内部错误链。仅依赖标准库。 |
| [httperr](httperr/echo.go) | 在 Echo v5 统一将应用错误转换为 HTTP 状态和 JSON 响应。 |
| [connectclient](connectclient/client.go) | 创建进程内或远程 gRPC 客户端，为并发的一元调用隔离元数据。 |
| [connecterr](connecterr/connect.go) | 在服务边界转换应用错误与 Connect 状态码，避免对外暴露下游错误详情。 |
| [set](set/interface.go) | 对可比较的值去重、求并集、交集和差集。并发读写用 [SyncSet](set/sync_set.go)。 |
| [ipset](ipset/set.go) | 匹配 IPv4、IPv6 和 CIDR。先完成配置，再共享给多个协程读取。 |
| [identity](identity/policy.go) | 将已验证主体绑定到上下文，按精确权限码组合 `Any` 和 `All`。 |
| [messaging](messaging/message.go) | 用统一消息契约封装发送、消费和 Outbox 转发，适配器由调用方提供。 |

`set`、`ipset`、`identity` 和 `messaging` 只依赖标准库和本模块的基础包。使用它们无需启动 RPC 服务、消息队列或数据库。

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

### 普通 HTTP

使用 Echo v5 时，导入 `github.com/ZetaMat-AI/zetakit/httperr`，在创建路由器时注册一次。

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

服务端调用 `mapper.ToConnect(err)`，客户端用 `apperr.IsCode(mapper.FromConnect(err), userNotFound)` 判断。业务码通过 `google.rpc.ErrorInfo.reason` 传输，需匹配 `^[A-Z][A-Z0-9_]{1,61}[A-Z0-9]$`。域名、业务码与状态必须匹配。未注册、无效或重复的详情会被忽略，客户端使用本地固定文案。包级函数 `connecterr.ToConnect` 和 `connecterr.FromConnect` 只映射状态，不传递业务码。

## 在本地项目中使用

假设调用方和 `zetakit` 位于同一父目录。在调用方的模块根目录运行以下命令，按实际目录调整相对路径。

```sh
go mod edit -require=github.com/ZetaMat-AI/zetakit@v0.0.0
go mod edit -replace=github.com/ZetaMat-AI/zetakit=../zetakit
```

在代码中导入需要的包，例如 `github.com/ZetaMat-AI/zetakit/connectclient`，再执行 `go mod tidy`。`v0.0.0` 用于本地替换。应用层和协议适配器要导入同一个 `apperr` 包，确保能识别同一错误类型。

## 选择客户端

- 进程内调用使用 `connectclient.NewInProcess(server)`。先在 `*connect.Server` 注册服务，调用超时由传入的 `ctx` 控制。
- 远程调用使用 `connectclient.NewRemote(endpoint, opts...)`。端点只包含协议、主机和可选端口，明文 HTTP 仅允许回环 IP。请求默认超时 3 秒，更多配置见[客户端选项](connectclient/options.go)。

将返回值的 `client.Connect` 传给生成的客户端构造函数。在进程启动时创建并复用，停止时调用 `client.CloseIdleConnections()` 释放空闲连接。

需要隔离并发请求的元数据时，使用 `connectclient.Unary(ctx, method, req)`，其中 `method` 是生成的一元方法。它保留上下文中的值和截止时间，但会创建新的客户端元数据。需要显式设置请求头或读取响应头时，使用 `connect.NewClientContext(ctx)` 并直接调用生成方法。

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
go build ./...
```
