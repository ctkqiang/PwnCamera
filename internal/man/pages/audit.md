# audit — 被动安全态势评估与已知 CVE 指纹匹配

`pwncamera audit` 对已授权的 IP 摄像头 / NVR 执行**只读、非破坏性**的安全态势评估，
并在本地离线知识库中按「厂商 + 型号 + 固件版本 + 横幅」被动匹配已知高危 CVE，
全程不发送任何漏洞利用载荷。

## 快速开始

```bash
# 在线只读态势评估（复用缓存 + 匿名/HTTP/TLS 检查 + CVE 匹配）
pwncamera audit 192.168.1.10

# 输出结构化 JSON，便于脚本或报告生成工具消费
pwncamera audit 192.168.1.10 --json

# 纯离线 CVE 版本匹配（不发起任何网络请求）
pwncamera audit --offline --vendor Hikvision --model DS-2CD2042WD --firmware V5.4.5

# 在完整扫描末尾自动附带安全态势与 CVE 评估
pwncamera scan 192.168.1.10 --audit
```

## 检查维度

| 分类 | 检查项 | 风险等级 |
| --- | --- | --- |
| 未认证暴露 | 匿名 ONVIF 访问、匿名 RTSP 拉流、公开 MJPEG/抓拍端点、公开 go2rtc/MediaMTX API | 严重 / 高危 / 中危 |
| 认证安全 | 出厂默认/常见弱口令、ONVIF `GetUsers` 返回明文口令、RTSP Basic 认证 | 严重 / 高危 / 中危 |
| 传输安全 | 明文 HTTP Basic 认证、仅开放 HTTP 未启 HTTPS、弱 TLS（1.0/1.1）、证书过期或自签名 | 高危 / 中危 / 低危 |
| 固件漏洞 | 内建高危摄像头 CVE 知识库被动匹配（海康、大华、安讯士、Tapo、雄迈、D-Link 等） | 严重 / 高危 |

## 置信度约定

- **已确认**：已获取到设备固件版本，且版本号明确落在 CVE 受影响区间内；
- **潜在匹配**：命中厂商/型号指纹但固件版本未知，提示评估人员人工核对补丁级别；
- **已修复不误报**：若设备固件版本已高于 `affected_max`，自动过滤，不产生误报。
