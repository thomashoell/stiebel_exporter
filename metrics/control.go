package metrics

import (
	"errors"
	"fmt"
	"log/slog"

	"github.com/prometheus/client_golang/prometheus"

	"github.com/thomashoell/stiebel_exporter/stiebel"
)

// Control values: the manager and the heat module tell each other how the heat pump is controlled by writing
// registers, which the exporter only observes (docs/heat-pump-registers.md, 2026-11-29/30). They are exported from
// those writes, not requested: a value is unknown (no series) until its first write after a start of the exporter,
// and some are written only when they change. stiebel_control_last_write_timestamp_seconds shows how fresh they are.

// controlKey identifies an observed write: who writes which index to whom.
type controlKey struct {
	sender, receiver, index uint16
}

type control struct {
	name string // label value of the timestamp metric
	set  setter
}

type controls struct {
	byKey map[controlKey]control

	switchIntegral   *prometheus.GaugeVec
	heatRequest      *prometheus.GaugeVec
	hotWaterRequest  *prometheus.GaugeVec
	heatPumpState    *prometheus.GaugeVec
	heatPumpSetpoint *prometheus.GaugeVec
	lastWrite        *prometheus.GaugeVec
}

// gaugeVec returns a gauge without labels whose series only exists once it has been set.
func gaugeVec(name, help string) *prometheus.GaugeVec {
	return prometheus.NewGaugeVec(prometheus.GaugeOpts{Namespace: namespace, Name: name, Help: help}, nil)
}

func newControls() *controls {
	c := &controls{
		switchIntegral: gaugeVec("compressor_switch_integral",
			"Start/stop integral of the manager (INTEGRAL_REGELABWEICHUNG_RELATIV, written to the heat module every "+
				"~10 s): falls while the compressor stands and starts it at about -1000, rises while it runs and "+
				"stops it at about +1000; 0 during hot water charges."),
		heatRequest: gaugeVec("heat_request",
			"1 while the manager requests heat from the heat module, for heating or hot water (bit 0x200 of "+
				"SPEICHERBEDARF, written every ~10 s)."),
		hotWaterRequest: gaugeVec("hot_water_request",
			"1 while the manager requests a hot water charge (LAUFZEIT_VERD_BEI_SPEICHERBEDARF); set about 3 min "+
				"before the charge starts. Written only when it changes."),
		heatPumpState: gaugeVec("heat_pump_state",
			"Operating state reported by the heat module (BETRIEBSART_WP), raw code: 0 = off, 1 = defrost, "+
				"3 = compressor running (heating and hot water), 6 = briefly before a start. Written only when it "+
				"changes."),
		heatPumpSetpoint: gaugeVec("heat_pump_flow_setpoint_celsius",
			"Flow temperature set point the manager sends to the heat module (HILFSKESSELSOLL, written every ~10 s)."),
		lastWrite: prometheus.NewGaugeVec(prometheus.GaugeOpts{
			Namespace: namespace,
			Subsystem: "control",
			Name:      "last_write_timestamp_seconds",
			Help:      "Unix time of the last observed write of a control value, by value.",
		}, []string{"value"}),
	}
	plain := func(vec *prometheus.GaugeVec) setter {
		return func(v float64) { vec.WithLabelValues().Set(v) }
	}
	bit := func(vec *prometheus.GaugeVec, mask uint16) setter {
		return func(v float64) {
			if uint16(int16(v))&mask != 0 { //nolint:gosec // the decoded value is a 16 bit register
				vec.WithLabelValues().Set(1)
			} else {
				vec.WithLabelValues().Set(0)
			}
		}
	}
	c.byKey = map[controlKey]control{
		{stiebel.Manager, stiebel.Heizmodul, 0x0917}: {"switch_integral", plain(c.switchIntegral)},
		{stiebel.Manager, stiebel.Heizmodul, 0x005F}: {"heat_request", bit(c.heatRequest, 0x0200)},
		{stiebel.Manager, stiebel.Heizmodul, 0x081D}: {"hot_water_request", plain(c.hotWaterRequest)},
		{stiebel.Heizmodul, stiebel.Manager, 0x07F2}: {"heat_pump_state", plain(c.heatPumpState)},
		{stiebel.Kessel, stiebel.Heizmodul, 0x01D7}:  {"heat_pump_flow_setpoint", plain(c.heatPumpSetpoint)},
	}
	return c
}

func (c *controls) collectors() []prometheus.Collector {
	return []prometheus.Collector{
		c.switchIntegral, c.heatRequest, c.hotWaterRequest, c.heatPumpState, c.heatPumpSetpoint, c.lastWrite,
	}
}

// handleWrite exports an observed write if it is a known control value.
func (c *controls) handleWrite(logger *slog.Logger, sender uint16, msg stiebel.Message) {
	ctl, ok := c.byKey[controlKey{sender, msg.Receiver, msg.Index}]
	if !ok {
		return
	}
	typ := stiebel.TypeNone
	if r := stiebel.Reading(msg.Index); r != nil {
		typ = r.Type
	}
	v, err := stiebel.DecodeFloat(msg.Value, typ)
	if errors.Is(err, stiebel.ErrNoValue) {
		return
	}
	if err != nil {
		logger.Warn("cannot decode control value", "value", ctl.name, "index", fmt.Sprintf("0x%04X", msg.Index),
			"error", err)
		return
	}
	ctl.set(v)
	c.lastWrite.WithLabelValues(ctl.name).SetToCurrentTime()
}
