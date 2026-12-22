package main

import (
	"bytes"
	"context"
	"strings"
	"testing"

	fyneTest "fyne.io/fyne/v2/test"

	"github.com/ctkqiang/pwncamera/internal/network/pubcam"
)

func TestFeedsProviderLabelRoundTrip(t *testing.T) {
	labels := feedProviderLabels()
	if len(labels) != 5 {
		t.Fatalf("expected 5 feed provider labels, got %d", len(labels))
	}

	for _, p := range pubcam.Providers() {
		label := feedLabelForProviderID(p.ID)
		if got := feedProviderIDFromLabel(label); got != p.ID {
			t.Errorf("round-trip %q -> %q -> %q", p.ID, label, got)
		}
	}
}

func TestFeedsPageBuildsInBothLanguagesAndFilters(t *testing.T) {
	t.Setenv("PWNCAMERA_HOME", t.TempDir())

	fyneApp := fyneTest.NewApp()
	defer fyneApp.Quit()

	state := newAppState(fyneApp)
	info, _ := pubcam.LookupProvider(pubcam.ProviderUK)
	state.feeds.providerID = pubcam.ProviderUK
	state.feeds.results[pubcam.ProviderUK] = &pubcam.FetchResult{
		Provider:   info,
		TotalCount: 2,
		Cameras: []pubcam.Camera{
			{ID: "UK-1", ProviderID: "uk", Region: info.Region, Provider: info.Provider, Category: info.Category, Name: "Tower Bridge", SnapshotURL: "https://example.org/1.jpg", VideoURL: "https://example.org/1.mp4", Available: true},
			{ID: "UK-2", ProviderID: "uk", Region: info.Region, Provider: info.Provider, Category: info.Category, Name: "Wembley", SnapshotURL: "https://example.org/2.jpg", Available: true},
		},
	}

	for _, language := range []string{langEnglish, langChinese} {
		state.language = language
		page := state.buildFeedsPage()
		if page == nil || state.feeds.view == nil {
			t.Fatalf("%s: buildFeedsPage failed", language)
		}
		if state.feeds.view.totalValue.Text != "2" || state.feeds.view.shownValue.Text != "2" {
			t.Errorf("%s: stats total=%q shown=%q, want 2/2", language, state.feeds.view.totalValue.Text, state.feeds.view.shownValue.Text)
		}
		if state.feeds.view.empty.Visible() {
			t.Errorf("%s: list should be visible when results exist", language)
		}
	}

	// Filtering reduces shown count without losing total count
	state.feeds.query = "Tower"
	state.feeds.view.refreshStatsAndRows()
	if state.feeds.view.shownValue.Text != "1" || state.feeds.view.totalValue.Text != "2" {
		t.Errorf("filtered stats total=%q shown=%q, want 2/1", state.feeds.view.totalValue.Text, state.feeds.view.shownValue.Text)
	}
}

func TestMobileTerminalFeedsAndTUIGuards(t *testing.T) {
	t.Setenv("PWNCAMERA_HOME", t.TempDir())

	state := &appState{
		language:       langEnglish,
		terminalBuffer: newTerminalBuffer(100),
	}

	run := func(cmd string) (string, terminalExecResult) {
		var out bytes.Buffer
		res := runTerminalCommand(context.Background(), state, cmd, &out)
		return out.String(), res
	}

	out, res := run("feeds sources")
	if res.err != nil || !strings.Contains(out, "Data.gov.sg") || !strings.Contains(out, "Overpass") {
		t.Fatalf("feeds sources failed in mobile terminal: err=%v out=%q", res.err, out)
	}

	for _, guarded := range []string{"tui", "feeds tui"} {
		out, res = run(guarded)
		if res.err != nil || !strings.Contains(out, "[!]") {
			t.Errorf("%q should print friendly guard message: err=%v out=%q", guarded, res.err, out)
		}
	}
}
