# scope — 授权边界与审计日志

`pwncamera scope` 管理授权评估的**目标白名单（边界护栏）**与 **JSONL 审计日志**，
确保命令行与 MCP（LLM Agent）调用都不会误触未授权目标，同时保留可交付的评估留痕。

## 快速开始

```bash
# 保存授权边界到 ~/.pwncamera/scope.yaml（排除网关 192.168.1.1）
pwncamera scope set 192.168.1.0/24,!192.168.1.1 --note "一楼监控评估"

# 查看当前生效的边界与审计日志状态
pwncamera scope show

# 预检目标是否在授权范围内
pwncamera scope check 192.168.1.10

# 单次运行临时覆盖边界并开启审计日志
pwncamera scan 192.168.1.10 --scope 192.168.1.0/24 --audit-log auto

# 查看最近审计记录
pwncamera scope log --limit 20
```

## 优先级与环境变量

| 优先级 | 边界来源 | 审计日志来源 |
| --- | --- | --- |
| 1（最高） | 命令行 `--scope <规则>` | 命令行 `--audit-log <路径\|auto>` |
| 2 | 环境变量 `PWNCAMERA_SCOPE` | 环境变量 `PWNCAMERA_AUDIT_LOG` |
| 3 | 本地配置 `~/.pwncamera/scope.yaml` | 未启用（按需开启） |

`--audit-log auto` 会写入 `~/.pwncamera/audit.jsonl`（权限 `0600`）。

## 规则语法

- 多个条目用英文逗号（`,`）或分号（`;`）分隔；
- 支持单 IP（`192.168.1.10`）、CIDR 网段（`192.168.1.0/24`）、精确主机名（`cam01.local`）与通配符后缀（`*.lab.local`）；
- 以 `!` 开头表示排除规则（如 `!192.168.1.1`），**排除规则始终优先于允许规则**；
- 网段扫描（`hunt`、`discover --sweep`）会自动剔除越界主机；若整个目标没有任何授权主机则直接中止并写入 `blocked` 审计记录。

## MCP 护栏

通过 MCP 接入 Claude Desktop / Cursor 等模型客户端时，建议在配置中锁定授权网段并开启审计日志：

```json
{
  "mcpServers": {
    "pwncamera": {
      "command": "pwncamera",
      "args": ["mcp", "--scope", "192.168.1.0/24", "--audit-log", "auto"]
    }
  }
}
```

每次 MCP 工具调用（含成功、失败、越界拦截与破坏性操作标记）都会追加写入 JSONL 审计日志，
且不记录任何明文口令。
