package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/thomashoell/stiebel_exporter/stiebel"
)

// Experimental write support: set the clock of the manager to the system clock (as wall time of -manager-timezone),
// from the web UI with -web-write.
// The manager broadcasts its time (stiebel.ClockTracker) but takes no seconds, so the write is sent at the next
// full minute of the system clock. The manager (WPM3) takes the writes, restarts its seconds with them and
// broadcasts the new time about 1.3 s later, which leaves its clock about 2 s behind (2026-12-06). The result
// shows in stiebel_manager_clock_offset_seconds.

// clockWriteGap is the pause between the writes of one synchronization.
const clockWriteGap = 50 * time.Millisecond

// clockSyncer writes the system time to receiver. Only one synchronization is scheduled at a time.
type clockSyncer struct {
	bus      stiebel.Publisher
	sender   uint16
	receiver uint16
	// loc is the time zone of the manager's clock
	loc *time.Location
	// offset returns the offset of the manager's clock (manager minus system), false if unknown
	offset func() (time.Duration, bool)
	logger *slog.Logger
	now    func() time.Time
	// wait blocks for d and returns false if the exporter shuts down before
	wait func(d time.Duration) bool
	busy chan struct{} // holds a token while a synchronization is scheduled
}

// newClockSyncer returns a clockSyncer whose scheduled writes are dropped when ctx is canceled.
func newClockSyncer(ctx context.Context, bus stiebel.Publisher, sender, receiver uint16, loc *time.Location,
	offset func() (time.Duration, bool), logger *slog.Logger,
) *clockSyncer {
	if loc == nil {
		loc = time.Local
	}
	return &clockSyncer{
		bus:      bus,
		sender:   sender,
		receiver: receiver,
		loc:      loc,
		offset:   offset,
		logger:   logger,
		now:      time.Now,
		wait: func(d time.Duration) bool {
			t := time.NewTimer(d)
			defer t.Stop()
			select {
			case <-ctx.Done():
				return false
			case <-t.C:
				return true
			}
		},
		busy: make(chan struct{}, 1),
	}
}

// SyncClock schedules the synchronization for the next full minute and returns that time (web.ClockSetter). It
// fails as long as the manager's time is unknown: without it there is no way to see whether the write worked.
func (s *clockSyncer) SyncClock() (time.Time, error) {
	if _, ok := s.offset(); !ok {
		return time.Time{}, errors.New("the time of the manager is not known yet")
	}
	select {
	case s.busy <- struct{}{}:
	default:
		return time.Time{}, errors.New("a synchronization is already scheduled")
	}
	now := s.now()
	// the wall time of the manager's time zone is what gets written
	at := now.Truncate(time.Minute).Add(time.Minute).In(s.loc)
	go func() {
		defer func() { <-s.busy }()
		if !s.wait(at.Sub(now)) {
			return
		}
		if err := s.write(at); err != nil {
			s.logger.Error("cannot set the clock of the manager", "error", err)
		}
	}()
	return at, nil
}

// write sets the manager's clock to at, which must be the current full minute.
func (s *clockSyncer) write(at time.Time) error {
	offset, ok := s.offset()
	if !ok {
		return errors.New("the time of the manager is not known any more")
	}
	for i, w := range stiebel.ClockWrites(at, at.Add(offset)) {
		if i > 0 && !s.wait(clockWriteGap) {
			return context.Canceled
		}
		frm := stiebel.WriteFrame(s.sender, s.receiver, w.Index, w.Raw)
		if err := s.bus.Publish(frm); err != nil {
			return fmt.Errorf("write %s: %w", stiebel.FormatFrame(frm), err)
		}
	}
	s.logger.Info("clock of the manager set", "time", at.Format("2006-01-02 15:04 MST"), "offset_before", offset.String(),
		"receiver", fmt.Sprintf("0x%03X", s.receiver))
	return nil
}

// Automatic synchronization (-clock-sync): the manager's clock is set whenever it is off by more than
// clockSyncThreshold. A deviation must last for clockSyncPersist first, so a daylight saving change that the manager
// makes itself a moment later is not written twice, and after a write the next one waits for clockSyncCooldown,
// in which the manager's broadcasts show the new time.
const (
	clockSyncThreshold = time.Minute
	clockSyncCheck     = 30 * time.Second
	clockSyncPersist   = 5 * time.Minute
	clockSyncCooldown  = 15 * time.Minute
	// clockSyncMaxAge is the age up to which an offset is trusted; the manager updates it every minute
	clockSyncMaxAge = 10 * time.Minute
)

// clockWatcher starts a synchronization when the manager's clock is off.
type clockWatcher struct {
	sync func() (time.Time, error)
	// offset returns the offset of the manager's clock, when it was derived and false if it is unknown
	offset func() (time.Duration, time.Time, bool)
	logger *slog.Logger
	now    func() time.Time

	offSince time.Time // start of the current deviation, zero if the clock is fine
	lastSync time.Time
}

func newClockWatcher(sync func() (time.Time, error), offset func() (time.Duration, time.Time, bool),
	logger *slog.Logger,
) *clockWatcher {
	return &clockWatcher{sync: sync, offset: offset, logger: logger, now: time.Now}
}

// run checks the clock every interval until ctx is canceled.
func (w *clockWatcher) run(ctx context.Context, interval time.Duration) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			w.check()
		}
	}
}

// check starts a synchronization if the clock has been off for long enough.
func (w *clockWatcher) check() {
	now := w.now()
	offset, updated, ok := w.offset()
	if !ok || now.Sub(updated) > clockSyncMaxAge || offset.Abs() <= clockSyncThreshold {
		w.offSince = time.Time{}
		return
	}
	if w.offSince.IsZero() {
		w.offSince = now
	}
	if now.Sub(w.offSince) < clockSyncPersist || (!w.lastSync.IsZero() && now.Sub(w.lastSync) < clockSyncCooldown) {
		return
	}
	at, err := w.sync()
	if err != nil {
		w.logger.Warn("cannot synchronize the clock of the manager", "offset", offset.String(), "error", err)
		return
	}
	w.lastSync = now
	w.logger.Info("the clock of the manager is off, synchronizing", "offset", offset.String(),
		"at", at.Format("2006-01-02 15:04 MST"))
}
