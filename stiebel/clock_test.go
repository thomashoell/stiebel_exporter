package stiebel

import (
	"math"
	"testing"
	"time"
)

// broadcastBlock feeds the block the manager sends for its time shown to the tracker at now.
func broadcastBlock(tr *ClockTracker, shown, now time.Time) (time.Duration, bool) {
	var offset time.Duration
	var ok bool
	for i, f := range []struct {
		index uint16
		value int
	}{
		{IndexMinute, shown.Minute()},
		{IndexHour, shown.Hour()},
		{IndexDay, shown.Day()},
		{IndexMonth, int(shown.Month())},
		{IndexYear, shown.Year() % 100},
	} {
		offset, ok = tr.Observe(f.index, f.value, now.Add(time.Duration(i)*10*time.Millisecond))
	}
	return offset, ok
}

func TestClockTracker(t *testing.T) {
	loc := time.FixedZone("CET", 3600)
	for _, tc := range []struct {
		name   string
		offset time.Duration
	}{
		{"behind", -(8*time.Minute + 59*time.Second)},
		{"ahead", 3*time.Minute + 20*time.Second},
		{"in sync", 0},
		{"an hour behind", -time.Hour + 12*time.Second},
		{"a day and 40 minutes ahead", 24*time.Hour + 40*time.Minute},
		{"across midnight", -5 * time.Hour},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tr := NewClockTracker(loc)
			// the manager's minute changes when now + offset is a full minute
			edge := time.Date(2026, 12, 6, 2, 31, 0, 0, loc).Add(-tc.offset)
			shown := func(now time.Time) time.Time { return now.Add(tc.offset).Truncate(time.Minute) }

			if _, ok := tr.Observe(IndexMinute, shown(edge).Minute(), edge); ok {
				t.Fatal("offset after the first minute")
			}
			if _, ok := broadcastBlock(tr, shown(edge.Add(20*time.Second)), edge.Add(20*time.Second)); ok {
				t.Fatal("offset without a minute change")
			}
			if _, ok := tr.Offset(); ok || !tr.Updated().IsZero() {
				t.Fatal("Offset known without a minute change")
			}
			next := edge.Add(time.Minute)
			got, ok := tr.Observe(IndexMinute, shown(next).Minute(), next)
			if !ok {
				t.Fatal("no offset after a block and a minute change")
			}
			if d := (got - tc.offset).Abs(); d > time.Millisecond {
				t.Errorf("offset %v, want %v", got, tc.offset)
			}
			// a block that repeats the minute keeps the offset
			got, ok = broadcastBlock(tr, shown(next.Add(50*time.Second)), next.Add(50*time.Second))
			if !ok || (got-tc.offset).Abs() > time.Millisecond {
				t.Errorf("offset after the next block %v (%v), want %v", got, ok, tc.offset)
			}
			if stored, ok := tr.Offset(); !ok || stored != got {
				t.Errorf("Offset() = %v, %v", stored, ok)
			}
			// the last value of the block was observed 40 ms after its first
			if want := next.Add(50*time.Second + 40*time.Millisecond); !tr.Updated().Equal(want) {
				t.Errorf("Updated() = %v, want %v", tr.Updated(), want)
			}
		})
	}
}

func TestClockTrackerIgnores(t *testing.T) {
	loc := time.UTC
	now := time.Date(2026, 12, 6, 8, 0, 0, 0, loc)
	tr := NewClockTracker(loc)
	tr.Observe(IndexMinute, 10, now)
	tr.Observe(IndexMinute, 11, now.Add(time.Minute)) // fine offset known

	for _, tc := range []struct {
		name  string
		index uint16
		value int
	}{
		{"other index", 0x0121, 3},
		{"minute out of range", IndexMinute, 60},
	} {
		if _, ok := tr.Observe(tc.index, tc.value, now.Add(time.Minute)); ok {
			t.Errorf("%s: offset updated", tc.name)
		}
	}

	// a block spread over more than the window (indexes of different blocks) is not used
	at := now.Add(90 * time.Second)
	tr.Observe(IndexHour, 8, at)
	tr.Observe(IndexDay, 6, at)
	tr.Observe(IndexMonth, 12, at)
	if _, ok := tr.Observe(IndexYear, 26, at.Add(3*time.Second)); ok {
		t.Error("offset from a stale block")
	}
	// an invalid date is not used
	at = at.Add(time.Minute)
	tr.Observe(IndexMinute, 11, at)
	tr.Observe(IndexHour, 8, at)
	tr.Observe(IndexDay, 31, at)
	tr.Observe(IndexMonth, 2, at)
	if _, ok := tr.Observe(IndexYear, 26, at); ok {
		t.Error("offset from 31.2.")
	}
}

func TestWrapHour(t *testing.T) {
	for in, want := range map[float64]float64{0: 0, 1800: 1800, 1801: -1799, -1800: 1800, -1799: -1799, 3599: -1, -3599: 1, 7300: 100} {
		if got := wrapHour(in); math.Abs(got-want) > 1e-9 {
			t.Errorf("wrapHour(%v) = %v, want %v", in, got, want)
		}
	}
}

func TestClockWrites(t *testing.T) {
	loc := time.FixedZone("CET", 3600)
	target := time.Date(2026, 12, 6, 8, 39, 0, 0, loc)
	raw := func(v int) uint16 { return uint16(v) << 8 }

	got := ClockWrites(target, target.Add(-9*time.Minute))
	want := []ClockWrite{{IndexHour, raw(8)}, {IndexMinute, raw(39)}}
	if len(got) != len(want) || got[0] != want[0] || got[1] != want[1] {
		t.Errorf("same day: %v, want %v", got, want)
	}

	// the manager shows 30.11.2025 23:50 (given in UTC): year, month and day differ
	got = ClockWrites(target, time.Date(2025, 11, 30, 22, 50, 0, 0, time.UTC))
	want = []ClockWrite{
		{IndexYear, raw(26)}, {IndexMonth, raw(12)}, {IndexDay, raw(6)}, {IndexHour, raw(8)}, {IndexMinute, raw(39)},
	}
	if len(got) != len(want) {
		t.Fatalf("other date: %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("other date, write %d: %v, want %v", i, got[i], want[i])
		}
	}
}
