# Gnosys JWT 中间件

`github.com/ZetaMat-AI/zetakit/contrib/gnosys` 提供兼容 `gnosys-security-core 1.0.15` 的两种 `auth.Authenticator`。它随 ZetaKit 主模块发布。Connect 和普通 Echo 路由共用 [auth.Guard](../../auth/guard.go)，不需要再写 Bearer 解析或鉴权拦截器。

## 在脚手架中启用

在 `internal/bootstrap/extensions.go` 注册一个构造函数，将接收请求的进程设为 `auth.enabled: true`。示例选择 Java 网关签发的内部令牌，公钥文件路径由项目注入，缺失时启动失败。

```go
import (
    "os"

    "github.com/ZetaMat-AI/zetakit/auth"
    "github.com/ZetaMat-AI/zetakit/contrib/gnosys"
    "go.uber.org/fx"
)

func newAuthenticator() (auth.Authenticator, error) {
    publicKey, err := os.ReadFile(os.Getenv("INTERNAL_JWT_PUBLIC_KEY_FILE"))
    if err != nil {
        return nil, err
    }
    return gnosys.NewRS256(publicKey,
        gnosys.WithAudience("materials"),
        gnosys.WithChannel("iam"),
    )
}
```

在已有的 `Extensions` 函数内加入 `fx.Provide(newAuthenticator)`。如果该进程直接接收 Java `JwtUtil` 签发的 HMAC 访问令牌，将构造函数替换为以下实现。

```go
func newAuthenticator() (auth.Authenticator, error) {
    secret := []byte(os.Getenv("GNOSYS_SECURITY_JWT_SECRET"))
    defer clear(secret)
    return gnosys.NewHMAC(secret)
}
```

一个入口使用一种模式。不要在验签失败后尝试另一种算法。示例中的 `materials` 和 `iam` 需与签发配置一致。签发方不设置 `aud` 时，省略 `WithAudience`。认证器不会读环境变量、磁盘或项目配置。

| 设置 | HMAC 访问令牌 | RS256 内部令牌 |
| --- | --- | --- |
| 默认签发者 | `gnosys-cloud` | `gnosys-internal-auth` |
| 密钥 | 原始 UTF-8 字节，至少 32 字节，按 JJWT 的长度规则固定 HS256、HS384 或 HS512 | PEM 格式的 RSA 公钥，至少 2048 位。默认 `kid=gnosys-internal-v1` |
| 用途 | 仅接受未设置用途的访问令牌。拒绝 refresh、MFA 挑战和内部令牌 | 要求 `type=internal` 和非空 `auth_channel` |
| 时钟偏差 | 默认 0 | 默认 5 秒 |

使用 `WithIssuer`、`WithLeeway` 覆盖默认值。两种模式都要求 `exp` 和非空 `sub`，校验已提供的 `iat`、`nbf`。未配置受众时拒绝携带受众的令牌。RS256 公钥轮换时用 `WithKeyID` 指定主键 ID，用 `WithAdditionalPublicKeys(map[string][]byte{previousID: previousPEM})` 加入过渡期公钥。初始化时解析公钥，未知或缺失的 `kid` 一律拒绝。

## 如何判断访问权限

- `sub` 对应 `identity.Principal.Subject`。`aid`、`pid`、`tenant` 精确转换成十进制字符串，分别写入 `AccountID`、`PersonaID`、`TenantID`。缺失字段为空。用例从 `identity.Current(ctx)` 读取主体并检查资源归属。
- `aud` 限定接收服务。`auth_endpoint` 作为 Proto 权限规则的 `audience`，不从请求头推断。没有端别时不满足指定端别的策略。`WithChannel` 可额外限定登录渠道。
- `scope` 数组提供权限码，`roles` 元素统一为带 `ROLE_` 前缀的角色。角色 `editor` 对应 `ROLE_editor`，不会自动获得同名的业务权限。
- `mfa_verified=false` 只授予 `ROLE_PRE_AUTH`，不会回查权限。此时主体仍满足仅登录策略。要求完成 MFA 的接口应检查具体权限码。
- 主体已绑定租户时，非空的 `X-Tenant-Id` 必须与其一致，重复或冲突返回 403。请求头不能赋予租户身份。租户隔离仍需在数据访问时落实。

## 可选的 IAM 权限回查

将实现了以下签名的函数通过 `gnosys.WithAuthorityProvider(loadAuthority)` 传给构造函数。

```go
func(ctx context.Context, accountID int64) (*gnosys.Authority, error)
```

只对有 `aid`、没有 `pid` 和 `tenant`，且渠道为空或 `iam` 的主体查询账号权限。返回非空指针时整体替换角色和权限。撤销全部授权应返回 `&gnosys.Authority{}, nil`。

**与 Java 一致的回退行为**　未提供查询函数、查无结果或普通查询错误时，继续使用签名覆盖的权限。这不能保证即时撤权。请求取消或超时直接返回错误。组件不提供远程 IAM 客户端、会话吊销或令牌签发。
