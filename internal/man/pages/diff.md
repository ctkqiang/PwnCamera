# diff — 整改复测对比

`pwncamera diff <基线.json> <复测.json>` 用于在安全整改或网络隔离之后，
自动比对两份 JSON 评估产物，量化展示**已修复项**、**仍存在项**与**新增回归项**。

## 支持格式

- **安全态势报告（`audit --json`）**：按风险编号与标题比对，输出已修复 / 仍存在 / 新增风险；
- **局域网狩猎报告（`hunt --json`）**：按主机 + 端口 + 协议比对，输出已收敛 / 持续暴露 / 新增暴露服务。

## 用法

```bash
# 对比整改前后的态势评估报告
pwncamera diff baseline-audit.json retest-audit.json

# 对比网段收敛前后的狩猎报告并输出 JSON
pwncamera diff before-hunt.json after-hunt.json --json

# 自动化回归守门：有新增风险或新增暴露服务时退出码非 0
pwncamera diff baseline.json current.json --fail-on-regression
```
