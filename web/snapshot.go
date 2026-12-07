package web

import (
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/prometheus/client_golang/prometheus"
)

// Freshness limit: the exporter polls every 10 s by default, so a unit that hasn't answered for a minute is stale.
const staleAfter = time.Minute

// snapshot holds the current values of the registry, collected once per request.
type snapshot struct {
	now    time.Time
	gauges map[string]float64
	mode   string
	// energy sums the parts (magnitudes, heat generators) per metric and time frame, key "<metric>/<time_frame>"
	energy map[string]float64
	// lastResponse is the time of the last response per unit (manager, heater)
	lastResponse map[string]time.Time
	// test holds the experimental test values (-test-metrics), key "<unit>/<index>"
	test map[string]float64
}

func collect(g prometheus.Gatherer, now time.Time) (*snapshot, error) {
	mfs, err := g.Gather()
	if err != nil {
		return nil, fmt.Errorf("gather metrics: %w", err)
	}
	s := &snapshot{
		now:          now,
		gauges:       map[string]float64{},
		energy:       map[string]float64{},
		lastResponse: map[string]time.Time{},
		test:         map[string]float64{},
	}
	for _, mf := range mfs {
		name := mf.GetName()
		for _, m := range mf.GetMetric() {
			if m.GetGauge() == nil {
				continue
			}
			v := m.GetGauge().GetValue()
			labels := map[string]string{}
			for _, l := range m.GetLabel() {
				labels[l.GetName()] = l.GetValue()
			}
			switch name {
			case "stiebel_operating_mode":
				s.mode = labels["mode"]
			case "stiebel_electrical_power_consumption_watt_hours", "stiebel_heat_produced_watt_hours":
				s.energy[name+"/"+labels["time_frame"]] += v
			case "test_stiebel_register_value":
				s.test[labels["unit"]+"/"+labels["index"]] = v
			case "stiebel_exporter_last_response_timestamp_seconds":
				sec, frac := math.Modf(v)
				s.lastResponse[labels["unit"]] = time.Unix(int64(sec), int64(frac*1e9))
			default:
				switch {
				case len(labels) == 0:
					s.gauges[name] = v
				case len(labels) == 1:
					// one label (sensor, value): key "<metric>/<label value>"
					for _, lv := range labels {
						s.gauges[name+"/"+lv] = v
					}
				}
			}
		}
	}
	return s, nil
}

// answered reports whether the unit has answered at least once; before that its gauges are 0 and meaningless.
func (s *snapshot) answered(unit string) bool {
	_, ok := s.lastResponse[unit]
	return ok
}

// gauge returns the value of an unlabeled gauge of the unit, or of a gauge with one label as "<metric>/<value>".
func (s *snapshot) gauge(unit, name string) (float64, bool) {
	if !s.answered(unit) {
		return 0, false
	}
	v, ok := s.gauges[name]
	return v, ok
}

func (s *snapshot) energyOf(metric, timeFrame string) (float64, bool) {
	if !s.answered("manager") {
		return 0, false
	}
	v, ok := s.energy[metric+"/"+timeFrame]
	return v, ok
}

// tankSetpoint is the effective hot water set point: the Eco one in Eco-Betrieb, the Komfort one otherwise.
// In Programmbetrieb the WPM switches by its time program, which isn't visible on the bus – Komfort is shown then.
func (s *snapshot) tankSetpoint() (float64, bool) {
	if s.mode == "Eco-Betrieb" {
		return s.gauge("manager", "stiebel_tank_eco_setpoint_celsius")
	}
	return s.gauge("manager", "stiebel_tank_comfort_setpoint_celsius")
}

// number formats v with German decimal separator.
// number formats v the German way: decimal comma, thousands separated by dots (8.075).
func number(v float64, decimals int) string {
	s := strconv.FormatFloat(v, 'f', decimals, 64)
	sign := ""
	if strings.HasPrefix(s, "-") {
		sign, s = "-", s[1:]
		if strings.Trim(s, "0.") == "" {
			sign = "" // rounded to zero: no "-0,0"
		}
	}
	integer, fraction, hasFraction := strings.Cut(s, ".")
	var b strings.Builder
	for i, digit := range integer {
		if i > 0 && (len(integer)-i)%3 == 0 {
			b.WriteByte('.')
		}
		b.WriteRune(digit)
	}
	if hasFraction {
		return sign + b.String() + "," + fraction
	}
	return sign + b.String()
}

// testValue returns a test value of the unit divided by divisor (the raw register value is scaled by 10 or 100).
func (s *snapshot) testValue(unit, index string, divisor float64) (float64, bool) {
	if !s.answered(unit) {
		return 0, false
	}
	v, ok := s.test[unit+"/"+index]
	return v / divisor, ok
}

func celsius(v float64) (string, string) { return number(v, 1) + " °C", "" }
func kelvin(v float64) (string, string)  { return number(v, 1) + " K", "" }
func ampere(v float64) (string, string)  { return number(v, 1) + " A", "" }
func factor(v float64) (string, string)  { return number(v, 2), "" }

// percent1 formats an opening in percent with one decimal like the control panel.
func percent1(v float64) (string, string) { return number(v, 1) + " %", "" }
func bar(v float64) (string, string)      { return number(v, 1) + " bar", "" }
func percent(v float64) (string, string)  { return number(v, 0) + " %", "" }
func count(v float64) (string, string)    { return number(v, 0), "" }

// pressure formats the heating pressure; outside 1.3–2.5 bar it is a warning (expansion vessel pre-charge 1.2 bar,
// safety valve 3 bar).
func pressure(v float64) (string, string) {
	state := "on"
	if v < 1.3 || v > 2.5 {
		state = "warn"
	}
	return number(v, 2) + " bar", state
}

func litersPerMinute(v float64) (string, string) { return number(v, 1) + " l/min", "" }

func energy(wh float64) (string, string) {
	if wh >= 1e6 {
		return number(wh/1e6, 2) + " MWh", ""
	}
	return number(wh/1e3, 1) + " kWh", ""
}

func duration(seconds float64) (string, string) {
	s := int(math.Round(seconds))
	return fmt.Sprintf("%d:%02d min", s/60, s%60), ""
}

func stages(v float64) (string, string) {
	if v == 0 {
		return "aus", "off"
	}
	return number(v, 0) + " von 3", "heat"
}

func yesNo(v float64) (string, string) {
	if v != 0 {
		return "ja", "on"
	}
	return "nein", "off"
}

// compressor states, see compressorState
const (
	compressorStopped = 0
	compressorRunning = 1
	compressorDefrost = 2
)

func compressorText(v float64) (string, string) {
	switch v {
	case compressorDefrost:
		return "Abtauung", "on" // normal operation, not a problem
	case compressorRunning:
		return "läuft", "on"
	default:
		return "steht", "off"
	}
}

func (s *snapshot) compressorState() (float64, bool) {
	running, ok := s.gauge("heater", "stiebel_compressor_running")
	if !ok {
		return 0, false
	}
	if defrost, _ := s.gauge("heater", "stiebel_heater_defrost_active"); defrost != 0 {
		return compressorDefrost, true
	}
	if running != 0 {
		return compressorRunning, true
	}
	return compressorStopped, true
}

// age returns the seconds since the last response of the unit.
func (s *snapshot) age(unit string) (float64, bool) {
	t, ok := s.lastResponse[unit]
	if !ok {
		return 0, false
	}
	return s.now.Sub(t).Seconds(), true
}

// clockOffset formats the offset of the manager's clock (manager minus system clock); a minute or more is a
// warning.
func clockOffset(seconds float64) (string, string) {
	s := int(math.Round(math.Abs(seconds)))
	if s < 2 {
		return "genau", "on"
	}
	direction := "vor"
	if seconds < 0 {
		direction = "nach"
	}
	state := "on"
	if s >= 60 {
		state = "warn"
	}
	switch {
	case s < 60:
		return fmt.Sprintf("%d s %s", s, direction), state
	case s < 3600:
		return fmt.Sprintf("%d min %d s %s", s/60, s%60, direction), state
	default:
		return fmt.Sprintf("%d h %d min %s", s/3600, s%3600/60, direction), state
	}
}

func ageText(seconds float64) (string, string) {
	state := "on"
	if seconds > staleAfter.Seconds() {
		state = "warn"
	}
	switch {
	case seconds < 60:
		return fmt.Sprintf("vor %d s", int(math.Max(seconds, 0))), state
	case seconds < 3600:
		return fmt.Sprintf("vor %d min", int(seconds/60)), state
	default:
		return fmt.Sprintf("vor %d h", int(seconds/3600)), state
	}
}
