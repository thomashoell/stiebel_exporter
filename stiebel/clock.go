package stiebel

import (
	"math"
	"sync"
	"time"
)

// Clock of the manager (docs/heat-pump-registers.md, 2026-12-06): it broadcasts its time as writes to ClockGroup,
// one little endian value per index. MINUTE comes at every change of its minute, and every few minutes the block
// MINUTE, STUNDE, TAG, MONAT, JAHR. Seconds and the weekday are never sent.
const (
	IndexDay    uint16 = 0x0122 // TAG
	IndexMonth  uint16 = 0x0123 // MONAT
	IndexYear   uint16 = 0x0124 // JAHR, two digits
	IndexHour   uint16 = 0x0125 // STUNDE
	IndexMinute uint16 = 0x0126 // MINUTE

	// ClockGroup is the group address the manager broadcasts its time to (A0 79 on the bus; up to 3.11 decoded as
	// 0x519).
	ClockGroup uint16 = 0x579
)

// clockBlockWindow is the time within which the indexes of a block must arrive; the manager sends them within 50 ms.
const clockBlockWindow = 2 * time.Second

// ClockTracker derives the offset of the manager's clock from the time it broadcasts. A change of MINUTE marks
// second 0 of the manager's minute, which gives the offset within the hour to about a second; the block with the
// date and the hour, only good to a minute, adds the whole hours and days. It is safe for concurrent use.
type ClockTracker struct {
	mu  sync.Mutex
	loc *time.Location

	minute     int
	haveMinute bool
	// fine is the offset in seconds from the last change of the minute, modulo an hour (-1800, 1800]
	fine     float64
	haveFine bool
	// coarse is the offset in seconds from the last block, good to half a minute
	coarse     float64
	haveCoarse bool

	fields map[uint16]int
	seen   map[uint16]time.Time

	offset  time.Duration
	known   bool
	updated time.Time
}

// NewClockTracker returns a tracker for a manager whose clock shows the wall time of loc.
func NewClockTracker(loc *time.Location) *ClockTracker {
	return &ClockTracker{loc: loc, fields: map[uint16]int{}, seen: map[uint16]time.Time{}}
}

// Observe takes a value the manager broadcast for a clock index at the time now. It returns the offset of the
// manager's clock (manager minus now, negative if the manager is behind) and true if this value updated it.
func (t *ClockTracker) Observe(index uint16, value int, now time.Time) (time.Duration, bool) {
	t.mu.Lock()
	defer t.mu.Unlock()

	updated := false
	switch index {
	case IndexMinute:
		if value < 0 || value > 59 {
			return 0, false
		}
		if t.haveMinute && value != t.minute {
			local := now.In(t.loc)
			second := float64(local.Minute()*60+local.Second()) + float64(local.Nanosecond())/1e9
			t.fine = wrapHour(float64(value*60) - second)
			t.haveFine = true
			updated = true
		}
		t.minute, t.haveMinute = value, true
	case IndexHour, IndexDay, IndexMonth, IndexYear:
	default:
		return 0, false
	}
	t.fields[index] = value
	t.seen[index] = now

	// JAHR ends a block
	if index == IndexYear {
		if block, ok := t.block(now); ok {
			// the manager is somewhere within the minute it reports
			t.coarse = block.Add(30 * time.Second).Sub(now).Seconds()
			t.haveCoarse = true
			updated = true
		}
	}
	if !updated || !t.haveFine || !t.haveCoarse {
		return 0, false
	}
	seconds := t.fine + 3600*math.Round((t.coarse-t.fine)/3600)
	t.offset = time.Duration(seconds * float64(time.Second))
	t.known = true
	t.updated = now
	return t.offset, true
}

// block returns the time of the block that ended at now, if all its indexes arrived and form a valid date.
func (t *ClockTracker) block(now time.Time) (time.Time, bool) {
	for _, index := range []uint16{IndexMinute, IndexHour, IndexDay, IndexMonth, IndexYear} {
		seen, ok := t.seen[index]
		if !ok || now.Sub(seen) > clockBlockWindow {
			return time.Time{}, false
		}
	}
	year, month, day := 2000+t.fields[IndexYear], time.Month(t.fields[IndexMonth]), t.fields[IndexDay]
	hour, minute := t.fields[IndexHour], t.fields[IndexMinute]
	block := time.Date(year, month, day, hour, minute, 0, 0, t.loc)
	// time.Date normalizes values out of range (month 13, day 32); such a block is not a date
	if block.Year() != year || block.Month() != month || block.Day() != day || hour < 0 || hour > 23 {
		return time.Time{}, false
	}
	return block, true
}

// Offset returns the last offset of the manager's clock; false until the first minute change and block were seen.
func (t *ClockTracker) Offset() (time.Duration, bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.offset, t.known
}

// Updated returns the time (as passed to Observe) at which the offset was last derived; zero while it is unknown.
// With a manager that broadcasts its time this is less than a minute ago.
func (t *ClockTracker) Updated() time.Time {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.updated
}

// wrapHour maps seconds to (-1800, 1800].
func wrapHour(seconds float64) float64 {
	seconds = math.Mod(seconds, 3600)
	switch {
	case seconds > 1800:
		return seconds - 3600
	case seconds <= -1800:
		return seconds + 3600
	}
	return seconds
}

// ClockWrite is a write that sets one index of the manager's clock; Raw is the value as WriteFrame takes it.
type ClockWrite struct {
	Index uint16
	Raw   uint16
}

// ClockWrites returns the writes that set the manager's clock to target, given the time the manager shows at that
// moment. The date is only written where it differs; hour and minute always, the minute last. Seconds can't be
// written, so target should be a full minute.
func ClockWrites(target, manager time.Time) []ClockWrite {
	manager = manager.In(target.Location())
	var writes []ClockWrite
	add := func(index uint16, value int) {
		writes = append(writes, ClockWrite{index, uint16(value) << 8}) //nolint:gosec // 0–99, little endian
	}
	if target.Year() != manager.Year() {
		add(IndexYear, target.Year()%100)
	}
	if target.Month() != manager.Month() {
		add(IndexMonth, int(target.Month()))
	}
	if target.Day() != manager.Day() {
		add(IndexDay, target.Day())
	}
	add(IndexHour, target.Hour())
	add(IndexMinute, target.Minute())
	return writes
}
