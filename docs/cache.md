# 本地缓存和共享订阅

从 `github.com/ZetaMat-AI/zetakit/cache` 导入。包仅依赖 Go 标准库。设计参考了 client-go v0.35.1 的 [Store](https://github.com/kubernetes/client-go/blob/v0.35.1/tools/cache/store.go#L38-L67)、[索引](https://github.com/kubernetes/client-go/blob/v0.35.1/tools/cache/thread_safe_store.go#L40-L60) 和 [SharedInformer](https://github.com/kubernetes/client-go/blob/v0.35.1/tools/cache/shared_informer.go#L96-L134)。

| 需求 | 入口 |
| --- | --- |
| 按 ID 增删改查和批量替换 | `NewStore(key)` |
| 按分组、标签等检索对象 | `NewIndexer(key, indexers)` |
| 多个调用方共享一个数据源和索引，各自接收变更 | `NewSharedInformer(source, key, indexers, report)` |
| 多种资源组成一个不可分割的视图，需要自定义批次合并 | `NewReflector(source, apply, report)` |

## Store 和 Indexer

主键类型 `K comparable` 由 `KeyFunc[K, T]` 推断，支持整数、字符串和字段均可比较的结构体。键必须能安全作为 Go map 的键，并且与自身相等。请勿使用 NaN 或含不可比较动态值的接口。

传入对象、读取结果和事件参数中的引用数据都按只读使用。需要修改 map、指针或切片指向的数据时，先复制对象及相关字段。每次查询对应一个完整批次，连续两次调用之间可能发生更新。列表和索引查询没有固定顺序。

```go
type Tool struct {
    ID     int64
    Server string
    Name   string
}

key := func(t Tool) int64 { return t.ID }
indexes := cache.Indexers[Tool]{
    "server": func(t Tool) ([]string, error) {
        return []string{t.Server}, nil
    },
}
tools, err := cache.NewIndexer(key, indexes)
if err != nil {
    return err
}
if err := tools.Add(Tool{ID: 7, Server: "materials"}); err != nil {
    return err
}
matches, err := tools.ByIndex("server", "materials")
if err != nil {
    return err
}
fmt.Println(len(matches)) // 1
```

`ListKeys` 和 `IndexKeys` 都返回 `[]K`。二级索引名称和检索值仍为字符串。以下示例按服务和工具名组合主键。

```go
type ToolKey struct {
    Server string
    Name   string
}

byName, err := cache.NewStore(func(t Tool) ToolKey {
    return ToolKey{Server: t.Server, Name: t.Name}
})
if err != nil {
    return err
}
tool := Tool{ID: 7, Server: "materials", Name: "search"}
if err := byName.Add(tool); err != nil {
    return err
}
id := ToolKey{Server: "materials", Name: "search"}
found, ok := byName.GetByKey(id)
fmt.Println(found.ID, ok) // 7 true
if err := byName.DeleteByKey(id); err != nil {
    return err
}
```

- Add 和 Update 都按主键写入，删除不存在的 ID 会成功。Replace 接受完整列表，拒绝重复 ID。Apply 接受 `[]cache.Change[K, T]`，同批同一 ID 只保留最终结果。主键不符、未知变更类型或索引计算失败时不写入任何变更。
- IndexKeys 返回匹配 ID，ByIndex 返回匹配对象，Index 返回与传入对象共享任一索引值的对象，ListIndexFuncValues 列出该索引的所有现存值。多值索引按 ID 去重。AddIndexers 会为存量对象一次性补齐新索引，重名或失败时不安装本批索引。
- KeyFunc 和 IndexFunc 应当是纯函数。索引函数在锁内运行，禁止回调缓存或执行阻塞 I/O。

## SharedInformer

一个实例处理一种资源。`SharedInformer[K, T, V]` 的数据源实现 `cache.ListWatch[[]T, []cache.Change[K, T], V]`。主键 K 和版本游标 V 相互独立，V 仍可使用 map。所有订阅者复用同一条监听流。共享范围是进程中的这个实例，多台机器各自建立监听。

沿用上面的 key 和 indexes。以下示例在首次同步后读取一次索引，然后取消任务并等待退出。常驻服务应在生命周期启动时运行一次，在服务停止时取消并等待，多个请求直接复用 GetStore 或 GetIndexer。

```go
informer, err := cache.NewSharedInformer(source, key, indexes, nil)
if err != nil {
    return err
}
reg, err := informer.AddEventHandler(cache.ResourceEventHandlerFuncs[Tool]{
    AddFunc:    func(t Tool, initial bool) { fmt.Println("add", t.ID, initial) },
    UpdateFunc: func(old, next Tool) { fmt.Println("update", old.ID, next.Server) },
    DeleteFunc: func(old Tool) { fmt.Println("delete", old.ID) },
})
if err != nil {
    return err
}
life, cancel := context.WithCancel(ctx)
done := make(chan error, 1)
go func() { done <- informer.Run(life) }()
defer func() {
    informer.RemoveEventHandler(reg)
    cancel()
    <-done
}()

if !informer.WaitForCacheSync(ctx) {
    return ctx.Err()
}
matches, err := informer.GetIndexer().ByIndex("server", "materials")
if err != nil {
    return err
}
fmt.Println(len(matches))
```

### 就绪和恢复

- 首次 List 与 Watch 的首批对账一起提交。即使没有增量也要交付空批次。WaitForCacheSync 和 HasSynced 只说明首次缓存同步已完成。单个注册的 HasSynced 表示该订阅者的首次回放已处理完毕。
- 监听断开时保留可读的旧数据，LastSyncVersion 返回最后提交的游标和 false。恢复时从该游标续接。游标过期后重新 List，移除已消失对象，对保留对象发出 Update，对新增对象发出 Add。需要强一致性时还应核对权威数据源。
- GetStore 和 GetIndexer 只提供读取方法。AddIndexers 通过 Informer 调用。一个实例只运行一次。Run 在退出时等待回调返回，结束后不能重新启动。

### 通知顺序和慢订阅者

先提交数据及全部索引，再发出通知。首次回放的 Add 带有 initial=true，包括运行中新增的订阅者。之后同一注册顺序接收通知，更新同时携带新旧对象，删除携带最后已知对象。回调执行时缓存可能已推进到更新的批次。

每个注册有独立的工作协程和最多 16 个待处理批次。队列满时发送方等待，不持有缓存锁。回调必须及时返回，耗时操作应交给业务工作队列。RemoveEventHandler 支持在回调中调用，允许正在执行的回调结束，未处理的通知可以丢弃。取消 Run 的 context 会停止监听并回收所有工作协程。

## 版本化快照同步

[cache](../cache) 适用于能从权威数据源重建的只读视图。允许合并中间变更。需要逐条可靠处理的业务事件见[领域事件与消息](events.md)。

```go
reflector, err := cache.NewReflector(source, apply, report)
if err != nil {
    return err
}
return reflector.Run(ctx)
```

让服务生命周期管理 Run 所在的任务和 context。Run 阻塞到取消，返回 ctx.Err()。同一实例只能同时运行一次。读取方调用 Current() 固定一份视图，第二个返回值为 false 时等待就绪或按业务策略回源。

## 数据源契约

`ListWatch[T, B, V]` 的 T 是完整视图，B 是一批变化，V 是数据源自己的版本标记。V 可以是单个游标，也可以是一组版本。框架不会比较或深拷贝这些值。

按资源传递增量时，批次可包含 `[]cache.Change[K, T]`。每项的 ID 与主键函数返回值同为 K。`cache.Added` 和 `cache.Modified` 携带完整 Object，`cache.Deleted` 只需 ID 和 Kind。ChangeKind 的零值未定义。

1. List 在同一读取点返回 Snapshot，包含当前值和版本。
2. Watch 从该版本开始。第一条 Result 必须覆盖 List 完成到订阅生效之间的变化。没有变化也要发出空批次。若游标过期，返回可由 errors.Is 识别的 ErrExpired。
3. apply 按顺序接收原视图和批次，生成新视图。禁止修改原视图、已发布的版本集合及其引用的数据。首次 apply 成功后 Current 才可用。后续每次成功都同时替换视图和版本。
4. 流结束、报错或 apply 失败时，Reflector 撤销就绪状态、取消本次订阅、调用 Stop，再从上次成功版本重连。尚未成功发布过或收到 ErrExpired 时重新 List。重试等待从 1 秒递增至最多 30 秒，成功发布后重置。可选的 report 同步接收错误，避免阻塞或记录敏感数据。

## 对接只发通知的数据源

先建立订阅，再调用 `WatchChanges(ctx, since, signals, interval, reconcile)`。它会立即执行首次对账，之后由信号和定时器触发。interval 为零时关闭定时器。建议使用容量为 1 的 signals 通道，通过非阻塞发送合并重复唤醒。对账时读取权威状态，计算相对于传入版本的变化。

订阅连接由适配器负责。监听失败时发送方关闭 signals，触发重连。适配器在 context 取消时释放连接，必要时封装 Stop 等待监听任务退出。WatchChanges 只管理自己的对账任务和结果通道。reconcile 和 apply 必须响应 context 取消。结果通道有背压，Stop 可中断等待发送的任务。

执行 `go test -race -count=1 ./cache` 验证同步、过期重载、重试和退出行为。
