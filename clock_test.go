package main

import (
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/brutella/can"

	"github.com/thomashoell/stiebel_exporter/stiebel"
)

// recordingBus records the frames published.
type recordingBus struct {
	mu     sync.Mutex
	frames []can.Frame
}

func (b *recordingBus) Publish(frm can.Frame) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.frames = append(b.frames, frm)
	return nil
}

func (b *recordingBus) published() []string {
	b.mu.Lock()
	defer b.mu.Unlock()
	var out []string
	for _, frm := range b.frames {
		out = append(out, stiebel.FormatFrame(frm))
	}
	return out
}

// testClockSyncer returns a syncer at the system time now whose waits return at once; waited receives their
// durations.
func testClockSyncer(bus stiebel.Publisher, now time.Time, offset time.Duration, known bool,
) (*clockSyncer, chan time.Duration) {
	waited := make(chan time.Duration, 8)
	return &clockSyncer{
		bus:      bus,
		receiver: stiebel.Manager,
		loc:      now.Location(),
		offset:   func() (time.Duration, bool) { return offset, known },
		logger:   discard,
		now:      func() time.Time { return now },
		wait: func(d time.Duration) bool {
			waited <- d
			return true
		},
		busy: make(chan struct{}, 1),
	}, waited
}

func TestSyncClock(t *testing.T) {
	bus := &recordingBus{}
	now := time.Date(2026, 12, 6, 8, 38, 20, 0, time.Local)
	s, waited := testClockSyncer(bus, now, -(8*time.Minute + 59*time.Second), true)

	at, err := s.SyncClock()
	if err != nil {
		t.Fatal(err)
	}
	if want := time.Date(2026, 12, 6, 8, 39, 0, 0, time.Local); !at.Equal(want) {
		t.Errorf("scheduled for %v, want %v", at, want)
	}
	if d := <-waited; d != 40*time.Second {
		t.Errorf("waited %v for the full minute, want 40s", d)
	}
	// the token is released after the writes
	s.busy <- struct{}{}

	// hour 8 and minute 39 to the manager, little endian; the date is the same
	want := []string{
		stiebel.FormatFrame(stiebel.WriteFrame(stiebel.PC, stiebel.Manager, stiebel.IndexHour, 0x0800)),
		stiebel.FormatFrame(stiebel.WriteFrame(stiebel.PC, stiebel.Manager, stiebel.IndexMinute, 0x2700)),
	}
	if got := bus.published(); strings.Join(got, " ") != strings.Join(want, " ") {
		t.Errorf("published %v, want %v", got, want)
	}
}

// The host runs on UTC, the manager shows Central European Time: its wall time is written.
func TestSyncClockManagerTimezone(t *testing.T) {
	bus := &recordingBus{}
	s, waited := testClockSyncer(bus, time.Date(2026, 12, 6, 23, 38, 20, 0, time.UTC), -9*time.Minute, true)
	s.loc = time.FixedZone("CET", 3600)

	at, err := s.SyncClock()
	if err != nil {
		t.Fatal(err)
	}
	if got := at.Format("2006-01-02 15:04"); got != "2026-12-07 00:39" {
		t.Errorf("scheduled for %s, want 2026-12-07 00:39", got)
	}
	<-waited
	s.busy <- struct{}{}

	// the manager shows 00:30 of the same day: only hour 0 and minute 39
	want := []string{
		stiebel.FormatFrame(stiebel.WriteFrame(stiebel.PC, stiebel.Manager, stiebel.IndexHour, 0x0000)),
		stiebel.FormatFrame(stiebel.WriteFrame(stiebel.PC, stiebel.Manager, stiebel.IndexMinute, 0x2700)),
	}
	if got := bus.published(); strings.Join(got, " ") != strings.Join(want, " ") {
		t.Errorf("published %v, want %v", got, want)
	}
}

func TestSyncClockUnknownTime(t *testing.T) {
	bus := &recordingBus{}
	s, _ := testClockSyncer(bus, time.Now(), 0, false)
	if _, err := s.SyncClock(); err == nil {
		t.Error("no error without the time of the manager")
	}
	if got := bus.published(); len(got) != 0 {
		t.Errorf("published %v", got)
	}
}

func TestSyncClockAlreadyScheduled(t *testing.T) {
	s, _ := testClockSyncer(&recordingBus{}, time.Now(), 0, true)
	s.busy <- struct{}{}
	if _, err := s.SyncClock(); err == nil {
		t.Error("no error while a synchronization is scheduled")
	}
}
