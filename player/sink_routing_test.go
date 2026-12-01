package player

import "testing"

func TestResumeSpeakerUsesInjectedSink(t *testing.T) {
	f := newFakeSink(44100)
	p := &Player{sink: f, suspended: true}
	p.resumeSpeaker(true)
	if f.dropped != 1 {
		t.Fatalf("Drop reached the injected sink %d times, want 1", f.dropped)
	}
	if p.suspended {
		t.Fatal("player still suspended after resumeSpeaker")
	}
}

func TestSuspendSpeakerUsesInjectedSink(t *testing.T) {
	f := newFakeSink(44100)
	p := &Player{sink: f}
	p.suspendSpeaker(false)
	if !p.suspended {
		t.Fatal("player not marked suspended")
	}
}

func TestPlayerLockGuardsInjectedSink(t *testing.T) {
	f := newFakeSink(44100)
	p := &Player{sink: f}
	p.out().Lock()
	if !f.locked {
		t.Fatal("Lock did not reach the injected sink")
	}
	p.out().Unlock()
	if f.locked {
		t.Fatal("Unlock did not reach the injected sink")
	}
}

func TestPlayerWithoutSinkFallsBackToSpeaker(t *testing.T) {
	p := &Player{}
	if _, ok := p.out().(*beepSink); !ok {
		t.Fatalf("a player without a sink must use the beep sink, got %T", p.out())
	}
}
