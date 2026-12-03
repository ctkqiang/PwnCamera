# crack — 离线凭据破解与目标字典生成

`pwncamera crack <digest|wsse|wordlist> [选项]` 在不向设备发包的前提下
破解抓到的认证挑战，或生成目标相关的候选字典。

## 为什么是离线的

拿到一次 401 挑战或抓到的 WS-Security 头之后，哈希计算的全部输入
（`realm` / `nonce` / `created`）都已经在手里。本机按字典重放即可：

- **不触发账号锁定**：设备收不到任何失败认证，`--lockout-limit` 类保护不会被惊动；
- **字典规模不受速率限制**：在线爆破受 `--rate` 约束，离线计算只受本机性能约束；
- **可反复重放**：同一份挑战可以换字典、换机器跑任意多次。

## 模式

### digest — RTSP Digest / Basic

从三处之一取得挑战与目标摘要：

| 开关 | 来源 |
| --- | --- |
| `--url <rtsp://...>` | 现场向目标发一条不带凭据的 DESCRIBE，取回 401 挑战 |
| `--challenge <头>` | 抓包得到的 `WWW-Authenticate` 头原文 |
| `--authorization <头>` | 抓包得到的完整 `Authorization` 头（自动拆出 `response` / `uri` / `nc` / `cnonce`） |

`qop=auth` 的摘要依赖 `nc` 与 `cnonce`，它们只存在于被发送过的
`Authorization` 头里。只给 `--challenge` 而没有 `--authorization` 时，
必须显式补 `--nc` 与 `--cnonce`，否则报错而不是算出错误结果。

Basic 方案同样支持：目标摘要即 `Base64(user:pass)`。

```bash
# 从目标现场抓挑战并破解
pwncamera crack digest --url rtsp://192.168.1.10:554/stream1 --passwords list.txt

# 用抓包得到的两份头离线重放
pwncamera crack digest \
  --challenge 'Digest realm="IP Camera", nonce="abc", qop="auth"' \
  --authorization 'Digest username="admin", response="deadbeef...", uri="/", nc=00000001, cnonce="xyz"' \
  --passwords list.txt
```

### wsse — ONVIF WS-Security PasswordDigest

ONVIF 的 `UsernameToken` 用
`PasswordDigest = Base64(SHA1(nonce_raw || created || password))`，
其中 `Nonce` 在头里以 Base64 出现，**参与哈希的却是原始字节**——
破解前必须先解码，否则算出来的摘要永远对不上。

```bash
pwncamera crack wsse \
  --nonce Tnl7WlQ0b1pUaw== \
  --created 2026-01-02T03:04:05Z \
  --digest 3Vv1... \
  --passwords list.txt
```

该摘要与用户名无关，因此只遍历口令字典；命中后的用户名来自抓包或
后续利用阶段。

### wordlist — 目标字典生成

三类来源，输出时逐条标注来源：

1. **知识库**：`data/onvif_common.yaml` 与 `data/rtsp.yaml` 的通用凭据；
2. **厂商档案**：由 `--vendor`、`--banner` 或 `--probe` 识别出的厂商条目；
3. **目标推导**：主机名标签与厂商的确定性变形（`cam-301` → `cam`、`301`；
   `Hikvision` → `hikvision123`）。

推导只做确定性变形，不引入随机或年份猜测——同一目标每次生成的字典
完全一致，便于 diff 与复现。

```bash
# 探测横幅识别厂商，生成口令字典并落盘
pwncamera crack wordlist --target cam-301 --probe --out cam301.txt

# 只要用户名一类，限制条数
pwncamera crack wordlist --target cam-301 --kind usernames --limit 50 --json
```

字典可能含真实口令，`--out` 落盘时按仅属主可读（`0600`）写入。

## 与在线爆破的关系

`scan` / `rtsp brute` 的在线爆破仍受 `--rate`、`--gentle`、
`--lockout-limit` 约束（`rtsp.Send` 内部已做请求节流，工作协程
只额外接入 `LockoutGuard` 做熔断判定）。`crack` 不替代在线验证——
它产出的是候选口令，最终仍需一次在线探测确认该组合能拉到流。
