package player

import (
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/gopxl/beep/v2"
)

// recordingDecoder is a stream that notes when the player interrupts it, so a
// test can check the order against the sink's retune.
type recordingDecoder struct {
	beep.StreamSeekCloser
	events *eventLog
}

func (r recordingDecoder) interrupt() { r.events.add("interrupt") }

func startedPlayer(t *testing.T, f *fakeSink, rate int) *Player {
	t.Helper()
	p := newBitPerfectTestPlayer(f, rate)
	p.gapless = &gaplessStreamer{}
	p.speakerBufferFrames = rate / 4
	p.tapBufferFrames = tapRingFrames(rate / 4)
	p.suspended = true
	return p
}

func buildTrack(t *testing.T, p *Player, rate int) *trackPipeline {
	t.Helper()
	tp, err := p.buildPipeline(writeTestWAV(t, rate, rate/10), 0)
	if err != nil {
		t.Fatal(err)
	}
	return tp
}

// Review finding 1: a sink that cannot open any device returns (0, err). The
// player must report that, not resample to 0 Hz (which panics).
func TestFitPipelineRateWithNoDeviceReturnsAnError(t *testing.T) {
	f := newFakeSink(44100)
	f.unavailable = true
	p := startedPlayer(t, f, 44100)
	tp := buildTrack(t, p, 96000)
	defer tp.close()

	_, err := p.fitPipelineRate(tp)
	if err == nil {
		t.Fatal("expected an error when the device cannot be opened")
	}
	if tp.stream != beep.Streamer(tp.decoder) {
		t.Fatal("the stream must not be wrapped in a resampler when there is no device")
	}
}

func TestPlayWithNoDeviceFailsWithoutStartingOrPanicking(t *testing.T) {
	f := newFakeSink(44100)
	f.unavailable = true
	p := startedPlayer(t, f, 44100)
	tp := buildTrack(t, p, 96000)

	err := p.playPipelineForGeneration(tp, 0)
	if err == nil {
		t.Fatal("playing with no output device must return an error")
	}
	if p.IsPlaying() {
		t.Fatal("the player reports playing with no output device")
	}
	if p.OutputError() == nil {
		t.Fatal("the failure was not recorded for OutputError")
	}
}

// Review finding 2a: the DAC was off and came back; the next track is at the
// rate the device last had. The device must still be reopened.
func TestSameRateReopensADeviceThatWasLost(t *testing.T) {
	f := newFakeSink(48000)
	p := startedPlayer(t, f, 48000)
	f.lose()
	tp := buildTrack(t, p, 48000)
	defer tp.close()

	if _, err := p.fitPipelineRate(tp); err != nil {
		t.Fatalf("fitPipelineRate: %v", err)
	}
	if !reflect.DeepEqual(f.setCalls, []int{48000}) {
		t.Fatalf("setCalls = %v, want a reopen at 48000", f.setCalls)
	}
	if f.SampleRate() != 48000 {
		t.Fatalf("device at %d Hz after the reopen", f.SampleRate())
	}
}

// Review finding 2b: after a recovery, the next failure must be reported.
func TestFailureAfterRecoveryIsReportedAgain(t *testing.T) {
	f := newFakeSink(48000)
	p := startedPlayer(t, f, 48000)
	p.playing.Store(true)

	first := errors.New("first unplug")
	f.setErr(first)
	f.lose()
	p.pollSinkHealth()
	if !errors.Is(p.OutputError(), first) {
		t.Fatalf("first failure not recorded: %v", p.OutputError())
	}

	tp := buildTrack(t, p, 48000)
	defer tp.close()
	if _, err := p.fitPipelineRate(tp); err != nil { // the DAC is back
		t.Fatal(err)
	}
	if p.OutputError() != nil {
		t.Fatalf("OutputError() = %v after a successful reopen, want nil", p.OutputError())
	}

	p.playing.Store(true)
	second := errors.New("second unplug")
	f.setErr(second)
	p.pollSinkHealth()
	if !errors.Is(p.OutputError(), second) || p.IsPlaying() {
		t.Fatalf("second failure not reported: err=%v playing=%v", p.OutputError(), p.IsPlaying())
	}
}

// Review finding 3: a decoder blocked on the network must be interrupted
// before the retune, because the retune waits for the writer that is stuck in
// that decoder's Stream.
func TestActiveDecoderIsInterruptedBeforeRetune(t *testing.T) {
	events := &eventLog{}
	f := newFakeSink(44100)
	f.events = events
	p := startedPlayer(t, f, 44100)

	first := buildTrack(t, p, 44100)
	if err := p.playPipelineForGeneration(first, 0); err != nil {
		t.Fatal(err)
	}
	// Swap in a decoder that records its interrupt.
	p.mu.Lock()
	p.current.decoder = recordingDecoder{StreamSeekCloser: p.current.decoder, events: events}
	p.mu.Unlock()
	events.e = nil

	second := buildTrack(t, p, 96000)
	if err := p.playPipelineForGeneration(second, 0); err != nil {
		t.Fatal(err)
	}
	got := events.get()
	iInt, iRet := indexOf(got, "interrupt"), indexOf(got, "retune:96000")
	if iInt < 0 || iRet < 0 || iInt > iRet {
		t.Fatalf("event order = %v, want interrupt before retune:96000", got)
	}
}

// Review finding 4: the old chain must not keep feeding the device while it is
// retuned: the root streamer is cleared first.
func TestOldChainIsSilencedBeforeRetune(t *testing.T) {
	events := &eventLog{}
	f := newFakeSink(44100)
	f.events = events
	p := startedPlayer(t, f, 44100)

	first := buildTrack(t, p, 44100)
	if err := p.playPipelineForGeneration(first, 0); err != nil {
		t.Fatal(err)
	}
	events.e = nil

	second := buildTrack(t, p, 96000)
	if err := p.playPipelineForGeneration(second, 0); err != nil {
		t.Fatal(err)
	}
	got := events.get()
	iClr, iRet := indexOf(got, "clear"), indexOf(got, "retune:96000")
	if iClr < 0 || iRet < 0 || iClr > iRet {
		t.Fatalf("event order = %v, want clear before retune:96000", got)
	}
	if f.played == nil {
		t.Fatal("a rebuilt chain must be playing after the retune")
	}
}

func TestRefusedRetuneStillLeavesAChainPlaying(t *testing.T) {
	f := newFakeSink(44100)
	f.refuse[96000] = true
	p := startedPlayer(t, f, 44100)

	first := buildTrack(t, p, 44100)
	if err := p.playPipelineForGeneration(first, 0); err != nil {
		t.Fatal(err)
	}
	second := buildTrack(t, p, 96000)
	if err := p.playPipelineForGeneration(second, 0); err != nil {
		t.Fatal(err)
	}
	if f.played == nil {
		t.Fatal("after a refused retune the root streamer was left cleared: silence")
	}
	if p.sr != 44100 {
		t.Fatalf("p.sr = %d, want the unchanged 44100", p.sr)
	}
}

// Review finding 5: one line per track, and a device that settled on another
// rate than asked is reported.
func TestOutputLineDescribesTheTrack(t *testing.T) {
	line := outputLine(96000, 96000, pcmS32LE, true)
	for _, want := range []string{"source 96000 Hz", "device 96000 Hz", "S32_LE", "exact"} {
		if !strings.Contains(line, want) {
			t.Errorf("outputLine = %q, missing %q", line, want)
		}
	}
	mismatch := outputLine(8000, 44100, pcmS32LE, false)
	if !strings.Contains(mismatch, "resampled") {
		t.Errorf("outputLine for a rate mismatch = %q, want it to say resampled", mismatch)
	}
}

func indexOf(s []string, v string) int {
	for i, x := range s {
		if x == v {
			return i
		}
	}
	return -1
}
