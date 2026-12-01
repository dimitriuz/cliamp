package player

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/gopxl/beep/v2"
	"github.com/gopxl/beep/v2/generators"
	"github.com/gopxl/beep/v2/wav"
)

// writeTestWAV writes a short silent 16-bit stereo WAV at the given rate and
// returns its path.
func writeTestWAV(t *testing.T, rate, frames int) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "tone.wav")
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	format := beep.Format{SampleRate: beep.SampleRate(rate), NumChannels: 2, Precision: 2}
	if err := wav.Encode(f, generators.Silence(frames), format); err != nil {
		t.Fatal(err)
	}
	return path
}

func newBitPerfectTestPlayer(f *fakeSink, rate int) *Player {
	return &Player{
		sr: beep.SampleRate(rate), sink: f, bitperfect: true,
		bitDepth: 32, resampleQuality: 1, bufferMs: 250,
	}
}

func TestApplyTrackRateReopensOnMismatch(t *testing.T) {
	f := newFakeSink(44100)
	p := newBitPerfectTestPlayer(f, 44100)
	got, err := p.applyTrackRate(96000)
	if err != nil || got != 96000 || p.sr != 96000 {
		t.Fatalf("applyTrackRate(96000) = %d, %v; p.sr = %d", got, err, p.sr)
	}
	if !reflect.DeepEqual(f.setCalls, []int{96000}) {
		t.Fatalf("setCalls = %v, want [96000]", f.setCalls)
	}
}

func TestApplyTrackRateSameRateDoesNotReopen(t *testing.T) {
	f := newFakeSink(48000)
	p := newBitPerfectTestPlayer(f, 48000)
	got, err := p.applyTrackRate(48000)
	if err != nil || got != 48000 {
		t.Fatalf("applyTrackRate(48000) = %d, %v", got, err)
	}
	if len(f.setCalls) != 0 {
		t.Fatalf("same rate reopened the device: %v", f.setCalls)
	}
}

func TestApplyTrackRateOffWhenNotBitPerfect(t *testing.T) {
	f := newFakeSink(44100)
	p := newBitPerfectTestPlayer(f, 44100)
	p.bitperfect = false
	got, err := p.applyTrackRate(96000)
	if err != nil || got != 44100 || p.sr != 44100 {
		t.Fatalf("applyTrackRate(96000) = %d, %v; p.sr = %d, want the fixed 44100", got, err, p.sr)
	}
	if len(f.setCalls) != 0 {
		t.Fatalf("a non-bit-perfect player reopened the device: %v", f.setCalls)
	}
}

func TestApplyTrackRateRefusedKeepsDeviceRate(t *testing.T) {
	f := newFakeSink(44100)
	f.refuse[352800] = true
	p := newBitPerfectTestPlayer(f, 44100)
	got, err := p.applyTrackRate(352800)
	if err == nil || got != 44100 || p.sr != 44100 {
		t.Fatalf("applyTrackRate(352800) = %d, %v; p.sr = %d, want the old rate and an error", got, err, p.sr)
	}
}

func TestApplyTrackRateResizesBuffers(t *testing.T) {
	f := newFakeSink(44100)
	p := newBitPerfectTestPlayer(f, 44100)
	if _, err := p.applyTrackRate(96000); err != nil {
		t.Fatal(err)
	}
	wantFrames := 96000 * 250 / 1000
	if p.speakerBufferFrames != wantFrames {
		t.Fatalf("speakerBufferFrames = %d, want %d", p.speakerBufferFrames, wantFrames)
	}
	if p.tapBufferFrames != tapRingFrames(wantFrames) {
		t.Fatalf("tapBufferFrames = %d, want %d", p.tapBufferFrames, tapRingFrames(wantFrames))
	}
}

func TestBitPerfectPipelineDoesNotResample(t *testing.T) {
	path := writeTestWAV(t, 96000, 960)
	f := newFakeSink(44100)
	p := newBitPerfectTestPlayer(f, 44100)
	tp, err := p.buildPipeline(path, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer tp.close()
	if tp.format.SampleRate != 96000 {
		t.Fatalf("decoded at %d Hz, want the native 96000", tp.format.SampleRate)
	}
	if tp.stream != beep.Streamer(tp.decoder) {
		t.Fatalf("bit-perfect stream is %T, want the bare decoder with no resampler", tp.stream)
	}

	// Control: the same file in the normal mode is resampled to the device rate.
	q := newBitPerfectTestPlayer(newFakeSink(44100), 44100)
	q.bitperfect = false
	tq, err := q.buildPipeline(path, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer tq.close()
	if tq.stream == beep.Streamer(tq.decoder) {
		t.Fatal("control: a normal player must resample 96 kHz to the device rate")
	}
}

func TestFitPipelineRateFollowsTheTrack(t *testing.T) {
	path := writeTestWAV(t, 96000, 960)
	f := newFakeSink(44100)
	p := newBitPerfectTestPlayer(f, 44100)
	tp, err := p.buildPipeline(path, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer tp.close()
	if changed := p.fitPipelineRate(tp); !changed {
		t.Fatal("fitPipelineRate did not report the device retune")
	}
	if p.sr != 96000 || f.SampleRate() != 96000 {
		t.Fatalf("device at %d / player at %d, want 96000", f.SampleRate(), p.sr)
	}
	if tp.stream != beep.Streamer(tp.decoder) {
		t.Fatal("a followed track must play without a resampler")
	}
}

func TestFitPipelineRateResamplesWhenRefused(t *testing.T) {
	path := writeTestWAV(t, 96000, 960)
	f := newFakeSink(44100)
	f.refuse[96000] = true
	p := newBitPerfectTestPlayer(f, 44100)
	tp, err := p.buildPipeline(path, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer tp.close()
	if changed := p.fitPipelineRate(tp); changed {
		t.Fatal("a refused rate must not report a retune")
	}
	if p.sr != 44100 {
		t.Fatalf("p.sr = %d after a refusal, want 44100", p.sr)
	}
	if tp.stream == beep.Streamer(tp.decoder) {
		t.Fatal("a refused rate must fall back to resampling, not play at the wrong rate")
	}
}

func TestResumeAfterRateChangeWhilePaused(t *testing.T) {
	f := newFakeSink(44100)
	p := newBitPerfectTestPlayer(f, 44100)
	p.suspended = true
	if _, err := p.applyTrackRate(48000); err != nil {
		t.Fatal(err)
	}
	p.resumeSpeaker(true)
	if p.suspended {
		t.Fatal("player still suspended after resume")
	}
	if f.SampleRate() != 48000 {
		t.Fatalf("resumed at %d Hz, want the new track's 48000", f.SampleRate())
	}
}

func TestDecodeRateFollowsProbeInBitPerfectMode(t *testing.T) {
	dir := t.TempDir()
	writeExecutable(t, filepath.Join(dir, "ffprobe"), "#!/bin/sh\nprintf '96000\\n'\n")
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))

	p := newBitPerfectTestPlayer(newFakeSink(44100), 44100)
	if got := p.decodeRate("/music/a.m4a"); got != 96000 {
		t.Fatalf("decodeRate = %d, want the probed 96000", got)
	}
	p.bitperfect = false
	if got := p.decodeRate("/music/a.m4a"); got != 44100 {
		t.Fatalf("decodeRate in normal mode = %d, want the fixed 44100", got)
	}
}

func TestDecodeRateFallsBackWhenProbeFails(t *testing.T) {
	dir := t.TempDir()
	writeExecutable(t, filepath.Join(dir, "ffprobe"), "#!/bin/sh\nprintf 'N/A\\n'\n")
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))

	p := newBitPerfectTestPlayer(newFakeSink(44100), 44100)
	if got := p.decodeRate("/music/a.m4a"); got != 44100 {
		t.Fatalf("decodeRate = %d, want the device rate 44100 when the probe fails", got)
	}
}

func TestPlayPipelineRetunesDeviceAndRebuildsChain(t *testing.T) {
	f := newFakeSink(44100)
	p := newBitPerfectTestPlayer(f, 44100)
	p.gapless = &gaplessStreamer{}
	p.speakerBufferFrames = 11025
	p.tapBufferFrames = tapRingFrames(11025)
	p.suspended = true

	first, err := p.buildPipeline(writeTestWAV(t, 96000, 9600), 0)
	if err != nil {
		t.Fatal(err)
	}
	if err := p.playPipelineForGeneration(first, 0); err != nil {
		t.Fatal(err)
	}
	if f.SampleRate() != 96000 || p.sr != 96000 {
		t.Fatalf("after the first track: device %d Hz, player %d Hz, want 96000", f.SampleRate(), p.sr)
	}
	firstRoot := f.played
	if firstRoot == nil {
		t.Fatal("the first track installed no root streamer")
	}

	second, err := p.buildPipeline(writeTestWAV(t, 48000, 4800), 0)
	if err != nil {
		t.Fatal(err)
	}
	if err := p.playPipelineForGeneration(second, 0); err != nil {
		t.Fatal(err)
	}
	if f.SampleRate() != 48000 || p.sr != 48000 {
		t.Fatalf("after the second track: device %d Hz, player %d Hz, want 48000", f.SampleRate(), p.sr)
	}
	if f.played == nil || f.played == firstRoot {
		t.Fatal("a rate change must install a rebuilt EQ and tap chain")
	}
	if want := []int{96000, 48000}; !reflect.DeepEqual(f.setCalls, want) {
		t.Fatalf("setCalls = %v, want %v", f.setCalls, want)
	}
}

func TestPlayPipelineSameRateKeepsChain(t *testing.T) {
	f := newFakeSink(48000)
	p := newBitPerfectTestPlayer(f, 48000)
	p.gapless = &gaplessStreamer{}
	p.speakerBufferFrames = 12000
	p.tapBufferFrames = tapRingFrames(12000)
	p.suspended = true

	for i := 0; i < 2; i++ {
		tp, err := p.buildPipeline(writeTestWAV(t, 48000, 4800), 0)
		if err != nil {
			t.Fatal(err)
		}
		if err := p.playPipelineForGeneration(tp, 0); err != nil {
			t.Fatal(err)
		}
		if i == 0 {
			continue
		}
	}
	if len(f.setCalls) != 0 {
		t.Fatalf("same-rate tracks reopened the device: %v", f.setCalls)
	}
}
