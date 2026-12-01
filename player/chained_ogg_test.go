package player

import (
	"os"
	"testing"

	"github.com/gopxl/beep/v2"
)

// chained_48k_44k.ogg is two one-second sine links, 48000 Hz then 44100 Hz,
// made with: ffmpeg -f lavfi -i sine=duration=1:sample_rate=R -c:a libvorbis
// and concatenated. A chained Ogg stream is exactly that concatenation.
const chainedFixture = "testdata/chained_48k_44k.ogg"

// drainFrames reads s to the end and returns how many frames it produced.
func drainFrames(s beep.Streamer) int {
	buf := make([][2]float64, 4096)
	total := 0
	for {
		n, ok := s.Stream(buf)
		total += n
		if !ok || n == 0 {
			return total
		}
	}
}

func openChainedFixture(t *testing.T, target beep.SampleRate) (*chainedOggStreamer, beep.Format) {
	t.Helper()
	f, err := os.Open(chainedFixture)
	if err != nil {
		t.Fatal(err)
	}
	cs, format, err := newChainedOggStreamer(f, target, 1, nil)
	if err != nil {
		f.Close()
		t.Fatal(err)
	}
	t.Cleanup(func() { f.Close() })
	return cs, format
}

func TestChainedOggZeroTargetKeepsFirstLinkRate(t *testing.T) {
	cs, format := openChainedFixture(t, 0)
	if format.SampleRate != 48000 {
		t.Fatalf("format rate = %d, want the first link's 48000", format.SampleRate)
	}
	// Two one-second links, both delivered at 48 kHz: the 44.1 kHz link is
	// resampled up to the first link's rate, so it keeps its duration.
	got := drainFrames(cs)
	if got < 94000 || got > 98000 {
		t.Fatalf("delivered %d frames, want about 96000 (2 s at 48 kHz)", got)
	}
}

func TestChainedOggFixedTargetResamplesEveryLink(t *testing.T) {
	cs, _ := openChainedFixture(t, 44100)
	got := drainFrames(cs)
	if got < 86000 || got > 90500 {
		t.Fatalf("delivered %d frames, want about 88200 (2 s at 44.1 kHz)", got)
	}
}

func TestChainedOggTargetFollowsBitPerfectMode(t *testing.T) {
	p := &Player{sr: 44100}
	if got := p.chainedOggTarget(); got != 44100 {
		t.Fatalf("normal mode target = %d, want the device rate 44100", got)
	}
	p.bitperfect = true
	if got := p.chainedOggTarget(); got != 0 {
		t.Fatalf("bit-perfect target = %d, want 0 (the first link's own rate)", got)
	}
}
