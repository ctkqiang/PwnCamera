// enumerate.go 实现认证后的信息提取。每个动作都返回 (值, error)：
// ONVIF 设备对不支持的可选动作会回 SOAP Fault，调用方需要区分
// 「设备不支持」与「整条链路断了」，所以不能静默吞掉错误。
package onvif

import (
	"context"
	"encoding/xml"
	"fmt"
	"strings"
	"time"

	"github.com/ctkqiang/pwncamera/internal/model"
)

// enumerateTimeout 是单个枚举动作的预算。枚举动作逐个串行执行，
// 单点卡死会让整份报告迟迟不出。
const enumerateTimeout = 6 * time.Second

// DeviceInformation 对应 GetDeviceInformation。
func (c *Client) DeviceInformation(ctx context.Context) (*model.DeviceInformation, error) {
	callContext, cancel := context.WithTimeout(ctx, enumerateTimeout)
	defer cancel()

	body, err := c.call(callContext, c.deviceEndpoint(), "http://www.onvif.org/ver10/device/wsdl/GetDeviceInformation", `<tds:GetDeviceInformation/>`)
	if err != nil {
		return nil, err
	}

	var response struct {
		XMLName         xml.Name
		Manufacturer    string `xml:"Manufacturer"`
		Model           string `xml:"Model"`
		FirmwareVersion string `xml:"FirmwareVersion"`
		SerialNumber    string `xml:"SerialNumber"`
		HardwareId      string `xml:"HardwareId"`
	}

	if err := xml.Unmarshal(body, &response); err != nil {
		return nil, fmt.Errorf("解析 GetDeviceInformation 失败: %w", err)
	}

	return &model.DeviceInformation{
		Manufacturer: response.Manufacturer,
		Model:        response.Model,
		Firmware:     response.FirmwareVersion,
		Serial:       response.SerialNumber,
		HardwareId:   response.HardwareId,
	}, nil
}

// Users 对应 GetUsers。部分固件在响应里回明文口令——这是设备缺陷，
// 原样返回由调用方决定怎么展示。
func (c *Client) Users(ctx context.Context) ([]model.OnvifUser, error) {
	callContext, cancel := context.WithTimeout(ctx, enumerateTimeout)
	defer cancel()

	body, err := c.call(callContext, c.deviceEndpoint(), "http://www.onvif.org/ver10/device/wsdl/GetUsers", `<tds:GetUsers/>`)
	if err != nil {
		return nil, err
	}

	// 响应形如 <tds:GetUsersResponse><tds:User>...</tds:User></...>，
	// 直接平铺到 User 切片即可，不需要再包一层具名结构。
	var response struct {
		XMLName xml.Name
		Users   []struct {
			Username  string `xml:"Username"`
			Password  string `xml:"Password"`
			UserLevel string `xml:"UserLevel"`
		} `xml:"User"`
	}

	if err := xml.Unmarshal(body, &response); err != nil {
		return nil, fmt.Errorf("解析 GetUsers 失败: %w", err)
	}

	users := make([]model.OnvifUser, 0, len(response.Users))
	for _, user := range response.Users {
		users = append(users, model.OnvifUser{
			Username: user.Username,
			Password: user.Password,
			Level:    user.UserLevel,
		})
	}

	return users, nil
}

// NetworkSettings 汇总多个互不依赖的 Device 动作。
//
// 每个子项独立失败：设备可能支持 GetHostname 却不支持 GetNTP，
// 整体失败会让已有信息白丢，因此逐项收集、逐项容错。
func (c *Client) NetworkSettings(ctx context.Context) model.NetworkSettings {
	settings := model.NetworkSettings{}

	if hostname, err := c.hostname(ctx); err == nil {
		settings.Hostname = hostname
	}

	if gateway, err := c.defaultGateway(ctx); err == nil {
		settings.Gateway = gateway
	}

	if dns, err := c.dnsServers(ctx); err == nil {
		settings.DNS = dns
	}

	if ntp, err := c.ntpServers(ctx); err == nil {
		settings.NTP = ntp
	}

	if protocols, err := c.networkProtocols(ctx); err == nil {
		settings.Protocols = protocols
	}

	return settings
}

func (c *Client) hostname(ctx context.Context) (string, error) {
	callContext, cancel := context.WithTimeout(ctx, enumerateTimeout)
	defer cancel()

	body, err := c.call(callContext, c.deviceEndpoint(), "http://www.onvif.org/ver10/device/wsdl/GetHostname", `<tds:GetHostname/>`)
	if err != nil {
		return "", err
	}

	var response struct {
		XMLName xml.Name
		Name    string `xml:"HostnameInformation>Name"`
	}

	if err := xml.Unmarshal(body, &response); err != nil {
		return "", err
	}

	return strings.TrimSpace(response.Name), nil
}

func (c *Client) defaultGateway(ctx context.Context) (string, error) {
	callContext, cancel := context.WithTimeout(ctx, enumerateTimeout)
	defer cancel()

	body, err := c.call(callContext, c.deviceEndpoint(), "http://www.onvif.org/ver10/device/wsdl/GetNetworkDefaultGateway", `<tds:GetNetworkDefaultGateway/>`)
	if err != nil {
		return "", err
	}

	var response struct {
		XMLName xml.Name
		IPv4    []string `xml:"NetworkGateway>IPv4Address"`
		IPv6    []string `xml:"NetworkGateway>IPv6Address"`
	}

	if err := xml.Unmarshal(body, &response); err != nil {
		return "", err
	}

	values := make([]string, 0, len(response.IPv4)+len(response.IPv6))
	for _, value := range append(response.IPv4, response.IPv6...) {
		if trimmed := strings.TrimSpace(value); trimmed != "" {
			values = append(values, trimmed)
		}
	}

	return strings.Join(values, ","), nil
}

func (c *Client) dnsServers(ctx context.Context) (string, error) {
	callContext, cancel := context.WithTimeout(ctx, enumerateTimeout)
	defer cancel()

	body, err := c.call(callContext, c.deviceEndpoint(), "http://www.onvif.org/ver10/device/wsdl/GetDNS", `<tds:GetDNS/>`)
	if err != nil {
		return "", err
	}

	var response struct {
		XMLName    xml.Name
		FromDHCP   bool     `xml:"DNSInformation>FromDHCP"`
		IPv4       []string `xml:"DNSInformation>DNSManual>IPv4Address"`
		IPv6       []string `xml:"DNSInformation>DNSManual>IPv6Address"`
		SearchPath []string `xml:"DNSInformation>SearchDomain"`
	}

	if err := xml.Unmarshal(body, &response); err != nil {
		return "", err
	}

	values := make([]string, 0, 4)
	if response.FromDHCP {
		values = append(values, "dhcp")
	}

	for _, value := range append(response.IPv4, response.IPv6...) {
		if trimmed := strings.TrimSpace(value); trimmed != "" {
			values = append(values, trimmed)
		}
	}

	for _, value := range response.SearchPath {
		if trimmed := strings.TrimSpace(value); trimmed != "" {
			values = append(values, trimmed)
		}
	}

	return strings.Join(values, ","), nil
}

func (c *Client) ntpServers(ctx context.Context) (string, error) {
	callContext, cancel := context.WithTimeout(ctx, enumerateTimeout)
	defer cancel()

	body, err := c.call(callContext, c.deviceEndpoint(), "http://www.onvif.org/ver10/device/wsdl/GetNTP", `<tds:GetNTP/>`)
	if err != nil {
		return "", err
	}

	var response struct {
		XMLName  xml.Name
		FromDHCP bool     `xml:"NTPInformation>FromDHCP"`
		IPv4     []string `xml:"NTPInformation>NTPManual>IPv4Address"`
		DNSName  []string `xml:"NTPInformation>NTPManual>DNSname"`
	}

	if err := xml.Unmarshal(body, &response); err != nil {
		return "", err
	}

	values := make([]string, 0, 4)
	if response.FromDHCP {
		values = append(values, "dhcp")
	}

	for _, value := range append(response.IPv4, response.DNSName...) {
		if trimmed := strings.TrimSpace(value); trimmed != "" {
			values = append(values, trimmed)
		}
	}

	return strings.Join(values, ","), nil
}

func (c *Client) networkProtocols(ctx context.Context) (string, error) {
	callContext, cancel := context.WithTimeout(ctx, enumerateTimeout)
	defer cancel()

	body, err := c.call(callContext, c.deviceEndpoint(), "http://www.onvif.org/ver10/device/wsdl/GetNetworkProtocols", `<tds:GetNetworkProtocols/>`)
	if err != nil {
		return "", err
	}

	var response struct {
		XMLName   xml.Name
		Protocols []struct {
			Name string `xml:"Name"`
			Port []int  `xml:"Port"`
		} `xml:"NetworkProtocols>NetworkProtocol"`
	}

	if err := xml.Unmarshal(body, &response); err != nil {
		return "", err
	}

	labels := make([]string, 0, len(response.Protocols))
	for _, protocol := range response.Protocols {
		label := strings.ToLower(strings.TrimSpace(protocol.Name))
		if label == "" {
			label = "unknown"
		}

		if len(protocol.Port) > 0 {
			ports := make([]string, 0, len(protocol.Port))
			for _, port := range protocol.Port {
				ports = append(ports, fmt.Sprintf("%d", port))
			}
			label = label + ":" + strings.Join(ports, ",")
		}

		labels = append(labels, label)
	}

	return strings.Join(labels, ","), nil
}

// Profiles 对应 Media GetProfiles，附带编码与分辨率。
func (c *Client) Profiles(ctx context.Context) ([]model.MediaProfile, error) {
	callContext, cancel := context.WithTimeout(ctx, enumerateTimeout)
	defer cancel()

	body, err := c.call(callContext, c.mediaEndpoint(), "http://www.onvif.org/ver10/media/wsdl/GetProfiles", `<trt:GetProfiles/>`)
	if err != nil {
		return nil, err
	}

	var response struct {
		XMLName  xml.Name
		Profiles []struct {
			Token        string `xml:"token,attr"`
			Name         string `xml:"Name"`
			VideoEncoder struct {
				Encoding   string `xml:"Encoding"`
				Resolution struct {
					Width  int `xml:"Width"`
					Height int `xml:"Height"`
				} `xml:"Resolution"`
			} `xml:"VideoEncoderConfiguration"`
		} `xml:"Profiles"`
	}

	if err := xml.Unmarshal(body, &response); err != nil {
		return nil, fmt.Errorf("解析 GetProfiles 失败: %w", err)
	}

	profiles := make([]model.MediaProfile, 0, len(response.Profiles))
	for _, profile := range response.Profiles {
		resolution := ""
		if profile.VideoEncoder.Resolution.Width > 0 {
			resolution = fmt.Sprintf("%dx%d", profile.VideoEncoder.Resolution.Width, profile.VideoEncoder.Resolution.Height)
		}

		profiles = append(profiles, model.MediaProfile{
			Token:      profile.Token,
			Name:       profile.Name,
			Encoding:   profile.VideoEncoder.Encoding,
			Resolution: resolution,
		})
	}

	return profiles, nil
}

// StreamURIs 对应 GetStreamUri（RTP-Unicast/RTSP），逐 profile 取地址。
func (c *Client) StreamURIs(ctx context.Context) []string {
	profiles, err := c.Profiles(ctx)
	if err != nil {
		return nil
	}

	uris := make([]string, 0, len(profiles))

	for _, profile := range profiles {
		if profile.Token == "" {
			continue
		}

		callContext, cancel := context.WithTimeout(ctx, enumerateTimeout)
		request := `<trt:GetStreamUri><trt:StreamSetup>` +
			`<tt:Stream>RTP-Unicast</tt:Stream>` +
			`<tt:Transport><tt:Protocol>RTSP</tt:Protocol></tt:Transport>` +
			`</trt:StreamSetup>` +
			`<trt:ProfileToken>` + xmlEscape(profile.Token) + `</trt:ProfileToken>` +
			`</trt:GetStreamUri>`

		body, callError := c.call(callContext, c.mediaEndpoint(), "http://www.onvif.org/ver10/media/wsdl/GetStreamUri", request)
		cancel()

		if callError != nil {
			continue
		}

		var response struct {
			XMLName xml.Name
			URI     string `xml:"MediaUri>Uri"`
		}

		if err := xml.Unmarshal(body, &response); err != nil {
			continue
		}

		if uri := strings.TrimSpace(response.URI); uri != "" {
			uris = append(uris, uri)
		}
	}

	return uris
}

// SnapshotURIs 对应 GetSnapshotUri，逐 profile 取快照地址。
func (c *Client) SnapshotURIs(ctx context.Context) []model.SnapshotURI {
	profiles, err := c.Profiles(ctx)
	if err != nil {
		return nil
	}

	snapshots := make([]model.SnapshotURI, 0, len(profiles))

	for _, profile := range profiles {
		if profile.Token == "" {
			continue
		}

		callContext, cancel := context.WithTimeout(ctx, enumerateTimeout)
		request := `<trt:GetSnapshotUri><trt:ProfileToken>` + xmlEscape(profile.Token) + `</trt:ProfileToken></trt:GetSnapshotUri>`

		body, callError := c.call(callContext, c.mediaEndpoint(), "http://www.onvif.org/ver10/media/wsdl/GetSnapshotUri", request)
		cancel()

		if callError != nil {
			continue
		}

		var response struct {
			XMLName xml.Name
			URI     string `xml:"MediaUri>Uri"`
		}

		if err := xml.Unmarshal(body, &response); err != nil {
			continue
		}

		uri := strings.TrimSpace(response.URI)
		if uri == "" {
			continue
		}

		name := profile.Name
		if name == "" {
			name = profile.Token
		}

		snapshots = append(snapshots, model.SnapshotURI{
			Profile: name,
			Token:   profile.Token,
			URI:     uri,
		})
	}

	return snapshots
}

// NetworkInterfaces 对应 GetNetworkInterfaces。
func (c *Client) NetworkInterfaces(ctx context.Context) []model.OnvifInterface {
	callContext, cancel := context.WithTimeout(ctx, enumerateTimeout)
	defer cancel()

	body, err := c.call(callContext, c.deviceEndpoint(), "http://www.onvif.org/ver10/device/wsdl/GetNetworkInterfaces", `<tds:GetNetworkInterfaces/>`)
	if err != nil {
		return nil
	}

	var response struct {
		XMLName    xml.Name
		Interfaces []struct {
			Info struct {
				Name      string `xml:"Name"`
				HwAddress string `xml:"HwAddress"`
			} `xml:"Info"`
			IPv4 struct {
				Config struct {
					Manual []struct {
						Address string `xml:"Address"`
						Prefix  int    `xml:"PrefixLength"`
					} `xml:"Manual"`
					FromDHCP struct {
						Address string `xml:"Address"`
						Prefix  int    `xml:"PrefixLength"`
					} `xml:"FromDHCP"`
				} `xml:"Config"`
			} `xml:"IPv4"`
		} `xml:"NetworkInterfaces"`
	}

	if err := xml.Unmarshal(body, &response); err != nil {
		return nil
	}

	interfaces := make([]model.OnvifInterface, 0, len(response.Interfaces))

	for _, entry := range response.Interfaces {
		addresses := make([]string, 0, 2)

		for _, manual := range entry.IPv4.Config.Manual {
			if manual.Address != "" {
				addresses = append(addresses, fmt.Sprintf("%s/%d", manual.Address, manual.Prefix))
			}
		}

		if entry.IPv4.Config.FromDHCP.Address != "" {
			addresses = append(addresses, fmt.Sprintf("%s/%d", entry.IPv4.Config.FromDHCP.Address, entry.IPv4.Config.FromDHCP.Prefix))
		}

		interfaceType := "unknown"
		switch {
		case strings.HasPrefix(entry.Info.Name, "wl"):
			interfaceType = "wifi"
		case strings.HasPrefix(entry.Info.Name, "eth"):
			interfaceType = "ethernet"
		}

		interfaces = append(interfaces, model.OnvifInterface{
			Name: entry.Info.Name,
			MAC:  entry.Info.HwAddress,
			IPv4: strings.Join(addresses, ","),
			Type: interfaceType,
		})
	}

	return interfaces
}

// SystemLogs 对应 GetSystemLog，取 System 与 Access 两类日志。
func (c *Client) SystemLogs(ctx context.Context) map[string]string {
	logs := make(map[string]string, 2)

	for _, logType := range []string{"System", "Access"} {
		callContext, cancel := context.WithTimeout(ctx, enumerateTimeout)
		request := `<tds:GetSystemLog><tds:LogType>` + logType + `</tds:LogType></tds:GetSystemLog>`

		body, err := c.call(callContext, c.deviceEndpoint(), "http://www.onvif.org/ver10/device/wsdl/GetSystemLog", request)
		cancel()

		if err != nil {
			continue
		}

		var response struct {
			XMLName xml.Name
			Content string `xml:"SystemLog>String"`
		}

		if err := xml.Unmarshal(body, &response); err != nil {
			continue
		}

		if content := strings.TrimSpace(response.Content); content != "" {
			logs[logType] = content
		}
	}

	return logs
}

// Capabilities 汇总 PTZ/OSD/Imaging 的可用性。
func (c *Client) Capabilities(ctx context.Context) model.OnvifCapabilities {
	capabilities := model.OnvifCapabilities{}

	capabilities.Ptz = c.supportsPtz(ctx)

	return capabilities
}
