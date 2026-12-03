// data 包只负责把知识库 YAML 编进二进制。单独成包的原因：
// go:embed 只能引用当前目录及其子目录，若把 embed 声明写在 storage 里
// 就必须把 yaml 塞进 storage/data，数据结构与行为代码会混在一处。
package data

import _ "embed"

// OnvifCommonYAML 是 ONVIF 通用端口与弱口令表。
//
//go:embed onvif_common.yaml
var OnvifCommonYAML []byte

// RtspYAML 是 RTSP 知识库：端口、通用路径、通用口令、460+ 厂商档案。
// 体积约 120KB，编进二进制换取「拷贝一个文件即可离线运行」。
//
//go:embed rtsp.yaml
var RtspYAML []byte

// MotdYAML 是启动时随机展示的标语集合。
//
//go:embed motd.yaml
var MotdYAML []byte

// CveAdvisoriesYAML 是常见 IP 摄像头/NVR 已知高危 CVE 的被动匹配知识库。
//
//go:embed cve_advisories.yaml
var CveAdvisoriesYAML []byte

// CameraOuiYAML 是摄像头 MAC-OUI 离线厂商表。
//
// MAC 前缀来自 ONVIF GetNetworkInterfaces / WS-Discovery scopes / mDNS，
// 不读 ARP 表、不用原始套接字，Termux 等非特权环境也能用。
//
//go:embed camera_oui.yaml
var CameraOuiYAML []byte
