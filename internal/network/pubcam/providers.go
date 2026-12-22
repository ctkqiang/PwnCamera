package pubcam

import (
	"bytes"
	"context"
	"encoding/csv"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
)

// ============================================================================
// 1. Singapore — LTA / Data.gov.sg
// ============================================================================

type sgTrafficResponse struct {
	APIInfo struct {
		Status string `json:"status"`
	} `json:"api_info"`
	Items []struct {
		Timestamp string `json:"timestamp"`
		Cameras   []struct {
			Timestamp string `json:"timestamp"`
			Image     string `json:"image"`
			CameraID  string `json:"camera_id"`
			Location  struct {
				Latitude  float64 `json:"latitude"`
				Longitude float64 `json:"longitude"`
			} `json:"location"`
			ImageMetadata struct {
				Height int    `json:"height"`
				Width  int    `json:"width"`
				MD5    string `json:"md5"`
			} `json:"image_metadata"`
		} `json:"cameras"`
	} `json:"items"`
}

func fetchSingapore(ctx context.Context, client *http.Client, info ProviderInfo, opts FetchOptions) ([]Camera, string, []string, error) {
	endpoint := strings.TrimSpace(opts.Endpoint)
	if endpoint == "" {
		endpoint = EndpointSingapore
	}

	headers := map[string]string{
		"Accept": "application/json",
	}
	if key := resolveAPIKey(opts.APIKey, "PWNCAMERA_SG_API_KEY", "DATA_GOV_SG_API_KEY"); key != "" {
		headers["x-api-key"] = key
	}

	body, _, err := httpGet(ctx, client, endpoint, headers)
	if err != nil {
		return nil, "", nil, fmt.Errorf("拉取新加坡 LTA 交通摄像头失败: %w", err)
	}

	cameras, err := ParseSingaporeJSON(body, info)
	if err != nil {
		return nil, "", nil, err
	}

	return cameras, "json", nil, nil
}

// ParseSingaporeJSON 解析 Data.gov.sg /v1/transport/traffic-images JSON 响应。
func ParseSingaporeJSON(data []byte, info ProviderInfo) ([]Camera, error) {
	var payload sgTrafficResponse
	if err := json.Unmarshal(data, &payload); err != nil {
		return nil, fmt.Errorf("解析新加坡交通摄像头 JSON 失败: %w", err)
	}

	cameras := make([]Camera, 0)
	seen := make(map[string]bool)

	for _, item := range payload.Items {
		for _, entry := range item.Cameras {
			id := strings.TrimSpace(entry.CameraID)
			if id == "" || seen[id] {
				continue
			}
			seen[id] = true

			hasCoords := entry.Location.Latitude != 0 || entry.Location.Longitude != 0
			tags := map[string]string{}
			if entry.ImageMetadata.MD5 != "" {
				tags["md5"] = entry.ImageMetadata.MD5
			}

			updated := strings.TrimSpace(entry.Timestamp)
			if updated == "" {
				updated = strings.TrimSpace(item.Timestamp)
			}

			cameras = append(cameras, Camera{
				ID:          id,
				ProviderID:  info.ID,
				Region:      info.Region,
				Provider:    info.Provider,
				Category:    info.Category,
				Name:        fmt.Sprintf("LTA Camera %s", id),
				Latitude:    entry.Location.Latitude,
				Longitude:   entry.Location.Longitude,
				HasCoords:   hasCoords,
				SnapshotURL: strings.TrimSpace(entry.Image),
				Available:   strings.TrimSpace(entry.Image) != "",
				UpdatedAt:   updated,
				Width:       entry.ImageMetadata.Width,
				Height:      entry.ImageMetadata.Height,
				Tags:        tags,
			})
		}
	}

	sort.Slice(cameras, func(i, j int) bool {
		return cameras[i].ID < cameras[j].ID
	})

	return cameras, nil
}

// ============================================================================
// 2. Hong Kong — Transport Dept / DATA.GOV.HK
// ============================================================================

// HongKongSnapshotURL 根据香港运输署摄像头 Key（如 BC101F）拼出公开快照地址。
func HongKongSnapshotURL(key string) string {
	clean := strings.TrimSpace(key)
	clean = strings.TrimSuffix(clean, ".JPG")
	clean = strings.TrimSuffix(clean, ".jpg")
	if clean == "" {
		return ""
	}

	return EndpointHongKongImageBase + strings.ToUpper(clean) + ".JPG"
}

func fetchHongKong(ctx context.Context, client *http.Client, info ProviderInfo, opts FetchOptions) ([]Camera, string, []string, error) {
	format := strings.ToLower(strings.TrimSpace(opts.Format))
	if format == "" {
		format = "auto"
	}

	var warnings []string

	// 用户显式覆盖端点时按格式或内容特征解析。
	if custom := strings.TrimSpace(opts.Endpoint); custom != "" {
		body, ct, err := httpGet(ctx, client, custom, map[string]string{
			"Accept": "application/xml,text/xml,text/csv,*/*;q=0.8",
		})
		if err != nil {
			return nil, "", nil, fmt.Errorf("拉取香港交通摄像头清单失败: %w", err)
		}

		if format == "csv" || (format == "auto" && (strings.Contains(strings.ToLower(ct), "csv") || strings.HasSuffix(strings.ToLower(custom), ".csv") || !looksLikeXML(body))) {
			cams, parseErr := ParseHongKongCSV(body, info)
			return cams, "csv", warnings, parseErr
		}

		cams, parseErr := ParseHongKongXML(body, info)
		return cams, "xml", warnings, parseErr
	}

	if format == "csv" {
		body, _, err := httpGet(ctx, client, EndpointHongKongCSV, map[string]string{"Accept": "text/csv,*/*"})
		if err != nil {
			return nil, "", nil, fmt.Errorf("拉取香港交通摄像头 CSV 清单失败: %w", err)
		}
		cams, parseErr := ParseHongKongCSV(body, info)
		return cams, "csv", warnings, parseErr
	}

	// 默认优先 XML，失败时自动回退 CSV。
	xmlBody, _, xmlErr := httpGet(ctx, client, EndpointHongKongXML, map[string]string{"Accept": "application/xml,text/xml,*/*"})
	if xmlErr == nil {
		cams, parseErr := ParseHongKongXML(xmlBody, info)
		if parseErr == nil && len(cams) > 0 {
			return cams, "xml", warnings, nil
		}
		if format == "xml" {
			return nil, "", nil, parseErr
		}
		if parseErr != nil {
			warnings = append(warnings, fmt.Sprintf("香港 XML 解析异常（已回退 CSV）: %v", parseErr))
		}
	} else {
		if format == "xml" {
			return nil, "", nil, fmt.Errorf("拉取香港交通摄像头 XML 清单失败: %w", xmlErr)
		}
		warnings = append(warnings, fmt.Sprintf("香港 XML 拉取失败（已回退 CSV）: %v", xmlErr))
	}

	csvBody, _, csvErr := httpGet(ctx, client, EndpointHongKongCSV, map[string]string{"Accept": "text/csv,*/*"})
	if csvErr != nil {
		return nil, "", warnings, fmt.Errorf("拉取香港交通摄像头清单失败（XML: %v; CSV: %w）", xmlErr, csvErr)
	}

	cams, parseErr := ParseHongKongCSV(csvBody, info)
	return cams, "csv", warnings, parseErr
}

func looksLikeXML(data []byte) bool {
	trimmed := bytes.TrimSpace(bytes.TrimPrefix(data, []byte{0xEF, 0xBB, 0xBF}))
	return bytes.HasPrefix(trimmed, []byte("<"))
}

// ParseHongKongXML 兼容解析 DATA.GOV.HK 运输署交通快照 XML（<image-list><image>...</image></image-list>）。
// 字段名兼容大小写与下划线变体（key / key_ / region / district / description / latitude / longitude / url）。
func ParseHongKongXML(data []byte, info ProviderInfo) ([]Camera, error) {
	clean := bytes.TrimPrefix(data, []byte{0xEF, 0xBB, 0xBF})
	decoder := xml.NewDecoder(bytes.NewReader(clean))

	cameras := make([]Camera, 0)
	seen := make(map[string]bool)

	var (
		inItem    bool
		itemTag   string
		fields    map[string]string
		activeTag string
		textBuf   strings.Builder
	)

	for {
		tok, err := decoder.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("解析香港交通摄像头 XML 失败: %w", err)
		}

		switch elem := tok.(type) {
		case xml.StartElement:
			name := strings.ToLower(strings.TrimSpace(elem.Name.Local))
			if !inItem && (name == "image" || name == "camera" || name == "row" || name == "record") {
				inItem = true
				itemTag = name
				fields = make(map[string]string, 8)
				activeTag = ""
				continue
			}
			if inItem {
				activeTag = name
				textBuf.Reset()
			}

		case xml.CharData:
			if inItem && activeTag != "" {
				textBuf.Write(elem)
			}

		case xml.EndElement:
			name := strings.ToLower(strings.TrimSpace(elem.Name.Local))
			if inItem && name == itemTag {
				if cam, ok := buildHongKongCamera(fields, info); ok && !seen[cam.ID] {
					seen[cam.ID] = true
					cameras = append(cameras, cam)
				}
				inItem = false
				itemTag = ""
				activeTag = ""
				fields = nil
				continue
			}
			if inItem && activeTag == name {
				fields[name] = strings.TrimSpace(textBuf.String())
				activeTag = ""
				textBuf.Reset()
			}
		}
	}

	sort.Slice(cameras, func(i, j int) bool {
		return cameras[i].ID < cameras[j].ID
	})

	return cameras, nil
}

// ParseHongKongCSV 兼容解析 DATA.GOV.HK 运输署交通快照 CSV 清单。
func ParseHongKongCSV(data []byte, info ProviderInfo) ([]Camera, error) {
	clean := bytes.TrimPrefix(data, []byte{0xEF, 0xBB, 0xBF})
	reader := csv.NewReader(bytes.NewReader(clean))
	reader.FieldsPerRecord = -1
	reader.LazyQuotes = true

	rows, err := reader.ReadAll()
	if err != nil {
		return nil, fmt.Errorf("解析香港交通摄像头 CSV 失败: %w", err)
	}
	if len(rows) < 2 {
		return nil, nil
	}

	headers := make([]string, len(rows[0]))
	for i, h := range rows[0] {
		headers[i] = strings.ToLower(strings.TrimSpace(strings.TrimPrefix(h, "\ufeff")))
	}

	cameras := make([]Camera, 0, len(rows)-1)
	seen := make(map[string]bool)

	for _, row := range rows[1:] {
		fields := make(map[string]string, len(headers))
		for i, h := range headers {
			if i < len(row) {
				fields[h] = strings.TrimSpace(row[i])
			}
		}

		if cam, ok := buildHongKongCamera(fields, info); ok && !seen[cam.ID] {
			seen[cam.ID] = true
			cameras = append(cameras, cam)
		}
	}

	sort.Slice(cameras, func(i, j int) bool {
		return cameras[i].ID < cameras[j].ID
	})

	return cameras, nil
}

func buildHongKongCamera(fields map[string]string, info ProviderInfo) (Camera, bool) {
	key := firstField(fields, "key", "key_", "camera_key", "id")
	rawURL := firstField(fields, "url", "image_url", "imageurl", "snapshot_url")
	if key == "" && rawURL != "" {
		// 从 URL 末段反推 Key（如 https://tdcctv.data.one.gov.hk/BC101F.JPG → BC101F）。
		parts := strings.Split(strings.TrimRight(rawURL, "/"), "/")
		last := parts[len(parts)-1]
		key = strings.TrimSuffix(strings.TrimSuffix(last, ".JPG"), ".jpg")
	}
	if key == "" {
		return Camera{}, false
	}

	snapshotURL := rawURL
	if snapshotURL == "" {
		snapshotURL = HongKongSnapshotURL(key)
	}

	region := firstField(fields, "region", "area")
	district := firstField(fields, "district")
	desc := firstField(fields, "description", "location", "name")
	if desc == "" {
		desc = key
	}

	lat, latOK := parseOptionalFloat(firstField(fields, "latitude", "lat"))
	lon, lonOK := parseOptionalFloat(firstField(fields, "longitude", "lon", "lng"))
	hasCoords := latOK && lonOK && (lat != 0 || lon != 0)

	tags := map[string]string{}
	if region != "" {
		tags["hk_region"] = region
	}
	if easting := firstField(fields, "easting"); easting != "" {
		tags["easting"] = easting
	}
	if northing := firstField(fields, "northing"); northing != "" {
		tags["northing"] = northing
	}

	if district == "" {
		district = region
	}

	return Camera{
		ID:          key,
		ProviderID:  info.ID,
		Region:      info.Region,
		Provider:    info.Provider,
		Category:    info.Category,
		Name:        desc,
		District:    district,
		Road:        desc,
		Latitude:    lat,
		Longitude:   lon,
		HasCoords:   hasCoords,
		SnapshotURL: snapshotURL,
		Available:   snapshotURL != "",
		Tags:        tags,
	}, true
}

// ============================================================================
// 3. Finland — Fintraffic Digitraffic
// ============================================================================

type fiStationsResponse struct {
	DataUpdatedTime string `json:"dataUpdatedTime"`
	Features        []struct {
		ID       string `json:"id"`
		Geometry struct {
			Type        string    `json:"type"`
			Coordinates []float64 `json:"coordinates"`
		} `json:"geometry"`
		Properties struct {
			ID               string            `json:"id"`
			Name             string            `json:"name"`
			Names            map[string]string `json:"names"`
			CollectionStatus string            `json:"collectionStatus"`
			State            string            `json:"state"`
			Municipality     string            `json:"municipality"`
			Province         string            `json:"province"`
			DataUpdatedTime  string            `json:"dataUpdatedTime"`
			Presets          []struct {
				ID               string `json:"id"`
				PresetID         string `json:"presetId"`
				PresentationName string `json:"presentationName"`
				ImageURL         string `json:"imageUrl"`
				InCollection     *bool  `json:"inCollection"`
				MeasuredTime     string `json:"measuredTime"`
			} `json:"presets"`
		} `json:"properties"`
	} `json:"features"`
}

func fetchFinland(ctx context.Context, client *http.Client, info ProviderInfo, opts FetchOptions) ([]Camera, string, []string, error) {
	endpoint := strings.TrimSpace(opts.Endpoint)
	if endpoint == "" {
		endpoint = EndpointFinland
	}

	ua := strings.TrimSpace(opts.UserAgent)
	if ua == "" {
		ua = defaultUserAgent
	}

	headers := map[string]string{
		"Accept":           "application/json",
		"Digitraffic-User": ua,
	}

	body, _, err := httpGet(ctx, client, endpoint, headers)
	if err != nil {
		return nil, "", nil, fmt.Errorf("拉取芬兰 Digitraffic 道路气象摄像头失败: %w", err)
	}

	cameras, err := ParseFinlandJSON(body, info)
	if err != nil {
		return nil, "", nil, err
	}

	return cameras, "geojson", nil, nil
}

// ParseFinlandJSON 解析 Fintraffic Digitraffic /api/weathercam/v1/stations GeoJSON 响应。
func ParseFinlandJSON(data []byte, info ProviderInfo) ([]Camera, error) {
	var payload fiStationsResponse
	if err := json.Unmarshal(data, &payload); err != nil {
		return nil, fmt.Errorf("解析芬兰 Digitraffic JSON 失败: %w", err)
	}

	cameras := make([]Camera, 0)
	seen := make(map[string]bool)

	for _, feature := range payload.Features {
		props := feature.Properties
		stationID := strings.TrimSpace(props.ID)
		if stationID == "" {
			stationID = strings.TrimSpace(feature.ID)
		}

		stationName := strings.TrimSpace(props.Names["en"])
		if stationName == "" {
			stationName = strings.TrimSpace(props.Names["fi"])
		}
		if stationName == "" {
			stationName = strings.TrimSpace(props.Name)
		}
		if stationName == "" {
			stationName = stationID
		}

		var lat, lon float64
		hasCoords := false
		if len(feature.Geometry.Coordinates) >= 2 {
			lon = feature.Geometry.Coordinates[0]
			lat = feature.Geometry.Coordinates[1]
			hasCoords = lat != 0 || lon != 0
		}

		district := strings.TrimSpace(props.Municipality)
		if district == "" {
			district = strings.TrimSpace(props.Province)
		}

		updated := strings.TrimSpace(props.DataUpdatedTime)
		if updated == "" {
			updated = strings.TrimSpace(payload.DataUpdatedTime)
		}

		stationActive := !strings.EqualFold(props.CollectionStatus, "REMOVED_TEMPORARILY") &&
			!strings.EqualFold(props.CollectionStatus, "REMOVED_PERMANENTLY")

		// 站点带预设视角时展开为独立镜头；无预设数组时保留站点本身（以 stationID+"01" 作为默认主镜头）。
		if len(props.Presets) == 0 {
			if stationID == "" || seen[stationID] {
				continue
			}
			seen[stationID] = true

			presetID := stationID + "01"
			snapshotURL := EndpointFinlandImageBase + presetID + ".jpg"
			tags := map[string]string{
				"station_id": stationID,
			}
			if props.CollectionStatus != "" {
				tags["collection_status"] = props.CollectionStatus
			}

			cameras = append(cameras, Camera{
				ID:          stationID,
				ProviderID:  info.ID,
				Region:      info.Region,
				Provider:    info.Provider,
				Category:    info.Category,
				Name:        stationName,
				District:    district,
				Road:        props.Name,
				Latitude:    lat,
				Longitude:   lon,
				HasCoords:   hasCoords,
				SnapshotURL: snapshotURL,
				Available:   stationActive,
				UpdatedAt:   updated,
				Tags:        tags,
			})
			continue
		}

		for _, preset := range props.Presets {
			presetID := strings.TrimSpace(preset.PresetID)
			if presetID == "" {
				presetID = strings.TrimSpace(preset.ID)
			}
			if presetID == "" || seen[presetID] {
				continue
			}
			seen[presetID] = true

			snapshotURL := strings.TrimSpace(preset.ImageURL)
			if snapshotURL == "" {
				snapshotURL = EndpointFinlandImageBase + presetID + ".jpg"
			}

			available := stationActive
			if preset.InCollection != nil {
				available = available && *preset.InCollection
			}

			name := stationName
			direction := strings.TrimSpace(preset.PresentationName)
			if direction != "" && !strings.Contains(strings.ToLower(name), strings.ToLower(direction)) {
				name = stationName + " — " + direction
			}

			presetUpdated := strings.TrimSpace(preset.MeasuredTime)
			if presetUpdated == "" {
				presetUpdated = updated
			}

			tags := map[string]string{
				"station_id": stationID,
				"preset_id":  presetID,
			}
			if props.CollectionStatus != "" {
				tags["collection_status"] = props.CollectionStatus
			}

			cameras = append(cameras, Camera{
				ID:          presetID,
				ProviderID:  info.ID,
				Region:      info.Region,
				Provider:    info.Provider,
				Category:    info.Category,
				Name:        name,
				District:    district,
				Road:        props.Name,
				Direction:   direction,
				Latitude:    lat,
				Longitude:   lon,
				HasCoords:   hasCoords,
				SnapshotURL: snapshotURL,
				Available:   available,
				UpdatedAt:   presetUpdated,
				Tags:        tags,
			})
		}
	}

	sort.Slice(cameras, func(i, j int) bool {
		return cameras[i].ID < cameras[j].ID
	})

	return cameras, nil
}

// ============================================================================
// 4. UK (London) — TfL JamCams
// ============================================================================

type tflPlace struct {
	ID                   string  `json:"id"`
	CommonName           string  `json:"commonName"`
	PlaceType            string  `json:"placeType"`
	Lat                  float64 `json:"lat"`
	Lon                  float64 `json:"lon"`
	AdditionalProperties []struct {
		Category string `json:"category"`
		Key      string `json:"key"`
		Value    string `json:"value"`
		Modified string `json:"modified"`
	} `json:"additionalProperties"`
}

func fetchUK(ctx context.Context, client *http.Client, info ProviderInfo, opts FetchOptions) ([]Camera, string, []string, error) {
	endpoint := strings.TrimSpace(opts.Endpoint)
	if endpoint == "" {
		endpoint = EndpointUK
	}

	if key := resolveAPIKey(opts.APIKey, "PWNCAMERA_TFL_API_KEY", "TFL_APP_KEY"); key != "" {
		parsed, err := url.Parse(endpoint)
		if err == nil {
			q := parsed.Query()
			if q.Get("app_key") == "" {
				q.Set("app_key", key)
				parsed.RawQuery = q.Encode()
				endpoint = parsed.String()
			}
		}
	}

	body, _, err := httpGet(ctx, client, endpoint, map[string]string{
		"Accept": "application/json",
	})
	if err != nil {
		return nil, "", nil, fmt.Errorf("拉取伦敦 TfL JamCams 失败: %w", err)
	}

	cameras, err := ParseUKJSON(body, info)
	if err != nil {
		return nil, "", nil, err
	}

	return cameras, "json", nil, nil
}

// ParseUKJSON 解析 TfL /Place/Type/JamCam JSON 数组响应。
func ParseUKJSON(data []byte, info ProviderInfo) ([]Camera, error) {
	var places []tflPlace
	if err := json.Unmarshal(data, &places); err != nil {
		return nil, fmt.Errorf("解析伦敦 TfL JamCams JSON 失败: %w", err)
	}

	cameras := make([]Camera, 0, len(places))
	seen := make(map[string]bool)

	for _, place := range places {
		id := strings.TrimSpace(place.ID)
		if id == "" || seen[id] {
			continue
		}
		seen[id] = true

		var (
			imageURL  string
			videoURL  string
			view      string
			updatedAt string
			available = true
			hasAvail  = false
		)

		for _, prop := range place.AdditionalProperties {
			val := strings.TrimSpace(prop.Value)
			switch strings.ToLower(strings.TrimSpace(prop.Key)) {
			case "imageurl":
				imageURL = val
				if prop.Modified != "" && updatedAt == "" {
					updatedAt = prop.Modified
				}
			case "videourl":
				videoURL = val
			case "view":
				view = val
			case "available":
				hasAvail = true
				available = strings.EqualFold(val, "true") || val == "1"
			}
		}

		if !hasAvail {
			available = imageURL != "" || videoURL != ""
		}

		name := strings.TrimSpace(place.CommonName)
		if name == "" {
			name = id
		}

		tags := map[string]string{}
		if place.PlaceType != "" {
			tags["place_type"] = place.PlaceType
		}

		cameras = append(cameras, Camera{
			ID:          id,
			ProviderID:  info.ID,
			Region:      info.Region,
			Provider:    info.Provider,
			Category:    info.Category,
			Name:        name,
			District:    "London",
			Road:        name,
			Direction:   view,
			Latitude:    place.Lat,
			Longitude:   place.Lon,
			HasCoords:   place.Lat != 0 || place.Lon != 0,
			SnapshotURL: imageURL,
			VideoURL:    videoURL,
			Available:   available,
			UpdatedAt:   updatedAt,
			Tags:        tags,
		})
	}

	sort.Slice(cameras, func(i, j int) bool {
		return cameras[i].ID < cameras[j].ID
	})

	return cameras, nil
}

// ============================================================================
// 5. Global (Metadata) — OpenStreetMap Overpass (man_made=surveillance)
// ============================================================================

type overpassResponse struct {
	Version float64 `json:"version"`
	OSM3S   struct {
		TimestampOSMBase string `json:"timestamp_osm_base"`
	} `json:"osm3s"`
	Elements []struct {
		Type   string  `json:"type"`
		ID     int64   `json:"id"`
		Lat    float64 `json:"lat"`
		Lon    float64 `json:"lon"`
		Center *struct {
			Lat float64 `json:"lat"`
			Lon float64 `json:"lon"`
		} `json:"center"`
		Tags map[string]string `json:"tags"`
	} `json:"elements"`
}

// ParseBBox 解析 "south,west,north,east" 地理边界框字符串。
func ParseBBox(spec string) (BBox, error) {
	parts := strings.Split(strings.TrimSpace(spec), ",")
	if len(parts) != 4 {
		return BBox{}, fmt.Errorf("bbox 格式应为 south,west,north,east（如 %s）", DefaultOSMBBox)
	}

	values := make([]float64, 4)
	for i, part := range parts {
		v, err := strconv.ParseFloat(strings.TrimSpace(part), 64)
		if err != nil {
			return BBox{}, fmt.Errorf("bbox 第 %d 个坐标非法 (%q): %w", i+1, part, err)
		}
		values[i] = v
	}

	box := BBox{
		South: values[0],
		West:  values[1],
		North: values[2],
		East:  values[3],
	}
	if err := box.Validate(); err != nil {
		return BBox{}, err
	}

	return box, nil
}

// BuildOverpassQuery 生成针对 man_made=surveillance 的 Overpass QL 查询语句。
func BuildOverpassQuery(opts FetchOptions) (query string, areaLabel string, err error) {
	timeoutSec := 25
	if opts.Timeout > 0 && int(opts.Timeout.Seconds()) < timeoutSec {
		timeoutSec = int(opts.Timeout.Seconds())
		if timeoutSec < 5 {
			timeoutSec = 5
		}
	}

	if opts.HasCenter {
		if opts.Lat < -90 || opts.Lat > 90 || opts.Lon < -180 || opts.Lon > 180 {
			return "", "", fmt.Errorf("中心坐标非法: lat=%.5f, lon=%.5f", opts.Lat, opts.Lon)
		}
		radius := opts.RadiusMeters
		if radius <= 0 {
			radius = DefaultOSMRadiusMeters
		}
		if radius > 25000 {
			return "", "", fmt.Errorf("--radius 不能超过 25000 米（避免 Overpass 公共节点超时）")
		}

		q := fmt.Sprintf(`[out:json][timeout:%d];(node["man_made"="surveillance"](around:%d,%.6f,%.6f);way["man_made"="surveillance"](around:%d,%.6f,%.6f););out center tags;`,
			timeoutSec, radius, opts.Lat, opts.Lon, radius, opts.Lat, opts.Lon)
		label := fmt.Sprintf("around:%dm@%.5f,%.5f", radius, opts.Lat, opts.Lon)
		return q, label, nil
	}

	bboxSpec := strings.TrimSpace(opts.BBox)
	if bboxSpec == "" {
		bboxSpec = DefaultOSMBBox
	}

	box, err := ParseBBox(bboxSpec)
	if err != nil {
		return "", "", err
	}

	q := fmt.Sprintf(`[out:json][timeout:%d];(node["man_made"="surveillance"](%s);way["man_made"="surveillance"](%s););out center tags;`,
		timeoutSec, box.String(), box.String())
	return q, box.String(), nil
}

func fetchOSM(ctx context.Context, client *http.Client, info ProviderInfo, opts FetchOptions) ([]Camera, string, string, []string, error) {
	endpoint := strings.TrimSpace(opts.Endpoint)
	if endpoint == "" {
		endpoint = EndpointOSM
	}

	query, areaLabel, err := BuildOverpassQuery(opts)
	if err != nil {
		return nil, "", "", nil, err
	}

	var warnings []string
	if strings.TrimSpace(opts.BBox) == "" && !opts.HasCenter {
		warnings = append(warnings, fmt.Sprintf("未指定 --bbox 或 --lat/--lon，已使用默认区域 (%s)", areaLabel))
	}

	form := url.Values{}
	form.Set("data", query)

	body, _, err := httpPostForm(ctx, client, endpoint, form, map[string]string{
		"Accept": "application/json",
	})
	if err != nil {
		return nil, "", areaLabel, warnings, fmt.Errorf("查询 OpenStreetMap Overpass 失败: %w", err)
	}

	cameras, err := ParseOverpassJSON(body, info)
	if err != nil {
		return nil, "", areaLabel, warnings, err
	}

	return cameras, "overpass-json", areaLabel, warnings, nil
}

// ParseOverpassJSON 解析 Overpass API 返回的 man_made=surveillance 要素。
func ParseOverpassJSON(data []byte, info ProviderInfo) ([]Camera, error) {
	var payload overpassResponse
	if err := json.Unmarshal(data, &payload); err != nil {
		return nil, fmt.Errorf("解析 Overpass JSON 失败: %w", err)
	}

	cameras := make([]Camera, 0, len(payload.Elements))
	seen := make(map[string]bool)

	for _, elem := range payload.Elements {
		id := fmt.Sprintf("%s/%d", elem.Type, elem.ID)
		if elem.ID == 0 || seen[id] {
			continue
		}
		seen[id] = true

		lat, lon := elem.Lat, elem.Lon
		if lat == 0 && lon == 0 && elem.Center != nil {
			lat = elem.Center.Lat
			lon = elem.Center.Lon
		}
		hasCoords := lat != 0 || lon != 0

		tags := make(map[string]string, len(elem.Tags))
		for k, v := range elem.Tags {
			tags[k] = v
		}

		name := firstNonEmpty(
			tags["name"],
			tags["description"],
			buildOSMSurveillanceLabel(tags),
			id,
		)

		district := firstNonEmpty(tags["addr:city"], tags["addr:suburb"], tags["operator"])
		road := firstNonEmpty(tags["addr:street"], tags["surveillance:zone"])
		direction := firstNonEmpty(tags["camera:direction"], tags["direction"])

		// 绝大多数 OSM 监控点位仅含位置与属性元数据，少数节点附带公开 webcam/image URL。
		snapshotURL := ""
		videoURL := ""
		for _, urlKey := range []string{"contact:webcam", "webcam", "image", "url"} {
			candidate := strings.TrimSpace(tags[urlKey])
			if candidate == "" || validateHTTPURL(candidate) != nil {
				continue
			}
			lower := strings.ToLower(candidate)
			if strings.HasSuffix(lower, ".mp4") || strings.HasSuffix(lower, ".m3u8") {
				if videoURL == "" {
					videoURL = candidate
				}
			} else if strings.HasSuffix(lower, ".jpg") || strings.HasSuffix(lower, ".jpeg") || strings.HasSuffix(lower, ".png") {
				if snapshotURL == "" {
					snapshotURL = candidate
				}
			}
		}

		metadataOnly := snapshotURL == "" && videoURL == ""

		cameras = append(cameras, Camera{
			ID:           id,
			ProviderID:   info.ID,
			Region:       info.Region,
			Provider:     info.Provider,
			Category:     info.Category,
			Name:         name,
			District:     district,
			Road:         road,
			Direction:    direction,
			Latitude:     lat,
			Longitude:    lon,
			HasCoords:    hasCoords,
			SnapshotURL:  snapshotURL,
			VideoURL:     videoURL,
			Available:    true,
			MetadataOnly: metadataOnly,
			UpdatedAt:    strings.TrimSpace(payload.OSM3S.TimestampOSMBase),
			Tags:         tags,
		})
	}

	sort.Slice(cameras, func(i, j int) bool {
		return cameras[i].ID < cameras[j].ID
	})

	return cameras, nil
}

func buildOSMSurveillanceLabel(tags map[string]string) string {
	parts := make([]string, 0, 3)
	if kind := strings.TrimSpace(tags["surveillance:type"]); kind != "" {
		parts = append(parts, kind)
	}
	if camType := strings.TrimSpace(tags["camera:type"]); camType != "" {
		parts = append(parts, camType)
	}
	if zone := strings.TrimSpace(tags["surveillance:zone"]); zone != "" {
		parts = append(parts, zone)
	}
	if len(parts) == 0 {
		if surv := strings.TrimSpace(tags["surveillance"]); surv != "" {
			return "surveillance (" + surv + ")"
		}
		return "surveillance"
	}

	return strings.Join(parts, " · ")
}

func firstField(fields map[string]string, keys ...string) string {
	for _, key := range keys {
		if value := strings.TrimSpace(fields[key]); value != "" {
			return value
		}
	}

	return ""
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if trimmed := strings.TrimSpace(value); trimmed != "" {
			return trimmed
		}
	}

	return ""
}

func parseOptionalFloat(raw string) (float64, bool) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return 0, false
	}
	v, err := strconv.ParseFloat(trimmed, 64)
	if err != nil {
		return 0, false
	}

	return v, true
}
