package main

import (
	"errors"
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
		sender:   stiebel.PC,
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

func TestClockWatcher(t *testing.T) {
	now := time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)
	offset, age, known := 30*time.Second, time.Duration(0), true
	var synced []time.Time
	var syncErr error
	w := newClockWatcher(func() (time.Time, error) {
		if syncErr != nil {
			return time.Time{}, syncErr
		}
		synced = append(synced, now)
		return now, nil
	}, func() (time.Duration, time.Time, bool) { return offset, now.Add(-age), known }, discard)
	w.now = func() time.Time { return now }
	// step lets d pass in checks every 30 s
	step := func(d time.Duration) {
		for end := now.Add(d); now.Before(end); {
			now = now.Add(clockSyncCheck)
			w.check()
		}
	}

	step(time.Hour)
	if len(synced) != 0 {
		t.Fatalf("synchronized at an offset of %v", offset)
	}

	// off by more than a minute, in either direction: synchronized once the deviation lasted 5 minutes
	// (counted from the first check that saw it)
	offset = -(8*time.Minute + 59*time.Second)
	step(clockSyncPersist)
	if len(synced) != 0 {
		t.Fatal("synchronized before the deviation lasted")
	}
	step(clockSyncCheck)
	if len(synced) != 1 {
		t.Fatalf("%d synchronizations after 5 minutes, want 1", len(synced))
	}
	// the manager took it
	offset = -2 * time.Second
	step(time.Hour)
	if len(synced) != 1 {
		t.Fatalf("%d synchronizations with the clock in sync, want 1", len(synced))
	}

	// a manager that doesn't take the write gets another one after each cooldown
	offset = 2 * time.Hour
	step(clockSyncPersist + clockSyncCheck)
	if len(synced) != 2 {
		t.Fatalf("%d synchronizations, want 2", len(synced))
	}
	step(clockSyncCooldown - clockSyncCheck)
	if len(synced) != 2 {
		t.Fatal("synchronized again within the cooldown")
	}
	step(clockSyncCheck)
	if len(synced) != 3 {
		t.Fatalf("%d synchronizations after the cooldown, want 3", len(synced))
	}

	// a short deviation (daylight saving change the manager makes a moment later) is not written
	offset = time.Second
	step(time.Hour)
	offset = -time.Hour
	step(2 * time.Minute)
	offset = time.Second
	step(time.Hour)
	// neither is an unknown or an outdated offset, nor exactly a minute
	offset, known = time.Hour, false
	step(time.Hour)
	known, age = true, clockSyncMaxAge+time.Second
	step(time.Hour)
	age, offset = 0, time.Minute
	step(time.Hour)
	if len(synced) != 3 {
		t.Fatalf("%d synchronizations, want 3", len(synced))
	}

	// a failed attempt is repeated at the next check
	offset, syncErr = 5*time.Minute, errors.New("already scheduled")
	step(clockSyncPersist + time.Minute)
	syncErr = nil
	step(clockSyncCheck)
	if len(synced) != 4 {
		t.Fatalf("%d synchronizations after a failed one, want 4", len(synced))
	}
}
