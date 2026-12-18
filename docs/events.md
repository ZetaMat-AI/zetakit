# 聚合、事件与消息

[返回首页](../README.md) · [记录事件](#记录领域事件) · [事务与提交后处理](#选择事件处理时机) · [按类型订阅](#按具体事件类型订阅) · [历史回放](#保存与回放事件) · [消息投递](#选择消息接口)

一次改名可以同时改变业务表、写入历史、通知其他服务并刷新本地缓存。各环节的失败处理不同，按需求组合使用。

| 需求 | 入口 | 何时执行 |
| --- | --- | --- |
| 记录命令产生的业务事实 | [aggregate.Root.Raise](../aggregate/root.go) | 领域规则通过且状态发生变化时 |
| 重建某一时刻的状态 | [Event Store](#保存与回放事件) | 在业务事务内追加历史，查询时回放 |
| 可靠通知下游 | [Outbox 和 Relay](#从写入到消费) | 同一事务保存消息，提交后由 Relay 投递 |
| 刷新允许短暂不一致的[本地缓存](cache.md) | [提交后订阅](#按具体事件类型订阅) | 事务提交成功后同步执行 |

三个包可以独立导入。使用脚手架时，可在 `domain` 记录事实，在应用层决定事务边界，在出站适配器里实现持久化、编解码和传输。项目负责装配这些依赖。

## 记录领域事件

下面的示例只使用内存。在空目录准备 Go 模块，把代码保存为 `main.go` 后运行 `go run .`。

```sh
go mod init example.com/item
go get github.com/ZetaMat-AI/zetakit/aggregate@v1.7.0 github.com/ZetaMat-AI/zetakit/event@v1.7.0
```

`Item` 将 `aggregate.Root[string]` 保存在私有字段中，只有领域方法能记录事件。`string` 是业务 ID 的类型。连续两次改成同一个名称，只有第一次会产生事件。

```go
package main

import (
	"context"
	"fmt"
	"log"

	"github.com/ZetaMat-AI/zetakit/aggregate"
	"github.com/ZetaMat-AI/zetakit/event"
)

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

type Fact = aggregate.Event[string]

func main() {
	item := Restore("7", "A")
	item.Rename("B")
	item.Rename("B")
	pending := item.root.Events()
	fmt.Println("pending", len(pending))

	notify := func(_ context.Context, e Fact) error {
		fmt.Println(e.Payload.EventName(), e.AggregateID)
		return nil
	}
	report := func(_ context.Context, err error) { log.Print(err) }
	dispatcher, err := event.New[struct{}, Fact](nil, []event.AfterCommit[Fact]{notify}, report)
	if err != nil {
		log.Fatal(err)
	}

	// 示例假定保存已成功。接入数据库时，等最外层事务提交成功后再确认。
	if err := item.root.MarkCommitted(); err != nil {
		log.Fatal(err)
	}
	dispatcher.AfterCommit(context.Background(), pending...)
	fmt.Println("pending", len(item.root.Events()))
}
```

```text
pending 1
item.renamed 7
pending 0
```

`Raise` 为事件分配独立的 `ID` 和 UTC 时间 `OccurredAt`，`AggregateID` 仍为物品 ID。重试投递时沿用同一事件 ID。`Events()` 按发生顺序返回列表副本，不清空待处理事件，也不深拷贝载荷。载荷应保存当时的不可变值，避免引用仍会变化的聚合。

### 乐观锁与提交确认

默认不开启版本。每个命令持有自己的聚合实例，使用后不复制、不并发修改。加载快照不会产生事件。用 `HasVersion()` 区分未启用和版本 0。

| 场景 | 构造 | 最外层事务提交后 |
| --- | --- | --- |
| 无版本列 | `aggregate.New(id)` | `err := root.MarkCommitted()` |
| 新建并启用版本 | `aggregate.New(id, aggregate.WithVersion(0))` | `err := root.MarkCommitted(savedVersion)` |
| 加载已有版本 | `aggregate.Restore(id, row.Version)` | `err := root.MarkCommitted(savedVersion)` |

仓储按 `root.Version()` 做条件更新，检查更新行数，成功提交后传入实际保存的版本。一次命令可产生多条事件，聚合版本和事件流序号分别维护。

`MarkCommitted` 只检查版本参数个数，成功时清空待处理事件。参数数量与模式不符会返回 `aggregate.ErrVersionMismatch`，旧版本和待处理事件保持不变。此时若数据库已经提交，应重新加载，不能重试原写入。事务回滚时不要调用确认方法。

## 选择事件处理时机

[event.Dispatcher](../event/dispatcher.go) 只依赖标准库，调用方负责创建事务、决定是否提交以及何时通知。上例的 `struct{}` 只占用事务类型参数，未注册事务内处理器。零值分发器也可用，没有订阅者。

| 阶段 | 应用层操作 | 失败处理 |
| --- | --- | --- |
| 事务内 | 保存业务状态，逐条调用 `dispatcher.InTransaction(ctx, tx, e)`，写入历史或 Outbox | 首个错误或上下文取消即停止，由调用方回滚整个事务 |
| 提交 | 保留待处理事件副本，提交最外层事务 | 未确认提交成功时，不确认聚合、不运行提交后处理器 |
| 提交后 | 调用 `MarkCommitted`，再将副本传给 `dispatcher.AfterCommit(ctx, pending...)` | 每个返回的错误同步交给 `report`，后续处理器继续执行 |

事务内处理器只在给定事务内工作，不能自行提交、保留事务对象或向外部服务发送请求。提交后处理器同步接收原始 `ctx`，此时请求可能已取消。存在提交后处理器或提交后类型订阅时，`event.New` 要求提供 `func(context.Context, error)`。进程退出可能丢失本地通知，多副本各自的内存缓存需要独立的失效机制。

同一批事件按调用方提供的顺序分发。不同请求可以并发执行，处理器和错误报告函数要能安全并发调用。使用 Fx 时，可通过 `fx.Out` 分组提供处理器，再用 `fx.In` 收集。分组顺序无保证，有先后依赖的步骤放进同一个处理器。

### 按具体事件类型订阅

[SubscribeTx](../event/subscription.go) 和 `Subscribe` 分别注册事务内、提交后的处理器。除原始事件封装外，处理器还能拿到具体载荷。下面沿用 `Fact` 和 `Renamed`，另导入 `encoding/json` 和 `github.com/ZetaMat-AI/zetakit/messaging`。作为例子，事务内只需要一个已绑定当前事务的 `messaging.Outbox`。

```go
func appendRename(ctx context.Context, outbox messaging.Outbox, e Fact, change Renamed) error {
	body, err := json.Marshal(change)
	if err != nil {
		return err
	}
	msg := messaging.Message{
		ID: e.ID, Topic: change.EventName(), Key: e.AggregateID, Payload: body,
	}
	if err := msg.Validate(); err != nil {
		return err
	}
	return outbox.Append(ctx, msg)
}

func newDispatcher(
	notify func(context.Context, Fact, Renamed) error,
	report func(context.Context, error),
) (event.Dispatcher[messaging.Outbox, Fact], error) {
	tx := []event.TxSubscription[messaging.Outbox, Fact]{event.SubscribeTx[Renamed](appendRename)}
	after := []event.Subscription[Fact]{event.Subscribe[Renamed](notify)}
	payload := func(e Fact) any { return e.Payload }
	return event.New(nil, nil, report, event.WithSubscriptions(payload, tx, after))
}
```

在业务事务中依次调用 `dispatcher.InTransaction(ctx, outbox, e)`。这里的 `outbox` 与业务写入共用同一个事务。若还要写历史，可把事务参数换成项目自己的工作单元，通过它访问两种存储。

分发器按精确 Go 类型匹配，`Renamed` 和 `*Renamed` 是两个订阅，不能用接口类型订阅。同一类型可以有多个处理器。每个阶段先执行全量处理器，再执行匹配的类型订阅。将同一分发器的类型订阅合并在一次 `WithSubscriptions` 中，后传入的选项会替换前一份索引。

## 保存与回放事件

[event.Store](../event/store.go) 组合 `Appender` 和 `Reader`。写侧在业务事务里注入 `Appender`，读侧只依赖 `Reader`。项目负责数据库、事务和载荷编解码。仅使用本地通知时无需实现这两个接口。

1. 用 `event.Stream{AggregateType: "item", AggregateID: "7"}` 标识一条流。`event.Entry` 保存事件 ID、事件类型、发生时间和编码后的载荷。存储补充 `Sequence` 和 `RecordedAt`。
2. `Append` 的 `expected` 是上一条序号，空流从 0 开始。适配器应原子检查序号并写入 `expected + 1`，冲突返回 `event.ErrConflict`。一个事务追加多条时逐条推进序号，任何一次失败都回滚整个业务事务。
3. `Load` 从序号 1 开始按升序返回，包含指定位置。`event.Until{Sequence: 3}` 读取前三条，`event.Until{RecordedAt: t}` 读取截至入库时间 t 的记录，零值读取整条流。调用 `until.Validate()` 可拒绝负序号或同时指定两个条件。流不存在或时间早于首条记录时返回空列表。

例如，物品创建时名称为 A，后来改为 B 和 C。假设两种事件的 JSON 载荷都含有 `Name` 字段，以下函数回放到序号 2 时得到 B。

```go
func nameAt(ctx context.Context, reader event.Reader, stream event.Stream, until event.Until) (string, error) {
	if err := until.Validate(); err != nil {
		return "", err
	}
	records, err := reader.Load(ctx, stream, until)
	if err != nil {
		return "", err
	}
	return event.Replay(ctx, records, func(_ string, r event.Record) (string, error) {
		switch r.Type {
		case "item.created", "item.renamed":
			var data struct{ Name string }
			if err := json.Unmarshal(r.Payload, &data); err != nil {
				return "", err
			}
			return data.Name, nil
		default:
			return "", fmt.Errorf("unknown item event %q", r.Type)
		}
	})
}
```

`Replay` 从状态零值开始调用纯函数。若序号不连续、记录时间为零或倒退，它会返回 `event.ErrIncomplete`。回放失败会丢弃部分结果，返回状态零值。适配器负责检测末尾缺失，业务代码负责兼容旧载荷。

回放时不要执行写命令、发布事件或发送外部消息。回放后当前记录仍是 C。若要恢复为 B，应通过带并发检查的改名命令追加第四条事件。

## 选择消息接口

[messaging.Message](../messaging/message.go) 的 `ID` 跨重试保持稳定，`Key` 可用于业务分组。`Headers` 和 `Payload` 以只读方式借用，修改或异步保留前先复制。`Message.Validate()` 只检查非空 `Topic` 和保留键 `message-id`，消息 ID 写到 `ID` 字段。旧消息可以没有 ID，需要去重的适配器应另行检查。

| 目标 | 项目提供 | ZetaKit 提供 |
| --- | --- | --- |
| 直接发送 | 等待传输层确认的 `Sender` 或 `SenderFunc` | [NewSender](../messaging/sender.go) 和 `WithSenderMiddleware` |
| 与业务写入原子提交 | 绑定事务的 [Outbox](../messaging/outbox.go)，支持租约的 `RelayStore` | [NewRelay](../messaging/relay.go)、`RelayOne` 和 `Run` |
| 接收并处理 | [Receiver、Delivery](../messaging/receiver.go)、`Handler` 或 `HandlerFunc` | [NewConsumer](../messaging/consumer.go)、`ConsumeOne` 和 `Run` |
| 消费去重 | 与业务更新绑定同一事务的收件记录表 | [Inbox.Record](../messaging/inbox.go) 接口 |

### 从写入到消费

1. 在写入业务数据的事务内执行 `Outbox.Append`。在事务外，Relay 按主题调用 `Claim`，向下游发送一条消息，收到传输层确认后才调用 `MarkPublished`。存储实现要拒绝过期的认领，并让租约过期且未确认的消息可以再次认领。
2. 在消费端的同一事务中执行 `Inbox.Record(ctx, subscriber, msg.ID)` 和业务更新。首次收到时写入业务结果，若 `Record` 返回 `false, nil` 则跳过重复更新。任一步出错都回滚，提交成功后处理器才返回 `nil`。
3. 处理成功且上下文仍有效时，Consumer 调用 `Ack`。拿到投递后无论处理是否成功都会调用 `Release` 释放资源，`Release` 不得确认消息。发送成功后标记失败、处理成功后确认失败，都可能导致重复投递。

### 启停和失败处理

构造函数不会启动后台任务。每个 Relay 实例按主题串行工作，每个 Receiver 使用一个消费循环。调用方启动 `Run(ctx)`，停止时取消上下文、等待循环退出，再关闭自己持有的存储和传输资源。

| 行为 | Relay | Consumer |
| --- | --- | --- |
| 空轮询 | 默认等待 200 ms | 默认等待 200 ms |
| 超时 | 租约 30 s，发送 10 s，发送超时必须短于租约 | 处理 10 s，确认 5 s |
| `Run` 遇到错误 | 同步报告后默认等待 1 s，重新轮询 | 接收、处理或确认首次失败时报告并退出，由调用方按 Receiver 的恢复流程处理 |
| 单步执行 | `RelayOne` 的布尔值表示已认领 | `ConsumeOne` 的布尔值表示已收到投递 |

单步返回 `true` 时仍要检查 `error`。轮询重试间隔和认领租约相互独立。用 `WithRelayErrorHandler`、`WithConsumerErrorHandler` 观察对应的 `Run` 错误。两种中间件按注册顺序从外向内包装。处理超时只覆盖单次底层 Handler 调用，接收、确认及外层中间件各有自己的耗时。适配器和处理器应响应上下文取消。
