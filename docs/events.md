# 聚合、事件与消息

[返回首页](../README.md) · [记录事件](#记录领域事件) · [按类型订阅](#按具体事件类型订阅) · [历史回放](#保存与回放事件) · [消息投递](#选择消息接口)

根据业务需要选择事件的去向。同一事件可以同时写入历史、进入 Outbox，并在提交后通知本进程。

| 需求 | 使用方式 | 何时执行 |
| --- | --- | --- |
| 记录这次命令改变了什么 | `aggregate.Root.Raise` | 领域规则通过且状态发生变化时 |
| 重建某一时刻的状态 | [Event Store](#保存与回放事件) | 在业务事务内追加历史，查询时回放 |
| 可靠通知下游 | [Outbox 和 Relay](#选择消息接口) | 同一事务保存消息，提交后由 Relay 投递 |
| 刷新允许短暂不一致的本地缓存 | [提交后订阅](#按具体事件类型订阅) | 事务提交成功后同步执行 |

## 记录领域事件

将 [aggregate.Root](../aggregate/root.go) 作为聚合的私有字段。`Root[string]` 中的 `string` 指业务 ID 的类型。下面的 `Item` 自己管理名称，`root` 保存 ID 和待处理事件。给它改名只改变内存状态，持久化由仓储负责。

```go
type Renamed struct{ Name string }

func (Renamed) EventName() string { return "item.renamed" }

type Item struct {
    root aggregate.Root[string]
    name string
}

func Restore(id, name string) *Item {
    return &Item{root: aggregate.New(id), name: name}
}

func (i *Item) Rename(name string) {
    if i.name == name {
        return
    }
    i.name = name
    i.root.Raise(Renamed{Name: name})
}
```

默认不开启版本。仅在需要乐观锁时传入 `aggregate.WithVersion`。事件序号、事件投递和聚合版本各自独立。

| 场景 | 构造 | 最外层事务提交后 |
| --- | --- | --- |
| 无版本列 | `aggregate.New(id)` | `err := root.MarkCommitted()` |
| 新建并启用版本 | `aggregate.New(id, aggregate.WithVersion(0))` | `err := root.MarkCommitted(savedVersion)` |
| 加载已有版本 | `aggregate.New(id, aggregate.WithVersion(row.Version))` | `err := root.MarkCommitted(savedVersion)` |

用 `HasVersion()` 区分未启用和版本 0。加载快照不会产生新事件。每个命令持有自己的聚合实例，使用后不复制、不并发修改。仓储启用乐观锁后按旧版本执行条件更新，成功提交后传入实际保存的版本。读取 `Events()` 只复制事件列表，事件 ID 和 UTC 时间在 `Raise` 时生成。

检查 `MarkCommitted` 的返回值。参数数量与模式不匹配时返回 `aggregate.ErrVersionMismatch`，上一个版本和待确认事件保持不变。此时数据库已提交，须重新加载，不能重试原写入。事务回滚时不要调用确认方法。

## 选择事件处理时机

[event.Dispatcher](../event/dispatcher.go) 仅依赖标准库。它接受项目定义的事务类型和事件类型，可以直接构造，也可以由 Fx 注入两组处理器。空分发器可直接使用，无需数据库、队列或后台任务。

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

[Subscribe](../event/subscription.go) 注册提交后处理器，`SubscribeTx` 注册事务内处理器。处理器直接接收原始事件封装和具体载荷。沿用上文的 `Renamed` 载荷，下面展示如何收集两个阶段的订阅。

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

[event.Store](../event/store.go) 组合 `Appender` 和 `Reader`。写侧在业务事务里注入 `Appender`，读侧只依赖 `Reader`。项目决定是否注册存储处理器，并负责数据库、事务和载荷编解码。仅使用本地通知时无需实现这两个接口。

- 以聚合类型和 ID 标识一条流。每次 `Append` 传入上一条序号，空流从 0 开始。适配器原子检查序号并追加一条记录，冲突返回 `event.ErrConflict`。追加失败须回滚整个业务事务。
- `Load` 返回从 1 开始的有序记录，包含指定位置。`event.Until{Sequence: 3}` 读取前三条，`event.Until{RecordedAt: t}` 读取截至记录时间 t 的事件，零值读取整条流。时间与序号只能选一个。
- `event.Replay(ctx, records, apply)` 从状态零值开始调用纯函数 `apply`。序号中断或记录时间倒退时返回 `event.ErrIncomplete`。适配器负责核对末尾是否缺失，业务代码负责兼容旧载荷。回放时不要调用写用例、发布事件或发送外部消息。

例如，物品创建时叫 A，随后改名为 B 和 C。若三次变更各保存一条事件，按 `Sequence: 2` 回放得到 B，当前记录仍是 C。要恢复为 B，应通过带并发检查的改名命令追加第四条事件。完整重建需要从创建开始记录所有影响状态的变化。

## 选择消息接口

- 直接投递时，将传输实现交给 [NewSender](../messaging/sender.go)。通过 `WithSenderMiddleware` 装饰发送动作。
- 需要与业务写入原子提交时，在同一事务中执行 [Outbox.Append](../messaging/outbox.go)。[Relay](../messaging/relay.go) 在事务外认领消息，发送成功后才调用 `MarkPublished`。存储实现负责让过期认领重新可用。
- [Consumer](../messaging/consumer.go) 在处理成功后确认投递，失败时释放投递并返回错误。需要去重时，使用稳定的消息 ID，在同一事务内执行 [Inbox.Record](../messaging/inbox.go) 和业务更新。重复消息跳过业务更新。
