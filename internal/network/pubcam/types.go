// Package pubcam 实现公开政府交通/气象摄像头数据源与 OpenStreetMap
// 监控点位注册表（Overpass）的只读拉取、解析、过滤、GeoJSON 导出与快照下载。
//
// 纯 Go 标准库实现，无额外第三方依赖，供 CLI、TUI 与移动端 App 共用。
package pubcam

import (
	"fmt"
	"math"
	"strings"
	"time"
)

const (
	// ProviderSingapore 新加坡 LTA / Data.gov.sg 交通快照。
	ProviderSingapore = "sg"
	// ProviderHongKong 香港运输署 / DATA.GOV.HK 交通快照。
	ProviderHongKong = "hk"
	// ProviderFinland 芬兰 Fintraffic Digitraffic 道路气象摄像头。
	ProviderFinland = "fi"
	// ProviderUK 英国伦敦 TfL JamCams 交通快照与短视频。
	ProviderUK = "uk"
	// ProviderOSM 全球 OpenStreetMap Overpass man_made=surveillance 点位注册表。
	ProviderOSM = "osm"

	// DefaultTimeout 单次 HTTP 拉取默认超时。
	DefaultTimeout = 20 * time.Second
	// DefaultSnapshotTimeout 单张快照下载默认超时。
	DefaultSnapshotTimeout = 15 * time.Second
	// MaxFeedBodyBytes 防止异常或恶意超大响应撑爆内存（32 MiB 足以覆盖全部官方源）。
	MaxFeedBodyBytes = 32 * 1024 * 1024
	// MaxSnapshotBytes 单张公开快照体积上限（16 MiB）。
	MaxSnapshotBytes = 16 * 1024 * 1024
	// DefaultOSMRadiusMeters 使用 --lat/--lon 查询 Overpass 时的默认搜索半径。
	DefaultOSMRadiusMeters = 1000
	// DefaultOSMBBox 未指定地理边界时的默认 Overpass 查询区域（伦敦市中心小范围，避免全网超时）。
	DefaultOSMBBox = "51.5000,-0.1450,51.5200,-0.1150"
)

// ProviderInfo 描述一个公开摄像头/监控数据源的元信息。
type ProviderInfo struct {
	ID              string   `json:"id"`
	Aliases         []string `json:"aliases,omitempty"`
	Region          string   `json:"region"`
	Provider        string   `json:"provider"`
	Category        string   `json:"category"`
	Format          string   `json:"format"`
	Endpoint        string   `json:"endpoint"`
	Reference       string   `json:"reference"`
	Notes           string   `json:"notes,omitempty"`
	EnvKeyHint      string   `json:"env_key_hint,omitempty"`
	HasLiveImage    bool     `json:"has_live_image"`
	HasLiveVideo    bool     `json:"has_live_video"`
	SupportsGeoJSON bool     `json:"supports_geojson"`
	MetadataOnly    bool     `json:"metadata_only"`
}

// Camera 表示一条归一化后的公开摄像头或监控点位记录。
type Camera struct {
	ID           string            `json:"id"`
	ProviderID   string            `json:"provider_id"`
	Region       string            `json:"region"`
	Provider     string            `json:"provider"`
	Category     string            `json:"category"`
	Name         string            `json:"name"`
	District     string            `json:"district,omitempty"`
	Road         string            `json:"road,omitempty"`
	Direction    string            `json:"direction,omitempty"`
	Latitude     float64           `json:"latitude,omitempty"`
	Longitude    float64           `json:"longitude,omitempty"`
	HasCoords    bool              `json:"has_coords"`
	SnapshotURL  string            `json:"snapshot_url,omitempty"`
	VideoURL     string            `json:"video_url,omitempty"`
	Available    bool              `json:"available"`
	MetadataOnly bool              `json:"metadata_only,omitempty"`
	UpdatedAt    string            `json:"updated_at,omitempty"`
	Width        int               `json:"width,omitempty"`
	Height       int               `json:"height,omitempty"`
	Tags         map[string]string `json:"tags,omitempty"`
}

// DisplayName 返回摄像头可读名称（缺失时退回地区或 ID）。
func (c Camera) DisplayName() string {
	for _, candidate := range []string{c.Name, c.Road, c.District, c.ID} {
		if trimmed := strings.TrimSpace(candidate); trimmed != "" {
			return trimmed
		}
	}

	return "unknown"
}

// CoordsText 返回格式化后的经纬度文本；无坐标时返回空串。
func (c Camera) CoordsText() string {
	if !c.HasCoords {
		return ""
	}

	return fmt.Sprintf("%.5f, %.5f", c.Latitude, c.Longitude)
}

// MediaSummary 返回该记录支持的媒体类型摘要（JPEG / MP4 / Metadata）。
func (c Camera) MediaSummary() string {
	parts := make([]string, 0, 2)
	if c.SnapshotURL != "" {
		parts = append(parts, "JPEG")
	}
	if c.VideoURL != "" {
		parts = append(parts, "MP4")
	}
	if len(parts) == 0 {
		if c.MetadataOnly {
			return "Metadata"
		}
		return "None"
	}

	return strings.Join(parts, "+")
}

// BBox 表示地理边界框（南纬,西经,北纬,东经），供 Overpass 等空间查询使用。
type BBox struct {
	South float64 `json:"south"`
	West  float64 `json:"west"`
	North float64 `json:"north"`
	East  float64 `json:"east"`
}

// String 返回 Overpass 使用的 "south,west,north,east" 格式。
func (b BBox) String() string {
	return fmt.Sprintf("%.5f,%.5f,%.5f,%.5f", b.South, b.West, b.North, b.East)
}

// Validate 检查边界框坐标合法性。
func (b BBox) Validate() error {
	if math.IsNaN(b.South) || math.IsNaN(b.West) || math.IsNaN(b.North) || math.IsNaN(b.East) {
		return fmt.Errorf("bbox 坐标不能为 NaN")
	}
	if b.South < -90 || b.South > 90 || b.North < -90 || b.North > 90 {
		return fmt.Errorf("纬度必须在 -90 到 90 之间")
	}
	if b.West < -180 || b.West > 180 || b.East < -180 || b.East > 180 {
		return fmt.Errorf("经度必须在 -180 到 180 之间")
	}
	if b.South >= b.North {
		return fmt.Errorf("bbox 南纬 (%.5f) 必须小于北纬 (%.5f)", b.South, b.North)
	}
	if b.West >= b.East {
		return fmt.Errorf("bbox 西经 (%.5f) 必须小于东经 (%.5f)", b.West, b.East)
	}

	return nil
}

// CityPreset 是 Overpass 快捷城市边界框预设（供 TUI 与移动端一键切换）。
type CityPreset struct {
	ID   string
	Name string
	BBox string
}

// FetchOptions 控制公开摄像头数据源的拉取与过滤行为。
type FetchOptions struct {
	Provider      string
	Query         string
	Limit         int
	AvailableOnly bool
	HasVideoOnly  bool
	APIKey        string
	// Format 仅对支持多格式的数据源生效（如香港源支持 auto / xml / csv）。
	Format       string
	BBox         string
	Lat          float64
	Lon          float64
	HasCenter    bool
	RadiusMeters int
	// Endpoint 允许覆盖默认官方地址（用于镜像、代理或单元测试）。
	Endpoint  string
	Timeout   time.Duration
	UserAgent string
}

// FetchResult 是一次公开源拉取的完整结果。
type FetchResult struct {
	Provider      ProviderInfo `json:"provider"`
	Cameras       []Camera     `json:"cameras"`
	TotalCount    int          `json:"total_count"`
	FilteredCount int          `json:"filtered_count"`
	LiveImageCnt  int          `json:"live_image_count"`
	LiveVideoCnt  int          `json:"live_video_count"`
	FetchedAt     time.Time    `json:"fetched_at"`
	ElapsedMillis int64        `json:"elapsed_ms"`
	Format        string       `json:"format,omitempty"`
	BBox          string       `json:"bbox,omitempty"`
	Warnings      []string     `json:"warnings,omitempty"`
}

// Snapshot 表示从公开摄像头端点抓回的单帧静态图。
type Snapshot struct {
	CameraID    string    `json:"camera_id"`
	ProviderID  string    `json:"provider_id"`
	URL         string    `json:"url"`
	ContentType string    `json:"content_type"`
	Extension   string    `json:"extension"`
	Data        []byte    `json:"-"`
	FetchedAt   time.Time `json:"fetched_at"`
}

// GeoJSONFeatureCollection 是 RFC 7946 GeoJSON 集合，供地图/GIS 工具或 --geojson 输出使用。
type GeoJSONFeatureCollection struct {
	Type     string           `json:"type"`
	Metadata map[string]any   `json:"metadata,omitempty"`
	Features []GeoJSONFeature `json:"features"`
}

// GeoJSONFeature 表示单个地理点位要素。
type GeoJSONFeature struct {
	Type       string           `json:"type"`
	ID         string           `json:"id,omitempty"`
	Geometry   *GeoJSONGeometry `json:"geometry"`
	Properties map[string]any   `json:"properties"`
}

// GeoJSONGeometry 表示 Point 几何坐标（GeoJSON 规范顺序为 [longitude, latitude]）。
type GeoJSONGeometry struct {
	Type        string    `json:"type"`
	Coordinates []float64 `json:"coordinates"`
}

// ToGeoJSON 将任意 FetchResult 转为标准 GeoJSON FeatureCollection。
func ToGeoJSON(result *FetchResult) GeoJSONFeatureCollection {
	collection := GeoJSONFeatureCollection{
		Type:     "FeatureCollection",
		Features: make([]GeoJSONFeature, 0),
	}

	if result == nil {
		return collection
	}

	collection.Metadata = map[string]any{
		"provider_id": result.Provider.ID,
		"provider":    result.Provider.Provider,
		"region":      result.Provider.Region,
		"category":    result.Provider.Category,
		"fetched_at":  result.FetchedAt.UTC().Format(time.RFC3339),
		"total_count": result.TotalCount,
		"shown_count": len(result.Cameras),
	}
	if result.BBox != "" {
		collection.Metadata["bbox"] = result.BBox
	}

	for _, cam := range result.Cameras {
		props := map[string]any{
			"id":            cam.ID,
			"provider_id":   cam.ProviderID,
			"region":        cam.Region,
			"provider":      cam.Provider,
			"category":      cam.Category,
			"name":          cam.DisplayName(),
			"available":     cam.Available,
			"metadata_only": cam.MetadataOnly,
		}
		if cam.District != "" {
			props["district"] = cam.District
		}
		if cam.Road != "" {
			props["road"] = cam.Road
		}
		if cam.Direction != "" {
			props["direction"] = cam.Direction
		}
		if cam.SnapshotURL != "" {
			props["snapshot_url"] = cam.SnapshotURL
		}
		if cam.VideoURL != "" {
			props["video_url"] = cam.VideoURL
		}
		if cam.UpdatedAt != "" {
			props["updated_at"] = cam.UpdatedAt
		}
		if cam.Width > 0 && cam.Height > 0 {
			props["width"] = cam.Width
			props["height"] = cam.Height
		}
		if len(cam.Tags) > 0 {
			props["tags"] = cam.Tags
		}

		var geom *GeoJSONGeometry
		if cam.HasCoords {
			geom = &GeoJSONGeometry{
				Type:        "Point",
				Coordinates: []float64{cam.Longitude, cam.Latitude},
			}
		}

		collection.Features = append(collection.Features, GeoJSONFeature{
			Type:       "Feature",
			ID:         cam.ID,
			Geometry:   geom,
			Properties: props,
		})
	}

	return collection
}
