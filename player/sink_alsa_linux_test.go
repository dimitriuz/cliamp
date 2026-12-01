//go:build linux && cgo

package player

import (
	"os"
	"sync"
	"testing"
	"time"

	"github.com/gopxl/beep/v2/generators"
)

func TestIsVirtualALSADevice(t *testing.T) {
	tests := []struct {
		device string
		want   bool
	}{
		{"default", true},
		{"pipewire", true},
		{"pulse", true},
		{"sysdefault:CARD=PCH", true},
		{"hw:0,0", false},
		{"hw:CARD=PCH,DEV=0", false},
		{"plughw:0,0", false},
	}
	for _, tt := range tests {
		if got := isVirtualALSADevice(tt.device); got != tt.want {
			t.Errorf("isVirtualALSADevice(%q) = %v, want %v", tt.device, got, tt.want)
		}
	}
}

func TestIsRawHardwareDevice(t *testing.T) {
	tests := []struct {
		device string
		want   bool
	}{
		{"hw:0,0", true},
		{"hw:CARD=PCH,DEV=0", true},
		{"plughw:0,0", false},
		{"plughw:CARD=PCH,DEV=0", false},
		{"default", false},
		{"pipewire", false},
		{"pulse", false},
		{"sysdefault:CARD=PCH", false},
	}
	for _, tt := range tests {
		if got := isRawHardwareDevice(tt.device); got != tt.want {
			t.Errorf("isRawHardwareDevice(%q) = %v, want %v", tt.device, got, tt.want)
		}
	}
}

func TestAlsaSinkDropIsConsumedOnce(t *testing.T) {
	s := &alsaSink{}
	s.stateCond = sync.NewCond(&s.stateMu)
	if s.takeDrop() {
		t.Fatal("takeDrop reported a drop that was never requested")
	}
	s.Drop()
	if !s.takeDrop() {
		t.Fatal("Drop was not seen by the writer")
	}
	if s.takeDrop() {
		t.Fatal("one Drop must discard the queue once, not twice")
	}
}

// TestAlsaSinkReopenWhileWriterBlocked needs a real ALSA device. Set
// CLIAMP_TEST_ALSA_DEVICE, for example to hw:CARD=Loopback,DEV=0. After a
// short play the writer is parked inside snd_pcm_writei on a full buffer, and
// a retune must still return promptly instead of waiting for it.
func TestAlsaSinkReopenWhileWriterBlocked(t *testing.T) {
	device := os.Getenv("CLIAMP_TEST_ALSA_DEVICE")
	if device == "" {
		t.Skip("set CLIAMP_TEST_ALSA_DEVICE (for example hw:CARD=Loopback,DEV=0) to run against hardware")
	}
	sk, err := newBitPerfectSink(device, 44100, 250, channelLayout{})
	if err != nil {
		t.Fatalf("open %s: %v", device, err)
	}
	defer sk.Close()
	sk.Play(generators.Silence(-1))
	if err := sk.Resume(); err != nil {
		t.Fatal(err)
	}
	time.Sleep(400 * time.Millisecond)

	type result struct {
		rate int
		err  error
	}
	done := make(chan result, 1)
	go func() {
		rate, err := sk.SetSampleRate(48000)
		done <- result{rate, err}
	}()
	select {
	case r := <-done:
		if r.err != nil || r.rate != 48000 {
			t.Fatalf("SetSampleRate(48000) = %d, %v", r.rate, r.err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("SetSampleRate did not return within 2s: the reopen is waiting on a blocked writer")
	}
}
