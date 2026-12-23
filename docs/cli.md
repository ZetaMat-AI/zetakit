# ZetaKit CLI 参考

[返回首页](../README.md) · [命令](#命令与参数) · [生成规则](#生成器会修改哪些文件) · [Make 与 Just](#make-与-just) · [诊断](#检查和排障) · [升级](#升级已有项目) · [本地源码](#使用本地源码)

本页对应 CLI `v1.9.0` 和模板 `1.5.0`。第一次使用请先[创建 shop](../README.md#创建第一个服务)。下文以该项目为例，命令按任务独立列出。已经创建过的模块不用重复添加。

> 从 `1.4.0` 之前的模板升级时，逐一核对所有入口的鉴权配置，找回旧工作区里未提交的手写测试。`doctor` 分别显示 CLI、内置模板、项目锁定模板和实际运行库（含 `replace`）。新项目默认使用核心库 `v1.7.1`，升级补丁保留已有项目的依赖选择。

## 命令与参数

`zetakit help`、`zetakit -h` 和 `zetakit --help` 可查看命令列表。方括号表示可选项，尖括号表示需要替换的值。

```text
zetakit init -module example.com/myapp [-dir .] [-local]
zetakit add module <name> [--empty] [-dir .] [--dry-run]
zetakit add client <target> --to <caller> [-dir .] [--dry-run]
zetakit proto-deps [-dir .] [--dry-run]
zetakit generate [-dir .] [--dry-run]
zetakit version
zetakit doctor [-dir .]
zetakit upgrade [-dir .] [--dry-run]
```

- `-dir` 默认为当前目录，指向生成项目的根目录。CLI 不会从子目录向上查找清单。`add` 的选项写在模块名之后。
- `--dry-run` 预览变更。添加模块和校验契约时仍会运行 Buf、Go 工具并使用临时目录和缓存。`init` 和 `doctor` 不接受该参数。
- `zetakit version` 或 `zetakit --version` 查看 CLI 和模板版本。用源码编译、`go run` 或本地替换运行时，CLI 可能显示开发版本。运行时依赖以业务项目实际的 `go.mod` 为准。

### 初始化项目

从新项目的父目录运行。`-module` 是 Go 导入路径，`-dir` 是本地目录，二者可以不同。

```sh
zetakit init -module example.com/shop -dir shop
cd shop
APP_ENV=local go run ./cmd/server -check-fx
```

`init` 写入 Go 模块、Server 与 Gateway、启动配置、Buf 配置、项目指南和检查工具。按 `buf.lock` 导出依赖后执行 `go mod tidy`。已存在的 `.gitignore` 会保留，其他目标文件冲突时停止。对于已有业务项目，先在独立目录创建参考项目，分步接入需要的能力。

使用 Go 1.27+ 和支持 v2 配置的 Buf。项目的 [buf.gen.yaml](../cmd/zetakit/templates/project/buf.gen.yaml.tmpl) 通过 `go tool protoc-gen-go`、`go tool protoc-gen-connect-go` 调用 `go.mod` 声明的插件。第一次执行需要可用的 Go 模块来源和 Buf 依赖缓存或网络访问。

### 新增模块

```sh
zetakit add module order --dry-run
zetakit add module order
```

- 名称采用小写下划线形式，例如 `order`、`purchase_order`。每段以英文字母开头，后续可含数字。不能用 Go 关键字、`server`、`gateway`、`zetakit`、`main`、`internal`、`vendor`、`testdata`。
- CLI 检查将要写入的目录和注册表，在独立目录生成协议代码，按清单从 9001 开始选择第一个未分配的端口。不会扫描操作系统端口占用情况。
- 新模块注册到默认 Server、远程 Server、混合 Server 和 Gateway。混合配置将第一个模块设为本地，随后添加的模块设为远程。保留配置中的 `  # zetakit:modules` 插入行及其两格缩进。
- 默认生成 `Put`、`Get`、`Record` 和内存仓储。`zetakit add module billing --empty` 则生成空服务，保留客户端、端口、权限表和装配。第一条 RPC 需要自行定义契约和用例。

例如给空模块添加第一个 RPC，可将 `api/proto/billing/v1/billing.proto` 换成以下内容。模块路径按实际项目调整。

```proto
syntax = "proto3";

package billing.v1;

import "zetakit/v1/options.proto";

option go_package = "example.com/shop/gen/go/billing/v1;billingv1";

service BillingService {
  rpc GetBalance(GetBalanceRequest) returns (GetBalanceResponse) {
    option (zetakit.v1.method) = {
      operation: QUERY
      permission: {has: "billing:balance:read"}
    };
  }
}

message GetBalanceRequest {
  string account_id = 1;
}

message GetBalanceResponse {
  int64 amount_minor = 1;
}
```

执行 `make generate` 后，打开 `internal/modules/billing/application/query/get_balance.go`。默认方法返回 `FailedPrecondition`，需自行实现账户可见范围、输入校验和余额查询。空模块没有预置存储依赖，在 `application/query/service.go` 添加构造参数，在 `internal/bootstrap/billing/module.go` 绑定实际提供者。

### 声明客户端

先创建 `order` 和带示例方法的 `inventory`，再声明调用关系。

```sh
zetakit add client inventory --to order --dry-run
zetakit add client inventory --to order
```

- `inventory` 提供服务，`order` 使用服务。命令声明整项服务依赖。新增、改名和删除方法只需改 Proto 并运行 `make generate`。
- 命令会在临时目录重新生成目标模块的 Go 契约并与 `gen/go` 比对。提示 `missing or stale` 时先运行 `make generate`，再添加依赖。
- 首次添加时，CLI 在 `configs/order.yaml` 的 `clients` 下插入库存地址。保留两格缩进的 `# zetakit:clients` 插入行。已经启用 Nacos 发现的配置会使用服务名。已有依赖不会因重复执行命令而重写地址。
- 自依赖、循环依赖、指向未知模块或手工写入重复依赖都会被拒绝。存在反向调用需求时，先确定数据归属，可由第三个上层用例协调两者。
- CLI 当前没有删除模块、删除客户端或重命名模块的子命令。不要仅删除目录或只改清单。已有项目做此类迁移时需要一起核对调用方、注册表、配置、契约和锁文件。

详细的 Fx 注入与真实请求见[订单调用库存](scaffold.md#跨模块调用)。

## 生成器会修改哪些文件

### 三条命令的区别

| 操作 | 更新什么 | 何时使用 |
| --- | --- | --- |
| `make proto-deps` 或 `zetakit proto-deps` | 按 `buf.lock` 导出 `api/third_party` 下的依赖副本 | 克隆后修复 IDE 导入，不需要重建业务代码时 |
| `zetakit generate` | 用 `buf build` 读取当前契约，更新 ZetaKit 维护的入站和出站代码、用例骨架及文件基线 | 单独预览或同步框架生成物 |
| `make generate` | 依次执行 `proto-deps`、`buf lint`、`buf generate` 和 `zetakit generate` | 日常新增或修改 Proto 后 |

`zetakit generate --dry-run` 会列出 `create`、`update`、`remove` 和需手工处理的路径。它不预览 Buf 将写入的 `gen/go`。多个步骤分别执行，后一步失败时前面的 Buf 产物可能已经改变。处理错误后重新生成并检查完整差异。

### 文件归属

| 文件 | 建议的修改方式 |
| --- | --- |
| `api/proto/<模块>/v1/*.proto` | 手写契约，遵守已发布字段的兼容性。删除字段后保留编号和名称为 `reserved` |
| `api/proto/zetakit/v1/options.proto` | CLI 提供的公共注解。升级时与新版本定义核对，业务规则写在各模块契约中 |
| `buf.yaml`、`buf.lock`、`buf.gen.yaml` | 分别声明依赖、固定版本、配置插件。调整依赖后运行 `buf dep update`，审查锁文件差异 |
| `api/third_party` | IDE 使用的导出副本，默认被忽略。不要加入 Buf 业务模块路径或在副本上开发 |
| `gen/go` | Buf 输出。用 `make generate` 更新，避免手工维护 |
| `ports/inbound`、`application/permission`、`adapters/inbound` 和 `internal/bootstrap/*/*.gen.go` 中带生成标记的文件 | 从 Proto 或模块声明生成。把定制逻辑放入独立手写文件 |
| `application/{command,query}/*.go` | 新方法缺少文件时生成骨架。开发者维护实现、构造函数和调用方，调整字段或签名时同步迁移 |
| `domain`、手写的 `ports/outbound`、存储适配器、`internal/bootstrap/<模块>/module.go` | 由业务项目维护。下游客户端对应的 `*.gen.go` 另由 CLI 更新 |
| `configs/*.yaml` | 根据实际进程修改。标准配置中保留 CLI 的插入标记 |
| `internal/modules/<模块>/AGENTS.md` | 注解服务的方法表由 CLI 同步。团队维护的说明放到 `.agent/modules/<模块>.md` |

[项目清单](scaffold.md#项目清单与锁文件)记录模块、端口和依赖，`zetakit.lock` 记录模板版本和文件的 SHA-256 基线。基线也用于评估升级补丁，出现在锁文件里的业务文件仍然可以按上表修改。两个文件都要提交。`go.mod`、`go.sum` 与 `gen/go` 不属于这份文件哈希清单。

### 改名、删除或移动 RPC

1. 在 Proto 中修改方法，保留仍需要的 service 声明。删除最后一个方法时移除不再使用的导入和服务级授权，保留显式空服务。
2. 运行 `zetakit generate --dry-run`。生成器比对原有入站接口与新接口，只有从接口移除、由 CLI 管理且内容仍匹配基线的普通用例文件才会列为 `remove`。
3. 执行 `make generate`。出现 `warning: RPC removed` 表示相应实现已保留，需要手动迁移或确认后移除。原实现可能仍引用已经消失的 DTO。切换 `QUERY` 和 `COMMAND` 时同时检查旧包和新包。
4. 搜索受影响的调用、客户端、权限、测试和文档。运行 `make check`、`make doctor`，再对新旧调用路径做业务验证。

[生成器实现](../cmd/zetakit/retire.go)不会从目录名或锁文件单独推测业务文件归属。没有旧入站接口时，不会据此清理未知文件。对现有受管文件的手改冲突也不会自动合并。

## Make 与 Just

在生成项目根目录运行 `make help`。安装 Just 后可用 `just --list`，项目的 [justfile](../cmd/zetakit/templates/project/justfile.tmpl) 转调同一份 [Makefile](../cmd/zetakit/templates/project/Makefile.tmpl)。多个进程分开运行。

| Make | Just | 用途 |
| --- | --- | --- |
| `make server` | `just server` | 默认启动组合服务 |
| `make server CONFIG=configs/server.mixed.yaml` | `just server configs/server.mixed.yaml` | 指定启动配置 |
| `make gateway` | `just gateway` | 启动纯转发网关 |
| `make run SERVICE=order` | `just run order` | 启动指定独立服务 |
| `make fx SERVICE=server CONFIG=configs/server.remote.yaml` | `just fx server configs/server.remote.yaml` | 校验一个入口和配置 |
| `make fx-all` | `just fx-all` | 发现所有入口和同名配置变体，逐一校验 |
| `make add-module NAME=order` | `just add-module order` | 创建带示例的模块。空模块使用 CLI 的 `--empty` |
| `make add-client NAME=inventory TO=order` | `just add-client inventory order` | 添加下游客户端 |
| `make proto-deps` | `just proto-deps` | 导出第三方 Proto |
| `make generate` | `just generate` | 从 Proto 更新协议与项目代码 |
| `make fmt` | `just fmt` | 用 gofmt 写回 `cmd`、`internal` 下除 `*.gen.go` 外的 Go 文件 |
| `make lint` | `just lint` | 检查格式，运行 go vet、golangci-lint 和 Buf lint |
| `make test` | `just test` | `go test -race -count=1 ./...` |
| `make build` | `just build` | 编译当前 Go 模块 |
| `make check` | `just check` | 执行 lint、测试、构建、Fx 检查，再运行 `go mod tidy -diff` 和 `go mod verify` |
| `make doctor` | `just doctor` | 比对契约及生成物，并运行 Fx 检查 |

默认 `SERVICE=server`。`CONFIG` 为空时读取 `configs/<入口名>.yaml`。按需用 `ZETAKIT` 指定 CLI 路径，或用 `GOLANGCI_LINT` 指定与项目版本匹配的工具。当前模板通过 `go run` 调用 golangci-lint `v2.16.0`，第一次运行要能取得依赖。

## 检查和排障

### 选择检查范围

1. **只改用例**，先跑 `go test -race -count=1 ./internal/modules/order/...`。看到 `[no test files]` 只说明对应包没有被执行的测试。为业务拒绝、权限、重复请求和成功结果补充断言。
2. **改 Proto 或依赖装配**，执行 `make generate`、`make check`、`make doctor`。`check` 不触发重新生成。`doctor` 会调用 Buf 将契约输出到临时目录作比对，还会检查注册表、锁定文件和工具，执行项目的 Fx 检查程序。只在可信项目中运行。
3. **改启动配置**，先执行 `make fx SERVICE=order` 或 `make fx-all`，然后实际启动服务，核对探针、日志与一次业务调用。Fx 校验不执行数据库连接、注册中心订阅或服务监听。
4. **需要容器检查**，项目提供 `dagger check`，依赖 Docker 和 Dagger。使用本地示例配置时运行 `dagger call --app-env=local fx`。Dagger 缺失时 `doctor` 输出 `optional: Dagger unavailable`，不影响本地 Go 检查。

新项目仅忽略测试二进制、覆盖率报告等本地产物。手写 `*_test.go` 随业务代码提交。`make generate` 可恢复本地 Proto 依赖和注解模块的权限测试，无法恢复手写断言。已有项目应检查 `.gitignore`，用 `git ls-files "*_test.go"` 核对已跟踪的测试。

### 根据错误定位

| 输出或现象 | 原因和处理 |
| --- | --- |
| `resolve buf.lock` 或 `Buf did not resolve locked dependencies` | 核对 `buf --version`、网络或 Buf 缓存。确认 `buf.yaml` 与 `buf.lock` 来自同一版本，先执行 `zetakit proto-deps --dry-run` |
| `missing zetakit.lock` | 清单已经拆分但文件缺失。从同一版本恢复锁文件，不要根据当前工作树重建哈希 |
| `zetakit.yaml does not match module registry` | 核对 `internal/bootstrap/server/modules.gen.go`、Gateway 注册表、模块目录、清单和锁文件，检查合并是否遗漏文件 |
| `missing zetakit:modules marker` / `expected one zetakit:clients marker` | 从版本控制或同版模板核对插入行，保留正确缩进且只出现一次 |
| `missing service annotations` | 已托管模块的服务声明消失或所有方法注解被移除。恢复正确服务名和方法注解。确实移除最后一个方法时保留空服务 |
| `native client only` | 不能自动映射该方法的协议边界。检查流式方法、跨包消息、Go 字段名冲突和[生成限制](scaffold.md#生成边界) |
| `is untracked or modified, refusing to overwrite` | 保护机制检测到受管路径被修改或由其他文件占用。先保留变更，比较原版、工作树和生成预览，再将定制逻辑迁出受管文件 |
| `client dependency cycle` | `--to` 指向调用方。沿 `modules.<调用方>.clients` 检查反向依赖和自调用 |
| `missing clients.inventory` | 本地订单服务需要库存客户端。Server 可将库存放到 `modules` 或 `clients` 之一，独立订单服务用 `clients` |
| `internal/bootstrap/.zetakit.lock` 已存在 | 这是生成期间的互斥文件。先确认没有生成进程正在写入，并检查上次命令是否中断。项目根目录的 `zetakit.lock` 需要长期保留 |
| `server requires TLS outside loopback` | 本地示例使用 `127.0.0.1`。非回环监听需配置服务证书和私钥，跨主机客户端使用 HTTPS |

## 升级已有项目

架构规则由项目自行维护。升级补丁会解除 `dagger/architecture/` 的旧文件基线，保留目录中的源码。`doctor` 不再运行这些规则。需要继续自动检查时，审查补丁中的 Makefile、justfile 和 Dagger 入口，保留项目需要的调用。

CLI、项目模板和运行时依赖分开升级。更新 CLI 后，现有项目仍使用它自己的 `go.mod`、启动配置和文件基线。

1. 保存当前变更，记录原 CLI 版本。阅读[版本标签](https://github.com/ZetaMat-AI/zetakit/tags)，安装目标版本并确认 `zetakit version`。
2. 在可信项目根目录运行预览。预览只打印迁移说明和拟议差异。

```sh
zetakit upgrade --dry-run
```

3. 准备好审核时，生成两个本地文件。若已有同名产物，先核对来源并另存，命令不会覆盖它们。

```sh
zetakit upgrade
cat zetakit-migration.md
if test -s zetakit-upgrade.patch; then
  git apply --check zetakit-upgrade.patch
fi
```

4. 阅读补丁和所有 `Review manually` 条目。CLI 跳过 `go.mod`、`configs/` 和业务 Proto，公共注解 `api/proto/zetakit/v1/options.proto` 则可能进入补丁。保留手写实现，核对依赖、权限策略、路由和检查工具。空补丁无需应用。
5. 对已审核且通过预检的非空补丁，先执行 `git apply zetakit-upgrade.patch`，再合并需要手工处理的文件。根据迁移内容更新依赖后执行下列步骤。

```sh
go mod tidy
make generate
make check
make doctor
git status --short
git diff --check
```

最后重新启动受影响的入口，验证读写、鉴权和下游调用。若需撤回，按升级前保存的版本一起恢复业务源码、配置、依赖、生成物和两份清单，切回原 CLI 后复验。

### 旧项目的不同起点

| 项目现状 | 迁移方式 |
| --- | --- |
| 已有 `zetakit.yaml` 和 `zetakit.lock` | 以锁文件的 `template_version` 为准。当前 CLI 接受版本 2 清单、模板 `1.5.0`，也兼容已经拆分的 `1.2.0`、`1.3.0`、`1.4.0` 模板项目 |
| 版本 2 单文件清单 | 保留原始基线，运行 `zetakit generate --dry-run`。允许直接生成时，运行 `zetakit generate` 拆分出锁文件。若提示模板需要迁移，先走升级补丁流程 |
| 版本 1 清单 | 用升级流程迁移。原有逐方法客户端改为整项服务依赖，重点核对定制适配器、入站接口拆分和旧权限实现 |
| 没有清单或版本不受支持 | 在新目录创建参考项目，按原端口和依赖关系重建模块，逐项迁入业务逻辑。不要直接在原项目执行 `init` |

## 使用本地源码

调试生成器时，可以让新项目同时使用本地 CLI、核心模块和 Nacos 模块。以下命令从 ZetaKit 仓库根目录执行，要求同级的 `shop-local` 目录尚不存在。示例使用本地 Git 克隆，内容对应当前已提交版本。

```sh
mkdir ../shop-local
git clone --local . ../shop-local/zetakit
cd ../shop-local
go run -C zetakit ./cmd/zetakit init -module example.com/shop -dir .. -local
go run github.com/ZetaMat-AI/zetakit/cmd/zetakit version
make add-module NAME=order
make generate
APP_ENV=local make doctor
```

`-local` 要求目标目录内部已有 `zetakit/go.mod`，模块名为 `github.com/ZetaMat-AI/zetakit`。模板为核心模块和 `contrib/nacos` 生成相应的 `replace`，Makefile 通过 `go run` 使用本地 CLI。此时 `version` 可能显示 `go.mod` 中声明的 `v1.7.1`。用 `go list -m github.com/ZetaMat-AI/zetakit` 确认实际替换目录。上例中继续修改 `shop-local/zetakit` 才会影响该示例项目。

如果只想让已有项目导入相邻目录的源码，见[本地模块替换](components.md#在本地项目中使用)。同时使用 Nacos 时还需核对独立模块的替换路径。发布前去掉开发机路径，选择已发布版本并重新验证。
