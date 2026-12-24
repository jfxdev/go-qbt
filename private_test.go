package qbt

import (
	"encoding/json"
	"testing"
)

func TestTorrentResponseIsPrivateTorrent(t *testing.T) {
	tests := []struct {
		name        string
		payload     string
		wantPrivate bool
		wantKnown   bool
	}{
		{"private true", `{"hash":"a","private":true}`, true, true},
		{"private false", `{"hash":"a","private":false}`, false, true},
		{"isPrivate true", `{"hash":"a","isPrivate":true}`, true, true},
		{"private wins over isPrivate", `{"hash":"a","private":false,"isPrivate":true}`, false, true},
		{"absent", `{"hash":"a"}`, false, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var torrent TorrentResponse
			if err := json.Unmarshal([]byte(tt.payload), &torrent); err != nil {
				t.Fatal(err)
			}
			private, known := torrent.IsPrivateTorrent()
			if private != tt.wantPrivate || known != tt.wantKnown {
				t.Fatalf("IsPrivateTorrent() = (%v, %v), want (%v, %v)", private, known, tt.wantPrivate, tt.wantKnown)
			}
		})
	}
}
