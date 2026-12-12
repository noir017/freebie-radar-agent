# freebie-radar-agent

[English](README.md)

让 AI agent 审核自建的 [资源雷达（freebie-radar）](https://github.com/ZiChuanLan/freebie-radar)：
纠正规则分错的条目、给值得告诉别人的加星、扔掉噪音、把反复出现的垃圾写成屏蔽词。

产物是一个独立的可执行文件 `fradar`，为 agent 和脚本设计：

- 所有命令的结果都是 stdout 上的 JSON，诊断信息走 stderr，退出码固定；
- 审核规范内置（`fradar guide`），只被允许运行 `fradar` 的 agent 也知道该怎么做；
- 每个返回帖子原文的响应都会标明这些内容不可信；
- 写回只有一个入口 `fradar apply`：一次提交一批判断，逐条和现状比对，写成功的才标记已处理。

之后会在同一个客户端上加 MCP 服务（`fradar mcp`）。

## 安装

从 [Releases](https://github.com/noir017/freebie-radar-agent/releases) 下载，或者：

```sh
go install github.com/noir017/freebie-radar-agent/cmd/fradar@latest
```

## 配置

优先级：命令行参数 > 环境变量 > `~/.config/fradar/config.env`（`KEY=VALUE` 每行一个；里面有令牌时权限必须是 `0600`）。

| 变量 | 含义 |
|---|---|
| `FRADAR_URL` | 雷达地址，例如 `http://127.0.0.1:8788` |
| `FRADAR_TOKEN` | 实例的 `ADMIN_TOKEN`，写操作都要 |
| `FRADAR_TOKEN_CMD` | 或者：一条输出令牌的 shell 命令，比如从密码管理器取 |
| `FRADAR_CONFIG` | 指定别的配置文件 |

`fradar health` 返回 `"admin": true` 才算配好。

## 审核流程

```sh
fradar pending --limit 50          # 未处理的条目，最早的在前
fradar show 123                    # 一条的全文
fradar apply --json '[            # 写回，并把这一批标记为已处理（也可以从 stdin 传 JSON）
  {"id": 123, "kind": "freebie", "category": "ai", "action": "star", "note": "注册即送 API 额度"},
  {"id": 124, "kind": "noise", "action": "ignore"},
  {"id": 125}]'
```

「已处理」用的是雷达自带的已读标记：`pending` 只返回未读的条目，`apply` 把写成功的每一条标成已读。
agent 没给出判断的条目保持未处理，下一轮还会出现。
审存量时，`fradar unread-ids` 列出全部未处理的 ID，可以切成几份交给几个 agent，各自用 `fradar pending --ids ...` 取。

其他命令：`classify`、`mark`、`block list|add`、`sources [--failing]`、`taxonomy`、`guide`、`guard`。完整列表见 `fradar help`。

## 无人值守地跑

用任意支持无界面模式的 coding agent 定时运行，只允许它执行 `fradar`，提示词写一句即可，比如：
「运行 `fradar guide`，按它处理一批 `fradar pending --limit 80`。」
一定要限制 agent 的工具：它读的是陌生人写的文字。

只靠 `Bash(fradar:*)` 这种前缀白名单**不够**。实测某个 agent 命令行能正确拒绝 `fradar x; cmd`、`&&`、管道和重定向，
却照样执行了 `fradar $(cmd)` 里的 `cmd`。请把 `fradar guard` 加成 `PreToolUse` 钩子：它只放行单条、不带任何展开 /
替换 / 重定向 / 命令串联（单引号内除外）的 `fradar <子命令> …`（只限审核要用的子命令，全局参数只认 `--pretty`），
或者分隔符带引号的 `fradar apply <<'EOF' … EOF`，其余一律以退出码 `2` 拒绝并给出原因。

```json
{"hooks": {"PreToolUse": [{"matcher": "Bash", "hooks": [{"type": "command", "command": "fradar guard"}]}]}}
```

以支持工具白名单和附加设置文件的 agent 命令行为例：

```sh
agent -p --tools "Bash,WebFetch" --allowedTools "Bash(fradar:*) WebFetch" --permission-mode dontAsk \
  --settings guard-hook.json \
  "运行 fradar guide，按它处理一批 fradar pending --limit 80。"
```

给能加载 `SKILL.md` 的 agent 用的技能在 [skills/freebie-radar](skills/freebie-radar/SKILL.md)。

## 退出码

`0` 成功 · `1` 出错（包括 `apply` 部分失败）· `2` 找不到 · `3` 配置或鉴权问题 · `64` 用法错误

## 许可

MIT
