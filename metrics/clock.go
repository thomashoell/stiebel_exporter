package metrics

import (
	"encoding/binary"
	"time"

	"github.com/prometheus/client_golang/prometheus"

	"github.com/thomashoell/stiebel_exporter/stiebel"
)

// managerClock exports how far the clock of the manager is off. Like the control values it is taken from writes
// the exporter only observes: the manager broadcasts its time (stiebel.ClockTracker). The series only exists once
// a change of the minute and a block with the date were seen, a few minutes after a start at the latest.
type managerClock struct {
	tracker *stiebel.ClockTracker
	now     func() time.Time
	offset  *prometheus.GaugeVec
}

func newManagerClock() *managerClock {
	return &managerClock{
		// the manager shows wall time, by default taken as local time (WithManagerLocation)
		tracker: stiebel.NewClockTracker(time.Local),
		now:     time.Now,
		offset: gaugeVec("manager_clock_offset_seconds",
			"Clock of the manager minus the system clock of the exporter, negative if the manager is behind. "+
				"Derived from the time the manager broadcasts, updated at every change of its minute, good to "+
				"about a second. The manager's time is read in the time zone given with -manager-timezone."),
	}
}

// handleWrite takes the time the manager broadcasts to the clock group.
func (c *managerClock) handleWrite(sender uint16, msg stiebel.Message) {
	if sender != stiebel.Manager || msg.Receiver != stiebel.ClockGroup || len(msg.Value) != 2 {
		return
	}
	// the clock indexes are little endian
	value := int(binary.LittleEndian.Uint16(msg.Value))
	if offset, ok := c.tracker.Observe(msg.Index, value, c.now()); ok {
		c.offset.WithLabelValues().Set(offset.Seconds())
	}
}

// ManagerClockOffset returns the offset of the manager's clock to the system clock (manager minus system); false
// as long as it is unknown.
func (e *Exporter) ManagerClockOffset() (time.Duration, bool) {
	return e.clock.tracker.Offset()
}

// ManagerClockUpdated returns when the offset of the manager's clock was last derived from its broadcasts; zero
// as long as it is unknown.
func (e *Exporter) ManagerClockUpdated() time.Time {
	return e.clock.tracker.Updated()
}
