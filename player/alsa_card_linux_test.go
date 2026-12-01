//go:build linux && cgo

package player

import "testing"

func TestParseALSACardToken(t *testing.T) {
	tests := []struct {
		name      string
		device    string
		wantToken string
		wantOK    bool
	}{
		{name: "numeric hw", device: "hw:2,0", wantToken: "2", wantOK: true},
		{name: "named hw", device: "hw:K6,0", wantToken: "K6", wantOK: true},
		{name: "CARD= form", device: "hw:CARD=PCH,DEV=0", wantToken: "PCH", wantOK: true},
		{name: "plughw CARD= form", device: "plughw:CARD=Generic,DEV=0", wantToken: "Generic", wantOK: true},
		{name: "no comma", device: "hw:2", wantToken: "2", wantOK: true},
		{name: "empty after prefix", device: "hw:", wantToken: "", wantOK: false},
		{name: "default is not hw", device: "default", wantToken: "", wantOK: false},
		{name: "pipewire is not hw", device: "pipewire", wantToken: "", wantOK: false},
		{name: "pulse is not hw", device: "pulse", wantToken: "", wantOK: false},
		{name: "empty string", device: "", wantToken: "", wantOK: false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			gotToken, gotOK := parseALSACardToken(tt.device)
			if gotToken != tt.wantToken || gotOK != tt.wantOK {
				t.Errorf("parseALSACardToken(%q) = (%q, %v), want (%q, %v)",
					tt.device, gotToken, gotOK, tt.wantToken, tt.wantOK)
			}
		})
	}
}
