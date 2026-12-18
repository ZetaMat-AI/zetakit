# 集合与 IP 匹配

[返回首页](../README.md) · [运行示例](#运行示例) · [选择集合](#选择集合) · [匹配地址](#匹配地址)

[set](../set) 用于去重、成员判断和集合运算。[ipset](../ipset) 接受单个 IP 和 CIDR，用于判断一条地址是否属于已配置的地址范围。两个包都可以直接用于普通 Go 项目。

## 运行示例

下面检查哪些服务尚未就绪，以及两个示例地址是否位于同一网段。在空目录运行以下命令。

```sh
go mod init example.com/sets
go get github.com/ZetaMat-AI/zetakit/set@v1.7.0 github.com/ZetaMat-AI/zetakit/ipset@v1.7.0
```

将以下代码保存为 `main.go`，执行 `go run .`。

```go
package main

import (
	"fmt"
	"log"
	"net/netip"

	"github.com/ZetaMat-AI/zetakit/ipset"
	"github.com/ZetaMat-AI/zetakit/set"
)

func main() {
	required := set.New("order", "inventory", "order")
	ready := set.NewSync("order")
	missing := set.Difference(required, ready)
	fmt.Println(required.Len(), missing.Contains("inventory"))

	var network ipset.Set
	if err := network.Add("192.0.2.0/24"); err != nil {
		log.Fatal(err)
	}
	for _, value := range []string{"192.0.2.7", "198.51.100.7"} {
		ip, err := netip.ParseAddr(value)
		if err != nil {
			log.Fatal(err)
		}
		fmt.Println(ip, network.Contains(ip))
	}
}
```

```text
2 true
192.0.2.7 true
198.51.100.7 false
```

## 选择集合

| 需求 | API | 使用约束 |
| --- | --- | --- |
| 单协程读写，或构造后并发读取 | `set.Set[T]`、`set.New(values...)` | 零值可用。直接赋值可能共享内部 map，独立修改前调用 `Clone()` |
| 多协程读写 | `*set.SyncSet[T]`、`set.NewSync(values...)` | 零值可用。首次使用后不要按值复制，通过指针传递 |
| 只向调用方暴露读取操作 | `set.Reader[T]` | 提供 `Contains`、`Len`、`Empty`、`All`，是否并发安全取决于实际实现 |
| 需要批量修改 | `set.Mutable[T]` | `Add` 和 `Remove` 返回成员是否变化，`Clear` 清空集合。传入普通集合时使用指针 |

元素类型为 `comparable`，相等性遵循 Go map 的键规则。`All()` 的迭代顺序不固定。普通集合直接遍历底层 map，并发集合在调用 `All()` 时就取得快照，迭代期间不持锁。要固定多次读取的视图，对并发集合调用 `Snapshot()` 获取普通集合副本。

`set.Equal` 比较成员，`Union`、`Intersection`、`Difference` 分别返回并集、交集和差集。结果是独立的普通集合。`Difference(a, b)` 只保留 a 中存在、b 中不存在的值。运算会分别对每个不同的 `*SyncSet` 拍快照，多个集合没有共同的原子读取时刻。其他类型的输入需在运算期间保持稳定。

## 匹配地址

`ipset.Set` 零值为空。先用 `Add` 逐条构建，处理完所有错误后再共享给并发读者。更新规则时建议重新构建一个完整实例，成功后再同步替换。

- `Add` 接受 IPv4、IPv6 和以网络地址开头的 CIDR，首尾空白会被去掉。`192.0.2.7/24` 含主机位，会被拒绝。使用 `192.0.2.0/24` 表示整个网段，或用 `192.0.2.7` 表示单个地址。
- 输入是 `IP:端口` 时，先用 `netip.ParseAddrPort` 解析，再传 `Addr()` 给 `Contains`。配置项只接受地址或网段，不接收端口、域名或带接口区域的地址。
- 查询会忽略 IPv6 区域标识，并将 IPv4 映射地址归一为 IPv4。例如 `::ffff:192.0.2.7` 能匹配上例网段。
- [实现](../ipset/set.go)先查单地址集合，再逐个匹配前缀。它只判断是否命中，不处理优先级、允许与拒绝顺序，也不负责确定请求的真实来源地址。
