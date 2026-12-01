package player

import (
	"errors"
	"testing"
)

func newFailureTestPlayer(f *fakeSink) *Player {
	p := &Player{sink: f, gapless: &gaplessStreamer{}}
	p.playing.Store(true)
	return p
}

func TestSinkFailureStopsPlaybackAndReports(t *testing.T) {
	f := newFakeSink(44100)
	p := newFailureTestPlayer(f)
	cause := errors.New("write: no such device")
	f.setErr(cause)

	p.pollSinkHealth() // the call the sink's failure notification makes

	if p.IsPlaying() {
		t.Fatal("the player still reports playing after a fatal output error")
	}
	if got := p.OutputError(); !errors.Is(got, cause) {
		t.Fatalf("OutputError() = %v, want it to wrap %v", got, cause)
	}
}

func TestHealthySinkIsLeftAlone(t *testing.T) {
	f := newFakeSink(44100)
	p := newFailureTestPlayer(f)
	p.pollSinkHealth()
	if !p.IsPlaying() {
		t.Fatal("a healthy sink must not stop playback")
	}
	if p.OutputError() != nil {
		t.Fatalf("OutputError() = %v on a healthy sink", p.OutputError())
	}
}

func TestSinkFailureIsReportedOnce(t *testing.T) {
	f := newFakeSink(44100)
	p := newFailureTestPlayer(f)
	first := errors.New("write: no such device")
	f.setErr(first)
	p.pollSinkHealth()
	f.setErr(errors.New("a later, different error"))
	p.pollSinkHealth()
	if got := p.OutputError(); !errors.Is(got, first) {
		t.Fatalf("OutputError() = %v, want the first failure to stick", got)
	}
}

func TestPlayerRegistersForSinkFailures(t *testing.T) {
	f := newFakeSink(44100)
	p := newFailureTestPlayer(f)
	p.watchSinkFailures()
	if f.failHandler == nil {
		t.Fatal("the player did not register a failure handler with a sink that supports one")
	}
	f.setErr(errors.New("write: no such device"))
	f.failHandler()
	if p.IsPlaying() {
		t.Fatal("the sink's failure notification did not stop playback")
	}
}
