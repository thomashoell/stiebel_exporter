package metrics

import (
	"strings"
	"testing"

	"github.com/prometheus/client_golang/prometheus/testutil"
	"github.com/prometheus/common/expfmt"

	"github.com/thomashoell/stiebel_exporter/stiebel"
)

func TestControlValues(t *testing.T) {
	e, reg := newTestExporter(t, &fakeBus{})

	// unknown until the first write: no series
	if n, err := testutil.GatherAndCount(reg, "stiebel_compressor_switch_integral"); err != nil || n != 0 {
		t.Fatalf("%d series before the first write, %v", n, err)
	}

	for _, frm := range []struct{ sender, receiver, index, value uint16 }{
		{stiebel.Manager, stiebel.Heizmodul, 0x0917, 0xFC1D}, // -995
		{stiebel.Manager, stiebel.Heizmodul, 0x005F, 0x0200},
		{stiebel.Manager, stiebel.Heizmodul, 0x081D, 1},
		{stiebel.Heizmodul, stiebel.Manager, 0x07F2, 3},
		{stiebel.Kessel, stiebel.Heizmodul, 0x01D7, 345}, // HILFSKESSELSOLL, decimal value
	} {
		e.HandleFrame(stiebel.WriteFrame(frm.sender, frm.receiver, frm.index, frm.value))
	}

	got, err := testutil.CollectAndFormat(reg, expfmt.TypeTextPlain,
		"stiebel_compressor_switch_integral", "stiebel_heat_request", "stiebel_hot_water_request",
		"stiebel_heat_pump_state", "stiebel_heat_pump_flow_setpoint_celsius", "stiebel_control_last_write_timestamp_seconds")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"stiebel_compressor_switch_integral -995",
		"stiebel_heat_request 1",
		"stiebel_hot_water_request 1",
		"stiebel_heat_pump_state 3",
		"stiebel_heat_pump_flow_setpoint_celsius 34.5",
		`stiebel_control_last_write_timestamp_seconds{value="switch_integral"}`,
	} {
		if !strings.Contains(string(got), want) {
			t.Errorf("expected %q in\n%s", want, got)
		}
	}

	e.HandleFrame(stiebel.WriteFrame(stiebel.Manager, stiebel.Heizmodul, 0x005F, 0))
	if v := testutil.ToFloat64(e.controls.heatRequest.WithLabelValues()); v != 0 {
		t.Errorf("heat request = %v after SPEICHERBEDARF 0", v)
	}
}

func TestControlValuesIgnoreOtherWrites(t *testing.T) {
	e, reg := newTestExporter(t, &fakeBus{})
	for _, frm := range []struct{ sender, receiver, index uint16 }{
		{stiebel.Heizmodul, stiebel.Manager, 0x0917}, // other direction
		{stiebel.Manager, stiebel.Fremdgeraet, 0x0917},
		{stiebel.Manager, stiebel.Heizmodul, 0x0A36}, // not a control value
	} {
		e.HandleFrame(stiebel.WriteFrame(frm.sender, frm.receiver, frm.index, 1))
	}
	if n, err := testutil.GatherAndCount(reg, "stiebel_compressor_switch_integral",
		"stiebel_control_last_write_timestamp_seconds"); err != nil || n != 0 {
		t.Errorf("%d series from unrelated writes, %v", n, err)
	}
}
