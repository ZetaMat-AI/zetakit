# 本地缓存和共享订阅

[返回首页](../README.md) · [缓存与索引](#store-和-indexer) · [共享监听](#sharedinformer) · [版本化快照](#版本化快照同步) · [接入数据源](#数据源契约) · [故障排查](#故障排查)

[`cache`](../cache) 仅依赖 Go 标准库，适合从权威数据源重建的进程内视图。一个批次内同一对象的多次变化可以合并。需要逐条可靠处理或跨进程恢复时，参见[领域事件与消息](events.md)。

| 需求 | 入口 |
| --- | --- |
| 按 ID 增删改查和批量替换 | [NewStore(key)](../cache/store.go) |
| 按分组、标签等检索对象 | [NewIndexer(key, indexers)](../cache/indexer.go) |
| 多个调用方共享一个数据源和索引，各自接收变更 | [NewSharedInformer(source, key, indexers, report)](../cache/informer.go) |
| 多种资源组成一个不可分割的视图，需要自定义批次合并 | [NewReflector(source, apply, report)](../cache/reflector.go) |

设计参考了 client-go v0.35.1 的 [Store](https://github.com/kubernetes/client-go/blob/v0.35.1/tools/cache/store.go#L38-L67)、[索引](https://github.com/kubernetes/client-go/blob/v0.35.1/tools/cache/thread_safe_store.go#L40-L60) 和 [SharedInformer](https://github.com/kubernetes/client-go/blob/v0.35.1/tools/cache/shared_informer.go#L96-L134)。

## Store 和 Indexer

如果在 [`shop` 项目](../README.md#创建第一个服务)中接入，直接在模块根执行 `go get github.com/ZetaMat-AI/zetakit/cache@v1.7.0`。该命令会将整个 ZetaKit 核心模块升级到 `v1.7.0`，请审查 `go.mod` 和 `go.sum` 的变化并运行项目检查。

以下示例按工具 ID 存储对象，并按所属服务建立索引。在空目录准备 Go 模块，把代码保存为 `main.go`，运行 `go run .`。

```sh
go mod init example.com/tools
go get github.com/ZetaMat-AI/zetakit/cache@v1.7.0
```

```go
package main

import (
	"fmt"
	"log"

	"github.com/ZetaMat-AI/zetakit/cache"
)

type Tool struct {
	ID     int64
	Server string
	Name   string
}

func key(t Tool) int64 { return t.ID }

var indexes = cache.Indexers[Tool]{
	"server": func(t Tool) ([]string, error) {
		return []string{t.Server}, nil
	},
}

func main() {
	tools, err := cache.NewIndexer(key, indexes)
	if err != nil {
		log.Fatal(err)
	}
	tool := Tool{ID: 7, Server: "materials", Name: "search"}
	if err := tools.Add(tool); err != nil {
		log.Fatal(err)
	}
	next := Tool{ID: 7, Server: "catalog", Name: "search"}
	if err := tools.Apply([]cache.Change[int64, Tool]{
		{Kind: cache.Modified, ID: 7, Object: next},
	}); err != nil {
		log.Fatal(err)
	}
	for _, server := range []string{"materials", "catalog"} {
		ids, err := tools.IndexKeys("server", server)
		if err != nil {
			log.Fatal(err)
		}
		fmt.Println(server, ids)
	}
}
```

工具从 `materials` 移到 `catalog` 时，对象和两边的索引在同一个批次内更新。

```text
materials []
catalog [7]
```

### 主键和批量写入

主键类型 `K comparable` 由 `KeyFunc[K, T]` 推断，支持整数、字符串和字段均可比较的结构体。键必须能安全作为 Go map 的键，并且与自身相等。避免 NaN 和包含不可比较动态值的接口。

以下函数使用服务和工具名作为组合主键。若服务名变化，主键也会变化，需要在一个 `Apply` 批次中删除旧键并添加新键。

```go
type ToolKey struct {
	Server string
	Name   string
}

func newByName() (cache.Store[ToolKey, Tool], error) {
	return cache.NewStore(func(t Tool) ToolKey {
		return ToolKey{Server: t.Server, Name: t.Name}
	})
}
```

| 操作 | 语义 |
| --- | --- |
| `Get(obj)`、`GetByKey(id)` | 分别按对象提取的键和指定键查询，返回对象和是否存在 |
| `Add`、`Update` | 按主键插入或覆盖完整对象 |
| `Delete`、`DeleteByKey` | 删除不存在的键也会成功 |
| `Replace(objects)` | 用完整列表替换，移除未列出的对象，拒绝重复键 |
| `Apply(batch)` | 只应用给定的增量，同批同一键只保留最终结果。主键不符、未知变更类型或索引计算失败时，整批不写入 |

所有读写方法支持并发调用。每次查询观察一个已提交批次，连续两次查询之间仍可能发生更新。传入对象、读取结果和回调参数中的引用数据都按只读使用。修改 map、指针或切片指向的数据前，先复制对象和相关字段。

### 二级索引

- `ListKeys` 和 `IndexKeys` 都返回 `[]K`，索引名称和检索值为字符串。`ByIndex(name, value)` 返回匹配对象，`Index(name, obj)` 返回与传入对象共享任一索引值的对象，多值命中按主键去重。`ListIndexFuncValues` 列出该索引的所有现存值。列表和索引查询没有固定顺序。
- `AddIndexers` 一次性为存量对象补齐新索引。名称重复、函数为空或计算失败时，不安装本批索引。已安装的索引函数不能通过同名注册替换。
- `KeyFunc` 和 `IndexFunc` 应当是纯函数。索引函数在锁内运行，禁止回调缓存或执行阻塞 I/O。

## SharedInformer

一个实例处理一种资源，所有订阅者复用同一条监听流。同一服务的不同进程各自建立监听。`SharedInformer[K, T, V]` 使用 `cache.ListWatch[[]T, []cache.Change[K, T], V]` 作为数据源。主键 K 和版本游标 V 相互独立，游标可使用 map。

以下函数沿用 `Tool`、`key` 和 `indexes`，另导入 `context` 和 `time`。它注册一个订阅者，等待首次同步后读取一次索引，然后取消并等待退出。调用方提供[数据源](#数据源契约)。常驻服务应在服务启动时运行一次，多个请求复用 `GetStore()` 或 `GetIndexer()`，服务停止时再取消和等待。

```go
type ToolSource = cache.ListWatch[[]Tool, []cache.Change[int64, Tool], int64]

func readOnce(ctx context.Context, source ToolSource) ([]Tool, error) {
	report := func(_ context.Context, err error) { log.Print(err) }
	informer, err := cache.NewSharedInformer(source, key, indexes, report)
	if err != nil {
		return nil, err
	}
	reg, err := informer.AddEventHandler(cache.ResourceEventHandlerFuncs[Tool]{
		AddFunc:    func(t Tool, initial bool) { fmt.Println("add", t.ID, initial) },
		UpdateFunc: func(old, next Tool) { fmt.Println("update", old.ID, next.Server) },
		DeleteFunc: func(old Tool) { fmt.Println("delete", old.ID) },
	})
	if err != nil {
		return nil, err
	}

	life, cancel := context.WithCancel(ctx)
	done := make(chan error, 1)
	go func() { done <- informer.Run(life) }()
	defer func() {
		informer.RemoveEventHandler(reg)
		cancel()
		<-done
	}()

	wait, stop := context.WithTimeout(ctx, 5*time.Second)
	defer stop()
	if !informer.WaitForCacheSync(wait) {
		if err := wait.Err(); err != nil {
			return nil, err
		}
		return nil, fmt.Errorf("informer stopped before initial sync")
	}
	return informer.GetIndexer().ByIndex("server", "materials")
}
```

### 就绪和恢复

首次 `List` 的结果与 `Watch` 的第一批变化一起提交。即使没有增量也要发送空批次。是否可以使用缓存取决于调用方的实时性要求。

| 问题 | 判断方式 | 断线时 |
| --- | --- | --- |
| 是否完成过首次同步 | `informer.HasSynced()` 或 `WaitForCacheSync(ctx)` | 同步成功过就保持为真，不等待回调完成 |
| 某个订阅者是否处理完初始回放 | `reg.HasSynced()` | 只表示首次回放进度 |
| 监听是否处于同步状态 | `version, ok := informer.LastSyncVersion()` | 返回最后提交的游标和 `false`，旧缓存仍可读 |
| 是否有一份与版本一起发布的完整视图 | `snapshot, ok := reflector.Current()` | 返回零值和 `false`，需要等待或回源 |

重新连接时从最后成功的游标续接。游标过期后重新 `List`，对已消失的对象发出删除通知，保留的对象发出更新通知，新增对象发出添加通知。即使字段没有变化，保留对象也可能收到更新。需要强一致性时应核对权威数据源。

`GetStore`、`GetIndexer` 返回只读的实时视图。运行中添加索引使用 `informer.AddIndexers`。一个 Informer 实例只能运行一次。退出后不能重新启动，也不能再添加订阅。

### 通知顺序和慢订阅者

先提交数据及全部索引，再发出通知。首次回放的 `OnAdd` 带有 `initial=true`，包括运行中新增的订阅者。之后每个注册顺序接收通知，更新同时携带新旧对象，删除携带最后已知对象。同一 ID 在一批里从 A 改为 B 又改为 C，订阅者只看到 A 到 C。回调执行时缓存可能已推进到更新的批次。

每个注册有[独立工作协程和最多 16 个待处理批次](../cache/handler.go)。队列满时发布者等待，不持有缓存锁，但会拖慢后续批次的同步。回调应及时返回，耗时操作交给业务工作队列。`RemoveEventHandler(reg)` 可在回调中调用，不等待正在执行的回调，尚未处理的通知可能丢弃。取消 `Run` 的上下文会停止监听，`Run` 在退出前等待回调结束。

## 版本化快照同步

需要在一次读取中得到版本和完整数据时，用 `Reflector`。它逐批调用 `apply(ctx, old, batch)`，成功后同时发布新视图和新游标。调用者用一次 `Current()` 固定视图，整个操作读同一份快照。

例如，批次包含完整的工具覆盖值和待删除 ID。用 `maps.Clone` 拷贝旧表，保留已发布的视图。以下函数另导入 `context` 和 `maps`，`Tool` 的字段均为值类型。

```go
type Delta struct {
	Upsert []Tool
	Delete []int64
}

func apply(ctx context.Context, old map[int64]Tool, delta Delta) (map[int64]Tool, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	next := maps.Clone(old)
	if next == nil {
		next = make(map[int64]Tool)
	}
	for _, t := range delta.Upsert {
		next[t.ID] = t
	}
	for _, id := range delta.Delete {
		delete(next, id)
	}
	return next, nil
}
```

数据源实现 `cache.ListWatch[map[int64]Tool, Delta, V]`，通过 `cache.NewReflector(source, apply, report)` 构造。检查构造错误后，在服务生命周期中运行 `reflector.Run(ctx)`。该方法阻塞到取消，返回 `ctx.Err()`。同一实例不能同时运行多个循环。上一次退出后再次运行会重新 `List`。

## 数据源契约

[`ListWatch[T, B, V]`](../cache/listwatch.go) 的 T 是完整视图，B 是一批变化，V 是数据源自己的版本标记。V 可以是单个游标，也可以是一组版本。框架不会比较或深拷贝这些值。

按资源传递增量时，批次可包含 [`[]cache.Change[K, T]`](../cache/change.go)。每项的 ID 与主键函数返回值同为 K。`cache.Added` 和 `cache.Modified` 携带完整 Object，`cache.Deleted` 只需 ID 和 Kind。`ChangeKind` 的零值未定义。

1. `List(ctx)` 在同一读取点返回 `cache.Snapshot[T, V]`，同时给出 `Value` 和 `Version`。
2. `Watch(ctx, since)` 从指定游标开始。第一条 `Result` 必须覆盖快照完成到订阅生效之间的变化。没有变化也要发出空批次。若游标过期，返回可由 `errors.Is` 识别的 `cache.ErrExpired`。
3. 生产者通过 `ResultChan()` 依次发送批次和应用后的版本。单个读者消费结果。错误为终止信号，未报告错误就关闭通道也会触发重连。只有生产者关闭通道。`Stop()` 必须解除发送阻塞、释放资源并等待生产者退出。
4. 流结束、报错或应用批次失败时，同步循环撤销连接状态、取消本次订阅、调用 `Stop`，再从上次成功版本重连。还没有成功发布过或收到 `cache.ErrExpired` 时重新 `List`。重试等待时间从 1 秒开始翻倍，最多 30 秒，成功发布后重置。可选的 `report` 同步接收错误，应避免阻塞或记录敏感数据。

## 对接只发通知的数据源

先建立订阅，再调用 [`cache.WatchChanges(ctx, since, signals, interval, reconcile)`](../cache/changes.go)。它会立即执行首次对账，之后由信号和定时器触发。`interval` 为零时关闭定时器。建议使用容量为 1 的 `signals` 通道，通过非阻塞发送合并重复唤醒。对账时读取权威状态，计算相对于传入版本的变化。

订阅连接由适配器负责。监听失败时发送方关闭 `signals`，触发重连。适配器在上下文取消时释放连接，必要时封装 `Stop` 等待监听任务退出。`WatchChanges` 只管理自己的对账任务和结果通道。`reconcile` 和 `apply` 必须响应上下文取消。结果通道有背压，`Stop` 可中断等待发送的任务。

## 故障排查

| 现象 | 先检查 |
| --- | --- |
| 已读取全量数据，首次同步仍在等待 | `Watch` 是否发送首批结果，空增量也要带上版本 |
| 旧记录仍可读，新记录一直不出现 | 查看 `LastSyncVersion` 的布尔值和 `report` 错误，检查游标是否过期、索引函数是否拒绝了整批对象 |
| 已经同步，订阅者还没处理完 | 核对注册的 `HasSynced`，检查回调是否阻塞或工作队列已满 |
| 取消后服务无法退出 | 检查订阅 `Stop`、数据源读写和回调是否等待了无法解除的阻塞 |
