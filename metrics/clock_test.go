package metrics

import (
	"io"
	"log/slog"
	"testing"
	"time"

	"github.com/brutella/can"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/testutil"

	"github.com/thomashoell/stiebel_exporter/stiebel"
)

// clockWrite builds the write with which sender broadcasts a value of its clock to receiver.
func clockWrite(e *Exporter, sender, receiver, index uint16, value int) {
	e.HandleFrame(stiebel.WriteFrame(sender, receiver, index, uint16(value)<<8))
}

// The exporter runs on UTC, the manager shows Central European Time.
func TestManagerClockOffsetTimezone(t *testing.T) {
	reg := prometheus.NewRegistry()
	e, err := New(reg, &fakeBus{}, slog.New(slog.NewTextHandler(io.Discard, nil)),
		WithManagerLocation(time.FixedZone("CET", 3600)))
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 6, 7, 37, 59, 0, time.UTC)
	e.clock.now = func() time.Time { return now }

	clockWrite(e, stiebel.Manager, stiebel.ClockGroup, stiebel.IndexMinute, 29)
	now = now.Add(2 * time.Second)
	for _, f := range []struct {
		index uint16
		value int
	}{
		{stiebel.IndexMinute, 29}, {stiebel.IndexHour, 8}, {stiebel.IndexDay, 6}, {stiebel.IndexMonth, 12},
		{stiebel.IndexYear, 26},
	} {
		clockWrite(e, stiebel.Manager, stiebel.ClockGroup, f.index, f.value)
	}
	now = now.Add(58 * time.Second)
	clockWrite(e, stiebel.Manager, stiebel.ClockGroup, stiebel.IndexMinute, 30)

	// 08:30 CET at 07:38:59 UTC: 8 min 59 s behind, not an hour ahead
	want := -(8*time.Minute + 59*time.Second)
	if got, ok := e.ManagerClockOffset(); !ok || got != want {
		t.Errorf("ManagerClockOffset() = %v, %v, want %v", got, ok, want)
	}
	if got := e.ManagerClockUpdated(); !got.Equal(now) {
		t.Errorf("ManagerClockUpdated() = %v, want %v", got, now)
	}
}

func TestManagerClockOffset(t *testing.T) {
	e, reg := newTestExporter(t, &fakeBus{})
	now := time.Date(2026, 12, 6, 8, 37, 59, 0, time.Local)
	e.clock.now = func() time.Time { return now }

	// the manager is 8 min 59 s behind: its minute changes at second 59 of the system minute
	clockWrite(e, stiebel.Manager, stiebel.ClockGroup, stiebel.IndexMinute, 29)
	now = now.Add(2 * time.Second)
	for _, f := range []struct {
		index uint16
		value int
	}{
		{stiebel.IndexMinute, 29}, {stiebel.IndexHour, 8}, {stiebel.IndexDay, 6}, {stiebel.IndexMonth, 12},
		{stiebel.IndexYear, 26},
	} {
		clockWrite(e, stiebel.Manager, stiebel.ClockGroup, f.index, f.value)
	}
	if n, err := testutil.GatherAndCount(reg, "stiebel_manager_clock_offset_seconds"); err != nil || n != 0 {
		t.Fatalf("%d series before the first minute change, %v", n, err)
	}
	if _, ok := e.ManagerClockOffset(); ok {
		t.Error("offset known before the first minute change")
	}

	now = now.Add(58 * time.Second) // 08:38:59
	// the same value to the control panel and values of other senders don't count
	clockWrite(e, stiebel.Manager, 0x100, stiebel.IndexMinute, 45)
	clockWrite(e, stiebel.Heizmodul, stiebel.ClockGroup, stiebel.IndexMinute, 45)
	clockWrite(e, stiebel.Manager, stiebel.ClockGroup, stiebel.IndexMinute, 30)

	want := -(8*time.Minute + 59*time.Second)
	if got := testutil.ToFloat64(e.clock.offset.WithLabelValues()); got != want.Seconds() {
		t.Errorf("stiebel_manager_clock_offset_seconds = %v, want %v", got, want.Seconds())
	}
	if got, ok := e.ManagerClockOffset(); !ok || got != want {
		t.Errorf("ManagerClockOffset() = %v, %v, want %v", got, ok, want)
	}
}

// Frames as logged on the bus (2026-12-22): the tests above encode the group address themselves and would not notice
// a wrong one.
func TestManagerClockRecordedFrames(t *testing.T) {
	e, _ := newTestExporter(t, &fakeBus{})
	now := time.Date(2026, 12, 22, 11, 18, 4, 0, time.Local)
	e.clock.now = func() time.Time { return now }
	broadcast := func(data ...byte) {
		frm := can.Frame{ID: 0x480, Length: 7}
		copy(frm.Data[:], data)
		e.HandleFrame(frm)
	}

	broadcast(0xA0, 0x79, 0xFA, 0x01, 0x26, 18, 0) // MINUTE
	broadcast(0xA0, 0x79, 0xFA, 0x01, 0x25, 11, 0) // STUNDE
	broadcast(0xA0, 0x79, 0xFA, 0x01, 0x22, 22, 0) // TAG
	broadcast(0xA0, 0x79, 0xFA, 0x01, 0x23, 12, 0) // MONAT
	broadcast(0xA0, 0x79, 0xFA, 0x01, 0x24, 26, 0) // JAHR
	now = now.Add(time.Minute)
	broadcast(0xA0, 0x79, 0xFA, 0x01, 0x26, 19, 0)

	if got, ok := e.ManagerClockOffset(); !ok || got != -4*time.Second {
		t.Errorf("ManagerClockOffset() = %v, %v, want -4s", got, ok)
	}
}
