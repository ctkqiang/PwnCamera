package pubcam

import "strings"

const (
	// EndpointSingapore 新加坡 LTA / Data.gov.sg 交通快照 JSON 接口。
	EndpointSingapore = "https://api.data.gov.sg/v1/transport/traffic-images"

	// EndpointHongKongXML 香港运输署官方 XML 点位清单。
	EndpointHongKongXML = "https://static.data.gov.hk/td/traffic-snapshot-images/code/Traffic_Camera_Locations_En.xml"
	// EndpointHongKongCSV 香港运输署官方 CSV 点位清单（XML 失败时自动回退）。
	EndpointHongKongCSV = "https://static.data.gov.hk/td/traffic-snapshot-images/code/Traffic_Camera_Locations_En.csv"
	// EndpointHongKongImageBase 香港运输署快照图片前缀（如 BC101F.JPG）。
	EndpointHongKongImageBase = "https://tdcctv.data.one.gov.hk/"

	// EndpointFinland 芬兰 Fintraffic Digitraffic 道路气象摄像头站点接口。
	EndpointFinland = "https://tie.digitraffic.fi/api/weathercam/v1/stations"
	// EndpointFinlandImageBase 芬兰 Digitraffic 预设快照地址前缀（如 C0150201.jpg）。
	EndpointFinlandImageBase = "https://weathercam.digitraffic.fi/"

	// EndpointUK 英国伦敦 TfL JamCams 公开交通摄像头接口。
	EndpointUK = "https://api.tfl.gov.uk/Place/Type/JamCam"

	// EndpointOSM OpenStreetMap Overpass 公共解释器端点。
	EndpointOSM = "https://overpass-api.de/api/interpreter"
)

// providerCatalog 按展示顺序注册全部 5 个公开数据源。
var providerCatalog = []ProviderInfo{
	{
		ID:              ProviderSingapore,
		Aliases:         []string{"singapore", "lta", "datagovsg"},
		Region:          "Singapore",
		Provider:        "LTA / Data.gov.sg",
		Category:        "Traffic",
		Format:          "JSON + JPEG snapshot",
		Endpoint:        EndpointSingapore,
		Reference:       "https://api.data.gov.sg/v1/transport/traffic-images (x-api-key optional for higher limits)",
		Notes:           "Optional x-api-key header (--api-key or PWNCAMERA_SG_API_KEY) for higher rate limits.",
		EnvKeyHint:      "PWNCAMERA_SG_API_KEY",
		HasLiveImage:    true,
		HasLiveVideo:    false,
		SupportsGeoJSON: true,
	},
	{
		ID:              ProviderHongKong,
		Aliases:         []string{"hongkong", "hong-kong", "td", "datagovhk"},
		Region:          "Hong Kong",
		Provider:        "Transport Dept / DATA.GOV.HK",
		Category:        "Traffic",
		Format:          "XML / CSV registry + JPEG snapshot",
		Endpoint:        EndpointHongKongXML,
		Reference:       "https://tdcctv.data.one.gov.hk/ (e.g., BC101F.JPG)",
		Notes:           "Fetches XML registry with automatic CSV fallback; snapshots served at https://tdcctv.data.one.gov.hk/<KEY>.JPG.",
		HasLiveImage:    true,
		HasLiveVideo:    false,
		SupportsGeoJSON: true,
	},
	{
		ID:              ProviderFinland,
		Aliases:         []string{"finland", "fintraffic", "digitraffic"},
		Region:          "Finland",
		Provider:        "Fintraffic Digitraffic",
		Category:        "Traffic / Weather",
		Format:          "REST JSON + snapshot",
		Endpoint:        EndpointFinland,
		Reference:       "digitraffic.fi (/api/weathercam/v1/...)",
		Notes:           "Sends Digitraffic-User header and gzip; expands station presets into direct JPEG snapshot URLs.",
		HasLiveImage:    true,
		HasLiveVideo:    false,
		SupportsGeoJSON: true,
	},
	{
		ID:              ProviderUK,
		Aliases:         []string{"london", "tfl", "jamcam", "jamcams", "gb"},
		Region:          "UK (London)",
		Provider:        "TfL JamCams",
		Category:        "Traffic",
		Format:          "JSON + JPEG / MP4",
		Endpoint:        EndpointUK,
		Reference:       "https://api.tfl.gov.uk/Place/Type/JamCam (key recommended, not always required)",
		Notes:           "Optional app_key (--api-key or PWNCAMERA_TFL_API_KEY) recommended for stability; provides JPEG snapshots and MP4 clips.",
		EnvKeyHint:      "PWNCAMERA_TFL_API_KEY",
		HasLiveImage:    true,
		HasLiveVideo:    true,
		SupportsGeoJSON: true,
	},
	{
		ID:              ProviderOSM,
		Aliases:         []string{"global", "overpass", "openstreetmap", "surveillance"},
		Region:          "Global (Metadata)",
		Provider:        "OpenStreetMap Overpass",
		Category:        "Map / Registry",
		Format:          "Overpass JSON / GeoJSON",
		Endpoint:        EndpointOSM,
		Reference:       "man_made=surveillance (locations/density, mostly no live video URLs)",
		Notes:           "Queries man_made=surveillance within --bbox or --lat/--lon/--radius; returns locations, tags and optional GeoJSON.",
		HasLiveImage:    false,
		HasLiveVideo:    false,
		SupportsGeoJSON: true,
		MetadataOnly:    true,
	},
}

// OSMCityPresets 提供常用城市的紧凑边界框，方便在 TUI 与移动端一键体验 Overpass 查询。
var OSMCityPresets = []CityPreset{
	{ID: "london", Name: "London (Central)", BBox: "51.5000,-0.1450,51.5200,-0.1150"},
	{ID: "singapore", Name: "Singapore (Marina)", BBox: "1.2750,103.8400,1.2980,103.8680"},
	{ID: "hongkong", Name: "Hong Kong (Central)", BBox: "22.2750,114.1480,22.2880,114.1720"},
	{ID: "helsinki", Name: "Helsinki (Center)", BBox: "60.1600,24.9250,60.1780,24.9600"},
	{ID: "tokyo", Name: "Tokyo (Shibuya)", BBox: "35.6540,139.6920,35.6660,139.7100"},
}

// Providers 返回全部已注册公开数据源的副本。
func Providers() []ProviderInfo {
	out := make([]ProviderInfo, len(providerCatalog))
	for i, p := range providerCatalog {
		cp := p
		if len(p.Aliases) > 0 {
			cp.Aliases = append([]string(nil), p.Aliases...)
		}
		out[i] = cp
	}

	return out
}

// ProviderIDs 返回全部数据源标准 ID 列表（按注册顺序）。
func ProviderIDs() []string {
	ids := make([]string, 0, len(providerCatalog))
	for _, p := range providerCatalog {
		ids = append(ids, p.ID)
	}

	return ids
}

// LookupProvider 按 ID 或别名（大小写不敏感）查找公开数据源。
func LookupProvider(name string) (ProviderInfo, bool) {
	needle := strings.ToLower(strings.TrimSpace(name))
	if needle == "" {
		return ProviderInfo{}, false
	}

	for _, p := range providerCatalog {
		if p.ID == needle {
			return p, true
		}
		for _, alias := range p.Aliases {
			if alias == needle {
				return p, true
			}
		}
	}

	return ProviderInfo{}, false
}
