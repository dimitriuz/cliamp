package player

import (
	"fmt"
	"sync"

	"github.com/gopxl/beep/v2"
)

// fakeSink is a hardware-free sink for player tests.
type fakeSink struct {
	mu          sync.Mutex
	rate        int
	setCalls    []int        // every SetSampleRate argument, in order
	refuse      map[int]bool // rates SetSampleRate rejects
	locked      bool         // true between Lock and Unlock
	lockedOnSet []bool       // value of locked at each SetSampleRate
	err         error        // returned by Err()
	played      beep.Streamer
	dropped     int
	failHandler func()
	events      *eventLog // optional: ordered record of sink calls shared with other fakes

	dead        bool // the device was lost: SampleRate reports 0 until a retune reopens it
	unavailable bool // the device cannot be opened: SetSampleRate returns (0, err)
}

// eventLog records the order in which different fakes were called.
type eventLog struct {
	mu sync.Mutex
	e  []string
}

func (l *eventLog) add(s string) {
	if l == nil {
		return
	}
	l.mu.Lock()
	l.e = append(l.e, s)
	l.mu.Unlock()
}

func (l *eventLog) get() []string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return append([]string(nil), l.e...)
}

// lose simulates the DAC being switched off: nothing is open any more.
func (f *fakeSink) lose() {
	f.mu.Lock()
	f.dead = true
	f.mu.Unlock()
}

var _ sink = (*fakeSink)(nil)

func newFakeSink(rate int) *fakeSink {
	return &fakeSink{rate: rate, refuse: map[int]bool{}}
}

func (f *fakeSink) Lock()   { f.mu.Lock(); f.locked = true; f.mu.Unlock() }
func (f *fakeSink) Unlock() { f.mu.Lock(); f.locked = false; f.mu.Unlock() }

func (f *fakeSink) Play(s beep.Streamer) { f.mu.Lock(); f.played = s; f.mu.Unlock() }
func (f *fakeSink) Clear() {
	f.mu.Lock()
	f.played = nil
	f.mu.Unlock()
	f.events.add("clear")
}
func (f *fakeSink) Drop()          { f.mu.Lock(); f.dropped++; f.mu.Unlock() }
func (f *fakeSink) Suspend() error { return nil }
func (f *fakeSink) Resume() error  { return nil }
func (f *fakeSink) Close()         {}

func (f *fakeSink) SampleRate() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.dead {
		return 0
	}
	return f.rate
}

func (f *fakeSink) SetSampleRate(rate int) (int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.setCalls = append(f.setCalls, rate)
	f.lockedOnSet = append(f.lockedOnSet, f.locked)
	f.events.add(fmt.Sprintf("retune:%d", rate))
	if f.unavailable {
		return 0, fmt.Errorf("fake sink cannot open a device at %d Hz", rate)
	}
	if f.refuse[rate] {
		if f.dead {
			return 0, fmt.Errorf("fake sink refuses %d Hz and has no device to fall back to", rate)
		}
		return f.rate, fmt.Errorf("fake sink refuses %d Hz", rate)
	}
	if f.dead {
		// A successful reopen clears the failure, like alsaSink does.
		f.dead = false
		f.err = nil
	}
	f.rate = rate
	return rate, nil
}

func (f *fakeSink) Encoding() pcmEncoding { return pcmS32LE }
func (f *fakeSink) RateExact() bool       { return true }
func (f *fakeSink) RealRate() int         { return 0 }

func (f *fakeSink) Err() error {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.err
}

func (f *fakeSink) setErr(err error) {
	f.mu.Lock()
	f.err = err
	f.mu.Unlock()
}

// SetFatalHandler records the player's failure handler, like alsaSink does.
func (f *fakeSink) SetFatalHandler(h func()) {
	f.mu.Lock()
	f.failHandler = h
	f.mu.Unlock()
}
