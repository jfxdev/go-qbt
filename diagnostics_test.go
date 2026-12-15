package qbt

import (
	"encoding/json"
	"net/http"
	"testing"
)

func TestTorrentDiagnosticFields(t *testing.T) {
	var torrent TorrentResponse
	data := []byte(`{"ratio":1.5,"ratio_limit":0,"seeding_time_limit":-2,"inactive_seeding_time_limit":-1,
		"max_ratio":2.5,"max_seeding_time":60,"seeding_time":0,"last_activity":1700000000,"seen_complete":1699999999}`)
	if err := json.Unmarshal(data, &torrent); err != nil {
		t.Fatal(err)
	}
	assertDiagnosticValue(t, torrent.ShareLimits.Ratio, 0)
	assertDiagnosticValue(t, torrent.ShareLimits.SeedingTime, -2)
	assertDiagnosticValue(t, torrent.ShareLimits.InactiveSeedingTime, -1)
	assertDiagnosticValue(t, torrent.SeedingTime, 0)
	assertDiagnosticValue(t, torrent.LastActivity, 1700000000)
	assertDiagnosticValue(t, torrent.LastSeenComplete, 1699999999)
	if torrent.Ratio != 1.5 || torrent.RatioLimit != 0 || torrent.SeedingTimeLimit != -2 ||
		torrent.InactiveSeedingTimeLimit != -1 || torrent.MaxRatio != 2.5 || torrent.MaxSeedingTime != 60 {
		t.Fatalf("legacy fields changed: %+v", torrent)
	}
}

func TestMissingTorrentDiagnosticFields(t *testing.T) {
	for _, data := range []string{
		`{"max_ratio":2.5,"max_seeding_time":60}`,
		`{"ratio_limit":null,"seeding_time_limit":null,"inactive_seeding_time_limit":null,
			"seeding_time":null,"last_activity":null,"seen_complete":null}`,
	} {
		var torrent TorrentResponse
		if err := json.Unmarshal([]byte(data), &torrent); err != nil {
			t.Fatal(err)
		}
		if torrent.ShareLimits != (TorrentShareLimits{}) || torrent.SeedingTime != nil ||
			torrent.LastActivity != nil || torrent.LastSeenComplete != nil {
			t.Fatalf("missing fields became present: %+v", torrent)
		}
	}
}

func TestWorkerDiagnosticFields(t *testing.T) {
	for _, tc := range []struct {
		name, prefs, mainData string
	}{
		{"reported", `{"listen_port":0,"max_ratio_enabled":false,"max_ratio":1.5,
			"max_seeding_time_enabled":true,"max_seeding_time":0,
			"max_inactive_seeding_time_enabled":true,"max_inactive_seeding_time":10}`,
			`{"server_state":{"connection_status":"firewalled","dht_nodes":0}}`},
		{"missing", `{}`, `{"server_state":{}}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			recorder := newAPITestRecorder(t)
			recorder.responses["/api/v2/app/preferences"] = endpointResponse{body: tc.prefs}
			recorder.responses["/api/v2/sync/maindata"] = endpointResponse{body: tc.mainData}
			client := newTestClient(t, recorder.handler())

			settings, err := client.GetDiagnosticSettings()
			if err != nil {
				t.Fatal(err)
			}
			mainData, err := client.GetMainData()
			if err != nil {
				t.Fatal(err)
			}
			if tc.name == "missing" {
				if *settings != (DiagnosticSettings{}) || mainData.ServerState.DHTNodes != nil {
					t.Fatalf("missing fields became present: %+v, %+v", settings, mainData.ServerState)
				}
				return
			}
			assertDiagnosticValue(t, settings.ListenPort, 0)
			assertDiagnosticValue(t, settings.MaxRatioEnabled, false)
			assertDiagnosticValue(t, settings.MaxRatio, 1.5)
			assertDiagnosticValue(t, settings.MaxSeedingTimeEnabled, true)
			assertDiagnosticValue(t, settings.MaxSeedingTime, 0)
			assertDiagnosticValue(t, settings.MaxInactiveSeedingTimeEnabled, true)
			assertDiagnosticValue(t, settings.MaxInactiveSeedingTime, 10)
			assertDiagnosticValue(t, mainData.ServerState.DHTNodes, 0)
			if mainData.ServerState.ConnectionStatus != "firewalled" {
				t.Fatalf("unexpected connection status: %q", mainData.ServerState.ConnectionStatus)
			}
			recorder.assertCalls(t, []expectedCall{
				{Path: "/api/v2/app/version", Method: http.MethodGet},
				{Path: "/api/v2/auth/login", Method: http.MethodPost},
				{Path: "/api/v2/app/preferences", Method: http.MethodGet},
				{Path: "/api/v2/sync/maindata", Method: http.MethodGet},
			})
		})
	}
}

func assertDiagnosticValue[T comparable](t *testing.T, got *T, want T) {
	t.Helper()
	if got == nil {
		t.Fatalf("missing value, want %v", want)
	}
	if *got != want {
		t.Fatalf("got %v, want %v", *got, want)
	}
}
