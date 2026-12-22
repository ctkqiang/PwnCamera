package tests

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"image"
	"image/color"
	"image/jpeg"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ctkqiang/pwncamera/internal/functions"
	"github.com/ctkqiang/pwncamera/internal/network/pubcam"
	"github.com/ctkqiang/pwncamera/internal/tui"
	"github.com/ctkqiang/pwncamera/internal/utilities"
)

func makeTestJPEG(t *testing.T, w int, h int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.Set(x, y, color.RGBA{
				R: uint8((x * 255) / w),
				G: uint8((y * 255) / h),
				B: 128,
				A: 255,
			})
		}
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: 85}); err != nil {
		t.Fatalf("jpeg.Encode failed: %v", err)
	}
	return buf.Bytes()
}

func TestPubcamRegistryCoversAllFiveProviders(t *testing.T) {
	providers := pubcam.Providers()
	if len(providers) != 5 {
		t.Fatalf("expected 5 providers, got %d", len(providers))
	}

	aliases := map[string]string{
		"sg":          pubcam.ProviderSingapore,
		"singapore":   pubcam.ProviderSingapore,
		"lta":         pubcam.ProviderSingapore,
		"hk":          pubcam.ProviderHongKong,
		"hongkong":    pubcam.ProviderHongKong,
		"fi":          pubcam.ProviderFinland,
		"digitraffic": pubcam.ProviderFinland,
		"uk":          pubcam.ProviderUK,
		"london":      pubcam.ProviderUK,
		"tfl":         pubcam.ProviderUK,
		"osm":         pubcam.ProviderOSM,
		"overpass":    pubcam.ProviderOSM,
		"global":      pubcam.ProviderOSM,
	}

	for alias, want := range aliases {
		info, ok := pubcam.LookupProvider(alias)
		if !ok || info.ID != want {
			t.Errorf("LookupProvider(%q) = (%q, %v), want %q", alias, info.ID, ok, want)
		}
	}

	if _, ok := pubcam.LookupProvider("nonexistent"); ok {
		t.Error("LookupProvider(nonexistent) should return false")
	}
}

func TestPubcamFetchSingaporeAndHeader(t *testing.T) {
	var gotAPIKey string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAPIKey = r.Header.Get("x-api-key")
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{
			"api_info": {"status": "healthy"},
			"items": [{
				"timestamp": "2026-12-22T11:00:00+08:00",
				"cameras": [
					{
						"timestamp": "2026-12-22T11:00:00+08:00",
						"image": "https://images.data.gov.sg/api/traffic-images/2026/12/cam1001.jpg",
						"location": {"latitude": 1.29531, "longitude": 103.87114},
						"camera_id": "1001",
						"image_metadata": {"height": 240, "width": 320, "md5": "abc123"}
					},
					{
						"timestamp": "2026-12-22T11:00:00+08:00",
						"image": "https://images.data.gov.sg/api/traffic-images/2026/12/cam1502.jpg",
						"location": {"latitude": 1.27414, "longitude": 103.85131},
						"camera_id": "1502",
						"image_metadata": {"height": 480, "width": 640, "md5": "def456"}
					}
				]
			}]
		}`))
	}))
	defer srv.Close()

	res, err := pubcam.Fetch(context.Background(), pubcam.FetchOptions{
		Provider: "sg",
		APIKey:   "test-sg-key",
		Endpoint: srv.URL,
	})
	if err != nil {
		t.Fatalf("Fetch sg failed: %v", err)
	}
	if gotAPIKey != "test-sg-key" {
		t.Errorf("x-api-key header = %q, want test-sg-key", gotAPIKey)
	}
	if res.TotalCount != 2 || len(res.Cameras) != 2 {
		t.Fatalf("got %d/%d cameras, want 2/2", len(res.Cameras), res.TotalCount)
	}
	if res.Cameras[0].ID != "1001" || res.Cameras[0].Width != 320 || !res.Cameras[0].HasCoords {
		t.Errorf("unexpected first SG camera: %+v", res.Cameras[0])
	}
}

func TestPubcamHongKongXMLAndCSV(t *testing.T) {
	info, _ := pubcam.LookupProvider("hk")

	xmlData := []byte(`<?xml version="1.0" encoding="UTF-8"?>
<image-list>
  <image>
    <key>BC101F</key>
    <region>Kowloon</region>
    <description>Clear Water Bay Road near Pik Uk</description>
    <latitude>22.3361</latitude>
    <longitude>114.2345</longitude>
    <url>https://tdcctv.data.one.gov.hk/BC101F.JPG</url>
  </image>
</image-list>`)

	cams, err := pubcam.ParseHongKongXML(xmlData, info)
	if err != nil {
		t.Fatalf("ParseHongKongXML failed: %v", err)
	}
	if len(cams) != 1 || cams[0].ID != "BC101F" || cams[0].SnapshotURL != "https://tdcctv.data.one.gov.hk/BC101F.JPG" {
		t.Fatalf("unexpected HK XML camera: %+v", cams)
	}

	csvData := []byte("\xef\xbb\xbfkey_,region,district,description,latitude,longitude\nH429F,Hong Kong Island,Central & Western,Connaught Road Central,22.2855,114.1588\n")
	csvCams, err := pubcam.ParseHongKongCSV(csvData, info)
	if err != nil {
		t.Fatalf("ParseHongKongCSV failed: %v", err)
	}
	if len(csvCams) != 1 || csvCams[0].ID != "H429F" || csvCams[0].SnapshotURL != "https://tdcctv.data.one.gov.hk/H429F.JPG" {
		t.Fatalf("unexpected HK CSV camera: %+v", csvCams)
	}

	if got := pubcam.HongKongSnapshotURL("bc101f.jpg"); got != "https://tdcctv.data.one.gov.hk/BC101F.JPG" {
		t.Errorf("HongKongSnapshotURL = %q", got)
	}
}

func TestPubcamFinlandDigitrafficGzipAndPresets(t *testing.T) {
	var gotDigitrafficUser string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotDigitrafficUser = r.Header.Get("Digitraffic-User")
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Content-Encoding", "gzip")
		gz := gzip.NewWriter(w)
		_, _ = gz.Write([]byte(`{
			"dataUpdatedTime": "2026-12-22T10:00:00Z",
			"features": [{
				"id": "C01502",
				"geometry": {"type": "Point", "coordinates": [24.9384, 60.1699, 15.0]},
				"properties": {
					"id": "C01502",
					"name": "vt1_Helsinki",
					"names": {"en": "Highway 1 Helsinki", "fi": "Vt 1 Helsinki"},
					"municipality": "Helsinki",
					"collectionStatus": "GATHERING",
					"presets": [
						{"id": "C0150201", "presentationName": "Towards Turku", "inCollection": true},
						{"id": "C0150202", "presentationName": "Road surface", "imageUrl": "https://weathercam.digitraffic.fi/C0150202.jpg", "inCollection": false}
					]
				}
			}]
		}`))
		_ = gz.Close()
	}))
	defer srv.Close()

	res, err := pubcam.Fetch(context.Background(), pubcam.FetchOptions{
		Provider: "fi",
		Endpoint: srv.URL,
	})
	if err != nil {
		t.Fatalf("Fetch fi failed: %v", err)
	}
	if !strings.Contains(gotDigitrafficUser, "PwnCamera") {
		t.Errorf("Digitraffic-User header missing PwnCamera: %q", gotDigitrafficUser)
	}
	if len(res.Cameras) != 2 {
		t.Fatalf("expected 2 expanded presets, got %d", len(res.Cameras))
	}
	if res.Cameras[0].SnapshotURL != "https://weathercam.digitraffic.fi/C0150201.jpg" || !res.Cameras[0].Available {
		t.Errorf("unexpected preset 0: %+v", res.Cameras[0])
	}
	if res.Cameras[1].Available {
		t.Errorf("preset 1 should be unavailable (inCollection=false): %+v", res.Cameras[1])
	}
}

func TestPubcamUKTfLJamCams(t *testing.T) {
	var gotAppKey string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAppKey = r.URL.Query().Get("app_key")
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`[
			{
				"id": "JamCams_00001.08003",
				"commonName": "A406 North Circular / Brent Cross",
				"placeType": "JamCam",
				"lat": 51.5724,
				"lon": -0.2145,
				"additionalProperties": [
					{"key": "available", "value": "true"},
					{"key": "imageUrl", "value": "https://s3-eu-west-1.amazonaws.com/jamcams.tfl.gov.uk/00001.08003.jpg", "modified": "2026-12-22T10:15:00Z"},
					{"key": "videoUrl", "value": "https://s3-eu-west-1.amazonaws.com/jamcams.tfl.gov.uk/00001.08003.mp4"},
					{"key": "view", "value": "SOUTH - towards Wembley"}
				]
			},
			{
				"id": "JamCams_00002.00107",
				"commonName": "Offline Cam",
				"placeType": "JamCam",
				"lat": 51.501,
				"lon": -0.141,
				"additionalProperties": [
					{"key": "available", "value": "false"},
					{"key": "imageUrl", "value": "https://s3-eu-west-1.amazonaws.com/jamcams.tfl.gov.uk/00002.00107.jpg"}
				]
			}
		]`))
	}))
	defer srv.Close()

	res, err := pubcam.Fetch(context.Background(), pubcam.FetchOptions{
		Provider:     "uk",
		APIKey:       "tfl-secret",
		HasVideoOnly: true,
		Endpoint:     srv.URL,
	})
	if err != nil {
		t.Fatalf("Fetch uk failed: %v", err)
	}
	if gotAppKey != "tfl-secret" {
		t.Errorf("app_key query = %q, want tfl-secret", gotAppKey)
	}
	if res.TotalCount != 2 || len(res.Cameras) != 1 {
		t.Fatalf("expected 1 video camera out of 2 total, got %d/%d", len(res.Cameras), res.TotalCount)
	}
	if res.Cameras[0].MediaSummary() != "JPEG+MP4" || res.Cameras[0].Direction != "SOUTH - towards Wembley" {
		t.Errorf("unexpected UK camera: %+v", res.Cameras[0])
	}
}

func TestPubcamOSMOverpassAndGeoJSON(t *testing.T) {
	var receivedQuery string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		receivedQuery = r.FormValue("data")
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{
			"version": 0.6,
			"osm3s": {"timestamp_osm_base": "2026-12-22T09:00:00Z"},
			"elements": [
				{
					"type": "node",
					"id": 123456,
					"lat": 51.5074,
					"lon": -0.1278,
					"tags": {
						"man_made": "surveillance",
						"surveillance:type": "camera",
						"camera:type": "dome",
						"surveillance:zone": "town",
						"operator": "City Council"
					}
				},
				{
					"type": "way",
					"id": 789012,
					"center": {"lat": 51.5101, "lon": -0.1302},
					"tags": {
						"man_made": "surveillance",
						"name": "Square Webcam",
						"contact:webcam": "https://example.org/cam.jpg"
					}
				}
			]
		}`))
	}))
	defer srv.Close()

	res, err := pubcam.Fetch(context.Background(), pubcam.FetchOptions{
		Provider: "osm",
		BBox:     "51.500,-0.140,51.515,-0.120",
		Endpoint: srv.URL,
	})
	if err != nil {
		t.Fatalf("Fetch osm failed: %v", err)
	}
	if !strings.Contains(receivedQuery, `"man_made"="surveillance"`) {
		t.Errorf("overpass query missing surveillance selector: %s", receivedQuery)
	}
	if len(res.Cameras) != 2 {
		t.Fatalf("expected 2 OSM elements, got %d", len(res.Cameras))
	}
	if !res.Cameras[0].MetadataOnly {
		t.Errorf("node/123456 should be MetadataOnly: %+v", res.Cameras[0])
	}
	if res.Cameras[1].MetadataOnly || res.Cameras[1].SnapshotURL != "https://example.org/cam.jpg" {
		t.Errorf("way/789012 should extract contact:webcam snapshot URL: %+v", res.Cameras[1])
	}

	geo := pubcam.ToGeoJSON(res)
	if geo.Type != "FeatureCollection" || len(geo.Features) != 2 {
		t.Fatalf("invalid GeoJSON collection: %+v", geo)
	}
	// RFC 7946: coordinates are [lon, lat]
	if geo.Features[0].Geometry.Coordinates[0] != -0.1278 || geo.Features[0].Geometry.Coordinates[1] != 51.5074 {
		t.Errorf("GeoJSON coordinate order wrong: %+v", geo.Features[0].Geometry.Coordinates)
	}
}

func TestPubcamDownloadSnapshotAndCLIFeeds(t *testing.T) {
	t.Setenv("PWNCAMERA_HOME", t.TempDir())
	jpegBytes := makeTestJPEG(t, 64, 48)

	var srvURL string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/feed":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"items":[{"timestamp":"2026-12-22T12:00:00Z","cameras":[{"camera_id":"9001","image":"` + srvURL + `/snap.jpg","location":{"latitude":1.3,"longitude":103.8}}]}]}`))
		case "/snap.jpg":
			w.Header().Set("Content-Type", "image/jpeg")
			_, _ = w.Write(jpegBytes)
		default:
			http.NotFound(w, r)
		}
	}))
	srvURL = srv.URL
	defer srv.Close()

	// CLI: feeds sources --json
	out, err := utilities.CaptureOutput(func() error {
		return functions.Feeds([]string{"sources", "--json"})
	})
	if err != nil {
		t.Fatalf("feeds sources --json failed: %v", err)
	}
	var catalog []pubcam.ProviderInfo
	if err := json.Unmarshal([]byte(out), &catalog); err != nil || len(catalog) != 5 {
		t.Fatalf("unexpected feeds sources JSON: len=%d err=%v", len(catalog), err)
	}

	// CLI: feeds list sg --endpoint ... --geojson
	geoOut, err := utilities.CaptureOutput(func() error {
		return functions.Feeds([]string{"list", "sg", "--endpoint", srv.URL + "/feed", "--geojson"})
	})
	if err != nil || !strings.Contains(geoOut, `"FeatureCollection"`) || !strings.Contains(geoOut, `"9001"`) {
		t.Fatalf("feeds list --geojson failed: err=%v out=%s", err, geoOut)
	}

	// CLI: feeds grab sg 9001 --out <file>
	snapPath := filepath.Join(t.TempDir(), "sg-9001.jpg")
	_, err = utilities.CaptureOutput(func() error {
		return functions.Feeds([]string{"grab", "sg", "9001", "--endpoint", srv.URL + "/feed", "--out", snapPath})
	})
	if err != nil {
		t.Fatalf("feeds grab failed: %v", err)
	}
	saved, err := os.ReadFile(snapPath)
	if err != nil || !bytes.Equal(saved, jpegBytes) {
		t.Fatalf("saved snapshot mismatch: err=%v bytes=%d", err, len(saved))
	}
}

func TestTUIModelNavigationFilteringAndPreview(t *testing.T) {
	m := tui.NewModel(tui.Options{InitialProvider: "uk"})
	if m.CurrentProvider().ID != pubcam.ProviderUK {
		t.Fatalf("initial provider = %q, want uk", m.CurrentProvider().ID)
	}

	ukInfo, _ := pubcam.LookupProvider("uk")
	m.ApplyFetchResult("uk", &pubcam.FetchResult{
		Provider:   ukInfo,
		TotalCount: 2,
		Cameras: []pubcam.Camera{
			{ID: "CAM-A", ProviderID: "uk", Region: "UK (London)", Provider: "TfL JamCams", Category: "Traffic", Name: "Tower Bridge", SnapshotURL: "https://example.org/a.jpg", VideoURL: "https://example.org/a.mp4", Available: true, HasCoords: true, Latitude: 51.5055, Longitude: -0.0754},
			{ID: "CAM-B", ProviderID: "uk", Region: "UK (London)", Provider: "TfL JamCams", Category: "Traffic", Name: "Wembley Way", SnapshotURL: "https://example.org/b.jpg", Available: true},
		},
	}, nil)

	// Cursor movement
	m.HandleKey(tui.Key{Type: tui.KeyRune, Rune: 'j'})
	cam, ok := m.SelectedCamera()
	if !ok || cam.ID != "CAM-B" {
		t.Fatalf("after j, selected = %+v, want CAM-B", cam)
	}

	// Filter via '/'
	m.HandleKey(tui.Key{Type: tui.KeyRune, Rune: '/'})
	for _, r := range "Tower" {
		m.HandleKey(tui.Key{Type: tui.KeyRune, Rune: r})
	}
	m.HandleKey(tui.Key{Type: tui.KeyEnter})
	if len(m.VisibleCameras()) != 1 || m.VisibleCameras()[0].ID != "CAM-A" {
		t.Fatalf("expected 1 filtered camera CAM-A, got %+v", m.VisibleCameras())
	}

	// Preview rendering (both ANSI color & ASCII grayscale)
	jpegBytes := makeTestJPEG(t, 40, 30)
	colorLines, iw, ih, err := tui.RenderImagePreview(jpegBytes, 24, 10, true)
	if err != nil || iw != 40 || ih != 30 || len(colorLines) == 0 || !strings.Contains(colorLines[0], "▀") {
		t.Fatalf("color preview failed: err=%v dims=%dx%d lines=%d", err, iw, ih, len(colorLines))
	}
	asciiLines, _, _, err := tui.RenderImagePreview(jpegBytes, 24, 10, false)
	if err != nil || len(asciiLines) == 0 || strings.Contains(asciiLines[0], "\x1b[") {
		t.Fatalf("ascii preview failed: err=%v lines=%v", err, asciiLines)
	}
	m.ApplyPreview("CAM-A", asciiLines, iw, ih, nil)

	// Wide and compact render should not panic and should include provider & camera
	wideFrame := m.Render(110, 32, false)
	if !strings.Contains(wideFrame, "Tower Bridge") || !strings.Contains(wideFrame, "40x30") {
		t.Errorf("wide TUI render missing expected content:\n%s", wideFrame)
	}
	narrowFrame := m.Render(52, 20, false)
	if !strings.Contains(narrowFrame, "CAM-A") {
		t.Errorf("narrow TUI render missing camera:\n%s", narrowFrame)
	}

	// Switch to OSM (key '5') and cycle preset ('n')
	act := m.HandleKey(tui.Key{Type: tui.KeyRune, Rune: '5'})
	if act.Type != tui.ActionFetch || act.ProviderID != pubcam.ProviderOSM {
		t.Fatalf("key 5 action = %+v, want ActionFetch osm", act)
	}
	act = m.HandleKey(tui.Key{Type: tui.KeyRune, Rune: 'n'})
	if act.Type != tui.ActionFetch || act.ProviderID != pubcam.ProviderOSM {
		t.Fatalf("key n on osm action = %+v, want ActionFetch osm", act)
	}

	// ParseKeyBytes coverage
	if got := tui.ParseKeyBytes([]byte{0x1b, '[', 'A'}); got.Type != tui.KeyUp {
		t.Errorf("ESC [ A = %+v, want KeyUp", got)
	}
	if got := tui.ParseKeyBytes([]byte{0x1b, '[', 'Z'}); got.Type != tui.KeyShiftTab {
		t.Errorf("ESC [ Z = %+v, want KeyShiftTab", got)
	}
	if got := tui.ParseKeyBytes([]byte{0x03}); got.Type != tui.KeyCtrlC {
		t.Errorf("0x03 = %+v, want KeyCtrlC", got)
	}
}
