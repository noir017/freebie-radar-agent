# TODO

- [ ] **P1 guard 改成子命令白名单的锚定匹配**：在现有的字符检查之外，要求命令以 `fradar` 加白名单内的子命令开头（全局参数只认 `--pretty`），heredoc 首行同样处理，其余一律拒绝；在 `internal/guard/guard_test.go` 补对应的 deny 用例。为什么：现在的 guard 只按字符过滤，不限定能跑哪些子命令和参数，放行面比 agent 实际需要的大。出处：`internal/guard/guard.go:50-88`、`internal/cli/cli.go:76-88`。
- [ ] **P1 `block add` 按命中数兜底回滚**：加规则后读 `GET /api/block-rules` 里这条规则的 `hits`，超过阈值（flag 可调）就 `DELETE /api/block-rules/:id` 撤掉，并以非零退出码报错。只回滚本次新建的规则：雷达的 POST 是按 pattern+scope 做 upsert、不返回 id，所以加之前先查是否已存在。为什么：雷达在采集时就丢弃命中屏蔽规则的条目，规则一旦过宽，正常帖子就不再入库；按关键词长度之类的黑名单挡不住。出处：`internal/cli/cli.go:440-460`；雷达 `src/server/routes.ts` 的 block-rules 接口、`src/server/collectors/index.ts` 的采集过滤。
- [ ] **P2 apply 失败路径**：批量 ignore/read 失败时仍输出逐条 results；对幂等请求的网络错误加有限重试；删掉从未赋值的 `Result.Skipped`；补 classify/star 失败路径的测试（当前覆盖率 cli 57.6%、radar 38.8%）。为什么：现在批量写一失败就直接 return，调用方看不到哪些条目已经写进去了；网络抖动一次，整轮就白跑。出处：`internal/cli/apply.go:30,129,141-146`、`internal/radar/client.go:140`。
- [ ] **P2 文档对齐**：README 两种语言版本和 AGENTS.md 写明 `version`、`guide`、`help` 输出纯文本；README 的退出码表注明 `guard` 拒绝时也用 `2`。为什么：现在写的是「所有命令都在 stdout 输出 JSON」，与实际不符。出处：`README.md:11,89`、`README.zh-CN.md:10`、`AGENTS.md:18`。
- [ ] **P2 `fradar mcp` 去留（需你定）**：README 写着「之后会加」，要么排期实现，要么删掉这句。出处：`README.md:18`、`README.zh-CN.md:15`。
