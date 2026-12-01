package player

import (
	"reflect"
	"testing"
)

func TestFakeSinkRecordsRateChanges(t *testing.T) {
	f := newFakeSink(44100)
	got, err := f.SetSampleRate(96000)
	if err != nil || got != 96000 || f.SampleRate() != 96000 {
		t.Fatalf("SetSampleRate(96000) = %d, %v; SampleRate() = %d", got, err, f.SampleRate())
	}
	f.refuse[352800] = true
	got, err = f.SetSampleRate(352800)
	if err == nil || got != 96000 {
		t.Fatalf("a refused rate must keep the old rate and return an error, got %d, %v", got, err)
	}
	if !reflect.DeepEqual(f.setCalls, []int{96000, 352800}) {
		t.Fatalf("setCalls = %v", f.setCalls)
	}
}

func TestFakeSinkRecordsLockStateDuringRateChange(t *testing.T) {
	f := newFakeSink(44100)
	f.Lock()
	f.SetSampleRate(48000)
	f.Unlock()
	f.SetSampleRate(96000)
	if !reflect.DeepEqual(f.lockedOnSet, []bool{true, false}) {
		t.Fatalf("lockedOnSet = %v", f.lockedOnSet)
	}
}

func TestFakeSinkErrIsSettable(t *testing.T) {
	f := newFakeSink(44100)
	if f.Err() != nil {
		t.Fatal("new fake sink must be healthy")
	}
	f.setErr(errFixedRate)
	if f.Err() != errFixedRate {
		t.Fatal("setErr did not take effect")
	}
}
