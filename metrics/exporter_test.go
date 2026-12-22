package metrics

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/brutella/can"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/testutil"
	"github.com/prometheus/common/expfmt"

	"github.com/thomashoell/stiebel_exporter/stiebel"
)

// fakeBus records published frames and fails the first failures calls.
type fakeBus struct {
	mu       sync.Mutex
	frames   []can.Frame
	failures int
	calls    int
}

func (b *fakeBus) Publish(frm can.Frame) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.calls++
	if b.calls <= b.failures {
		return errors.New("bus busy")
	}
	b.frames = append(b.frames, frm)
	return nil
}

func newTestExporter(t *testing.T, bus stiebel.Publisher) (*Exporter, *prometheus.Registry) {
	t.Helper()
	reg := prometheus.NewRegistry()
	e, err := New(reg, bus, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	e.requestGap = 0
	e.publishBackoff = time.Millisecond
	return e, reg
}

// response builds a response frame of sender to the exporter for index with the raw value v.
func response(sender uint16, index uint16, v uint16) can.Frame {
	return responseTo(stiebel.PC, sender, index, v)
}

// responseTo builds a response frame of sender to receiver for index with the raw value v.
func responseTo(receiver, sender uint16, index uint16, v uint16) can.Frame {
	data, err := stiebel.ResponseData(receiver, &stiebel.ElsterReading{Index: index, Type: stiebel.TypeNone},
		float64(int16(v)))
	if err != nil {
		panic(err)
	}
	return can.Frame{ID: uint32(sender), Length: 8, Data: data}
}

func TestHandleFrame(t *testing.T) {
	tests := []struct {
		name   string
		sender uint16
		index  uint16
		value  uint16
		metric string
		want   string
	}{
		{"return temperature", stiebel.Kessel, 0x0016, 215, "stiebel_return_temperature_celsius", `stiebel_return_temperature_celsius{sensor="manager"} 21.5`},
		{"flow temperature", stiebel.Kessel, 0x01D6, 300, "stiebel_flow_temperature_celsius", `stiebel_flow_temperature_celsius{sensor="manager"} 30`},
		{"negative outdoor temperature", stiebel.Kessel, 0x000C, 0xFFF6, "stiebel_outdoor_temperature_celsius", "stiebel_outdoor_temperature_celsius -1"},
		{"tank temperature", stiebel.Kessel, 0x000E, 482, "stiebel_tank_temperature_celsius", "stiebel_tank_temperature_celsius 48.2"},
		{"electrical power water day Wh", stiebel.Kessel, 0x091A, 512, "stiebel_electrical_power_consumption_watt_hours",
			`stiebel_electrical_power_consumption_watt_hours{component="water",magnitude="WH",time_frame="day"} 512`},
		{"electrical power heat total MWh", stiebel.Kessel, 0x0921, 7, "stiebel_electrical_power_consumption_watt_hours",
			`stiebel_electrical_power_consumption_watt_hours{component="heat",magnitude="MWH",time_frame="total"} 7e+06`},
		{"heat WE1 water total kWh", stiebel.Kessel, 0x092C, 123, "stiebel_heat_produced_watt_hours",
			`stiebel_heat_produced_watt_hours{component="water",heat_generator="1",magnitude="kWH",time_frame="total"} 123000`},
		{"heat WE1 heat total MWh", stiebel.Kessel, 0x0931, 39, "stiebel_heat_produced_watt_hours",
			`stiebel_heat_produced_watt_hours{component="heat",heat_generator="1",magnitude="MWH",time_frame="total"} 3.9e+07`},
		{"heat WE2 from boiler", stiebel.Kessel, 0x0923, 2, "stiebel_heat_produced_watt_hours",
			`stiebel_heat_produced_watt_hours{component="water",heat_generator="2",magnitude="kWH",time_frame="day"} 2000`},
		{"heat WE2 from heater", stiebel.Heizmodul, 0x0926, 17, "stiebel_heat_produced_watt_hours",
			`stiebel_heat_produced_watt_hours{component="heat",heat_generator="2",magnitude="WH",time_frame="day"} 17`},
		{"compressor modulation", stiebel.Heizmodul, 0x063D, 76, "stiebel_compressor_modulation_percent", "stiebel_compressor_modulation_percent 76"},
		{"compressor running", stiebel.Heizmodul, 0x07A8, 0x0018, "stiebel_compressor_running", "stiebel_compressor_running 1"},
		{"compressor standing still", stiebel.Heizmodul, 0x07A8, 0x0008, "stiebel_compressor_running", "stiebel_compressor_running 0"},
		{"compressor during defrost", stiebel.Heizmodul, 0x07A8, 0x0108, "stiebel_compressor_running", "stiebel_compressor_running 0"},
		{"defrost", stiebel.Heizmodul, 0x07A8, 0x0118, "stiebel_heater_defrost_active", "stiebel_heater_defrost_active 1"},
		{"no booster heater", stiebel.Heizmodul, 0x07A8, 0x0018, "stiebel_booster_heater_stages", "stiebel_booster_heater_stages 0"},
		{"booster heater 1 element", stiebel.Heizmodul, 0x07A8, 0x0048, "stiebel_booster_heater_stages", "stiebel_booster_heater_stages 1"},
		{"booster heater 2 elements", stiebel.Heizmodul, 0x07A8, 0x0088, "stiebel_booster_heater_stages", "stiebel_booster_heater_stages 2"},
		{"booster heater 3 elements", stiebel.Heizmodul, 0x07A8, 0x00C8, "stiebel_booster_heater_stages", "stiebel_booster_heater_stages 3"},
		{"no defrost", stiebel.Heizmodul, 0x07A8, 0x0018, "stiebel_heater_defrost_active", "stiebel_heater_defrost_active 0"},
		{"hot gas temperature", stiebel.Heizmodul, 0x0265, 652, "stiebel_heater_hot_gas_temperature_celsius", "stiebel_heater_hot_gas_temperature_celsius 65.2"},
		{"heating flow set point", stiebel.Kessel, 0x0002, 324, "stiebel_heating_flow_setpoint_celsius", "stiebel_heating_flow_setpoint_celsius 32.4"},
		{"tank set point", stiebel.Kessel, 0x0003, 480, "stiebel_tank_setpoint_celsius", "stiebel_tank_setpoint_celsius 48"},
		{"tank comfort set point", stiebel.Kessel, 0x0013, 480, "stiebel_tank_comfort_setpoint_celsius", "stiebel_tank_comfort_setpoint_celsius 48"},
		{"tank eco set point", stiebel.Kessel, 0x0A06, 470, "stiebel_tank_eco_setpoint_celsius", "stiebel_tank_eco_setpoint_celsius 47"},
		{"room comfort set point", stiebel.Kessel, 0x0005, 220, "stiebel_room_comfort_setpoint_celsius", "stiebel_room_comfort_setpoint_celsius 22"},
		{"operating mode", stiebel.Kessel, 0x0112, 0x0300, "stiebel_operating_mode", `stiebel_operating_mode{mode="Komfortbetrieb"} 768`},
		{"unknown operating mode", stiebel.Kessel, 0x0112, 0x0900, "stiebel_operating_mode", `stiebel_operating_mode{mode="unknown"} 2304`},
		{"heater flow temperature", stiebel.Heizmodul, 0x0822, 308, "stiebel_flow_temperature_celsius", `stiebel_flow_temperature_celsius{sensor="heat_pump"} 30.8`},
		{"heating pressure", stiebel.Kessel, 0x0674, 159, "stiebel_heating_pressure_bar", "stiebel_heating_pressure_bar 1.59"},
		{"flow rate", stiebel.Kessel, 0x0673, 1250, "stiebel_heating_flow_rate_liters_per_minute", "stiebel_heating_flow_rate_liters_per_minute 12.5"},
		{"inverter voltage", gatewayID, 0x06B1, 2245, "stiebel_inverter_voltage_volts", "stiebel_inverter_voltage_volts 224.5"},
		{"inverter input current", gatewayID, 0x06B2, 105, "stiebel_inverter_input_current_amperes", "stiebel_inverter_input_current_amperes 10.5"},
		{"compressor frequency", gatewayID, 0x06EB, 54, "stiebel_compressor_frequency_hertz", `stiebel_compressor_frequency_hertz{value="actual"} 54`},
		{"fan frequency", gatewayID, 0xC283, 11, "stiebel_heater_fan_frequency_hertz", `stiebel_heater_fan_frequency_hertz{value="setpoint"} 11`},
		{"evaporator temperature", gatewayID, 0x07A9, 0xFFFD, "stiebel_refrigerant_temperature_celsius", `stiebel_refrigerant_temperature_celsius{sensor="evaporator"} -0.3`},
		{"oil sump temperature", gatewayID, 0x0A39, 952, "stiebel_compressor_oil_sump_temperature_celsius", "stiebel_compressor_oil_sump_temperature_celsius 95.2"},
		{"compressor hours heating", gatewayID, 0x07FC, 17149, "stiebel_operating_time_seconds", `stiebel_operating_time_seconds{component="compressor",mode="heating"} 6.17364e+07`},
		{"booster heater hours", gatewayID, 0x0805, 330, "stiebel_operating_time_seconds", `stiebel_operating_time_seconds{component="booster_heater",mode="stage_1_2"} 1.188e+06`},
		{"compressor current", stiebel.Heizmodul, 0x06B4, 82, "stiebel_compressor_current_amperes", "stiebel_compressor_current_amperes 8.2"},
		{"expansion valve", stiebel.Heizmodul, 0x07CA, 284, "stiebel_expansion_valve_opening_percent", `stiebel_expansion_valve_opening_percent{value="actual"} 28.4`},
		{"superheat set point", stiebel.Heizmodul, 0x07F3, 64, "stiebel_superheat_kelvin", `stiebel_superheat_kelvin{value="setpoint"} 6.4`},
		{"negative superheat", stiebel.Heizmodul, 0x07F4, 0xFF16, "stiebel_superheat_kelvin", `stiebel_superheat_kelvin{value="actual"} -23.4`},
		{"inverter housing", stiebel.Heizmodul, 0xC1E6, 387, "stiebel_inverter_temperature_celsius", `stiebel_inverter_temperature_celsius{sensor="housing"} 38.7`},
		{"heater return temperature", stiebel.Heizmodul, 0x0823, 252, "stiebel_return_temperature_celsius", `stiebel_return_temperature_celsius{sensor="heat_pump"} 25.2`},
		{"fan speed", stiebel.Heizmodul, 0x0833, 76, "stiebel_heater_fan_speed_percent", "stiebel_heater_fan_speed_percent 76"},
		{"heating cycle", stiebel.Heizmodul, 0x0061, 512, "stiebel_heating_cycle_active", "stiebel_heating_cycle_active 1"},
		{"heating cycle with other bit", stiebel.Heizmodul, 0x0061, 768, "stiebel_heating_cycle_active", "stiebel_heating_cycle_active 1"},
		{"no heating cycle", stiebel.Heizmodul, 0x0061, 256, "stiebel_heating_cycle_active", "stiebel_heating_cycle_active 0"},
		{"high pressure", stiebel.Heizmodul, 0x07A6, 1861, "stiebel_heater_high_pressure_bar", "stiebel_heater_high_pressure_bar 18.61"},
		{"low pressure", stiebel.Heizmodul, 0x07A7, 697, "stiebel_heater_low_pressure_bar", "stiebel_heater_low_pressure_bar 6.97"},
		{"hot water charging", stiebel.Kessel, 0x01D2, 0x0251, "stiebel_hot_water_charging", "stiebel_hot_water_charging 1"},    // little endian: 0x5102
		{"no hot water charging", stiebel.Kessel, 0x01D2, 0x0211, "stiebel_hot_water_charging", "stiebel_hot_water_charging 0"}, // little endian: 0x1102
		{"defrosts", stiebel.Heizmodul, 0x0806, 7898, "stiebel_heater_defrosts", "stiebel_heater_defrosts 7898"},
		{"last defrost duration", stiebel.Heizmodul, 0x0807, 173, "stiebel_heater_last_defrost_duration_seconds", "stiebel_heater_last_defrost_duration_seconds 173"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			e, reg := newTestExporter(t, &fakeBus{})
			e.HandleFrame(response(tt.sender, tt.index, tt.value))

			got, err := testutil.CollectAndFormat(reg, expfmt.TypeTextPlain, tt.metric)
			if err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(string(got), tt.want+"\n") {
				t.Errorf("expected %q in\n%s", tt.want, got)
			}
		})
	}
}

func TestHandleFrameIgnored(t *testing.T) {
	tests := []struct {
		name string
		frm  can.Frame
		// responses counts responses of known units
		responses float64
	}{
		{"request", stiebel.RequestFrame(stiebel.PC, stiebel.Kessel, 0x000C), 0},
		{"short frame", can.Frame{ID: uint32(stiebel.Kessel), Length: 2, Data: [8]byte{0xD2, 0x00}}, 0},
		{"unknown sender", response(stiebel.Mischermodul, 0x000C, 100), 0},
		{"manager", response(stiebel.Manager, 0x0016, 100), 1},
		{"unknown index", response(stiebel.Kessel, 0xFFFF, 100), 1},
		{"index not exported", response(stiebel.Kessel, 0x0002, 100), 1},
		{"no value", response(stiebel.Kessel, 0x000C, 0x8000), 1},
		{"index exported by another unit", response(stiebel.Heizmodul, 0x000C, 100), 1},
		// polled by the exporter: only the answers to the exporter count
		{"polled index answered to the manager", responseTo(stiebel.Manager, stiebel.Kessel, 0x000C, 100), 1},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			e, reg := newTestExporter(t, &fakeBus{})
			e.HandleFrame(tt.frm)

			got, err := testutil.GatherAndCount(reg,
				"stiebel_outdoor_temperature_celsius",
				"stiebel_heater_hot_gas_temperature_celsius")
			if err != nil {
				t.Fatal(err)
			}
			// gauges without labels always exist; their value must not have changed
			if v := testutil.ToFloat64(e.gauges.outdoorTemperature); v != 0 || got != 2 {
				t.Errorf("outdoor temperature changed to %v", v)
			}
			if v := testutil.ToFloat64(e.gauges.returnTemperature.WithLabelValues(sensorManager)); v != 0 {
				t.Errorf("return temperature changed to %v", v)
			}

			var responses float64
			for _, u := range []string{"manager", "heater", "0x480"} {
				responses += testutil.ToFloat64(e.responses.WithLabelValues(u))
			}
			if responses != tt.responses {
				t.Errorf("counted %v responses, want %v", responses, tt.responses)
			}
		})
	}
}

func TestResponsesAreCounted(t *testing.T) {
	e, _ := newTestExporter(t, &fakeBus{})
	before := time.Now().Unix()

	e.HandleFrame(response(stiebel.Kessel, 0x000C, 100))
	e.HandleFrame(response(stiebel.Kessel, 0x000E, 100))
	e.HandleFrame(response(stiebel.Heizmodul, 0x0265, 100))

	if v := testutil.ToFloat64(e.responses.WithLabelValues("manager")); v != 2 {
		t.Errorf("manager responses = %v, want 2", v)
	}
	if v := testutil.ToFloat64(e.responses.WithLabelValues("heater")); v != 1 {
		t.Errorf("heater responses = %v, want 1", v)
	}
	if v := testutil.ToFloat64(e.lastResponse.WithLabelValues("manager")); v < float64(before) {
		t.Errorf("last response timestamp %v is before %v", v, before)
	}
}

func TestPoll(t *testing.T) {
	bus := &fakeBus{}
	e, _ := newTestExporter(t, bus)
	e.Poll(context.Background())

	type request struct{ receiver, index uint16 }
	var got []request
	for _, frm := range bus.frames {
		if frm.ID != uint32(stiebel.PC) {
			t.Errorf("request sent with ID %X, want %X", frm.ID, stiebel.PC)
		}
		msg, err := stiebel.ParseMessage(frm.Data[:])
		if err != nil {
			t.Fatal(err)
		}
		if msg.Type != stiebel.Read {
			t.Errorf("message type %X, want Read", msg.Type)
		}
		got = append(got, request{msg.Receiver, msg.Index})
	}

	// the same requests as before the refactoring, in the same order
	var want []request
	for _, i := range []uint16{0x0016, 0x01D6, 0x000C, 0x000E, 0x0002, 0x0003, 0x0013, 0x0A06, 0x0005, 0x0112, 0x01D2} {
		want = append(want, request{stiebel.Kessel, i})
	}
	// heating pressure and volume flow (2026-12-07)
	want = append(want, request{stiebel.Kessel, 0x0674}, request{stiebel.Kessel, 0x0673})
	for i := uint16(0x091A); i <= 0x0921; i++ {
		want = append(want, request{stiebel.Kessel, i})
	}
	for i := uint16(0x092A); i <= 0x0931; i++ {
		want = append(want, request{stiebel.Kessel, i})
	}
	for i := uint16(0x0922); i <= 0x0929; i++ {
		want = append(want, request{stiebel.Heizmodul, i})
	}
	for _, i := range []uint16{0x063D, 0x07A8, 0x0265, 0x0822, 0x0823, 0x0833, 0x0061, 0x07A6, 0x07A7, 0x0806, 0x0807} {
		want = append(want, request{stiebel.Heizmodul, i})
	}
	// expansion valve, superheat, bypass valve, motor current and inverter (2026-11-30)
	for _, i := range []uint16{0x06B4, 0x07CA, 0x07F6, 0x07F3, 0x07F4, 0xC2C3, 0xC1E7, 0xC2C2, 0xC1E6} {
		want = append(want, request{stiebel.Heizmodul, i})
	}
	// process data, starts and operating hours from the gateway (2026-12-07)
	for _, i := range []uint16{
		0x06B1, 0x06B2, 0x06EB, 0x06EC, 0xC281, 0xC283, 0x06D9, 0x07A9, 0xC2BF, 0x0A39,
		0x071C, 0x071D, 0x07FC, 0x0802, 0x0808, 0x0259, 0x025A, 0x0805,
	} {
		want = append(want, request{gatewayID, i})
	}

	if len(got) != len(want) {
		t.Fatalf("got %d requests, want %d: %v", len(got), len(want), got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("request %d: got %+v, want %+v", i, got[i], want[i])
		}
	}
}

func TestPollRetriesFailedPublish(t *testing.T) {
	bus := &fakeBus{failures: publishRetries}
	e, _ := newTestExporter(t, bus)
	e.units = e.units[:1]
	e.units[0].polled = e.units[0].polled[:1]

	e.Poll(context.Background())

	if len(bus.frames) != 1 {
		t.Errorf("expected the request to succeed on the last retry, got %d frames", len(bus.frames))
	}
	if v := testutil.ToFloat64(e.publishErrors); v != 0 {
		t.Errorf("publish errors = %v, want 0", v)
	}
}

func TestPollCountsPublishErrors(t *testing.T) {
	bus := &fakeBus{failures: 1000}
	e, _ := newTestExporter(t, bus)
	e.units = e.units[:1]
	e.units[0].polled = e.units[0].polled[:2]

	e.Poll(context.Background())

	if v := testutil.ToFloat64(e.publishErrors); v != 2 {
		t.Errorf("publish errors = %v, want 2", v)
	}
	if want := 2 * (publishRetries + 1); bus.calls != want {
		t.Errorf("publish called %d times, want %d", bus.calls, want)
	}
}

func TestRunStopsWhenCanceled(t *testing.T) {
	bus := &fakeBus{}
	e, _ := newTestExporter(t, bus)

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		e.Run(ctx, time.Hour)
		close(done)
	}()

	// the first poll starts immediately
	deadline := time.After(5 * time.Second)
	for {
		bus.mu.Lock()
		n := len(bus.frames)
		bus.mu.Unlock()
		if n > 0 {
			break
		}
		select {
		case <-deadline:
			t.Fatal("no request was sent")
		case <-time.After(time.Millisecond):
		}
	}

	cancel()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("Run did not return after the context was canceled")
	}
}

func TestMetricNames(t *testing.T) {
	// the Grafana dashboards depend on these names
	_, reg := newTestExporter(t, &fakeBus{})

	mfs, err := reg.Gather()
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]bool{}
	for _, mf := range mfs {
		got[mf.GetName()] = true
	}
	for _, name := range []string{
		"stiebel_flow_temperature_celsius",
		"stiebel_return_temperature_celsius",
		"stiebel_outdoor_temperature_celsius",
		"stiebel_tank_temperature_celsius",
		"stiebel_heater_hot_gas_temperature_celsius",
		"stiebel_exporter_publish_errors_total",
	} {
		if !got[name] {
			t.Errorf("metric %s is missing", name)
		}
	}
}

func TestNewFailsOnDuplicateRegistration(t *testing.T) {
	reg := prometheus.NewRegistry()
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	if _, err := New(reg, &fakeBus{}, logger); err != nil {
		t.Fatal(err)
	}
	if _, err := New(reg, &fakeBus{}, logger); err == nil {
		t.Error("expected an error when registering the metrics twice")
	}
}

func TestTestMetrics(t *testing.T) {
	bus := &fakeBus{}
	reg := prometheus.NewRegistry()
	// 0x07A6 is a regular metric of the heater: test-polled only from the boiler and the manager, but its decoded
	// value from the heater is a test series too
	defer func(saved []uint16) { testIndexes = saved }(testIndexes)
	testIndexes = []uint16{0x0074, 0x07A6, 0x01DA}

	e, err := New(reg, bus, slog.New(slog.NewTextHandler(io.Discard, nil)), WithTestMetrics(time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	e.requestGap = 0

	// the regular poll doesn't request the test indexes
	e.Poll(context.Background())
	regular := len(bus.frames)

	e.PollTest(context.Background())
	// manager (0x180), heater, 0x480 and the gateway (0x514) are asked; 0x100 and 0x700 are only listened to
	if got, want := len(bus.frames)-regular, len(testIndexes)*4-1; got != want {
		t.Errorf("test poll sent %d requests, want %d", got, want)
	}

	e.HandleFrame(response(stiebel.Manager, 0x0074, 1))      // EVU_SPERRE_AKTIV, TypeNone
	e.HandleFrame(response(stiebel.Kessel, 0x07A6, 1861))    // ANZEIGE_HOCHDRUCK, TypeDecVal
	e.HandleFrame(response(stiebel.Heizmodul, 0x07A6, 1861)) // regular metric of the heater
	e.HandleFrame(response(stiebel.Kessel, 0x01DA, 0x8000))  // VOLUMENSTROM, no value
	e.HandleFrame(response(stiebel.Kessel, 0x000C, 100))     // regular metric

	got, err := testutil.CollectAndFormat(reg, expfmt.TypeTextPlain, "test_stiebel_register_value")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		`test_stiebel_register_value{index="0x0074",name="EVU_SPERRE_AKTIV",unit="0x480"} 1`,
		`test_stiebel_register_value{index="0x07A6",name="ANZEIGE_HOCHDRUCK",unit="manager"} 186.1`,
		`test_stiebel_register_value{index="0x07A6",name="ANZEIGE_HOCHDRUCK",unit="heater"} 186.1`,
	} {
		if !strings.Contains(string(got), want+"\n") {
			t.Errorf("expected %q in\n%s", want, got)
		}
	}
	if strings.Contains(string(got), "VOLUMENSTROM") || strings.Contains(string(got), "AUSSENTEMP") {
		t.Errorf("unexpected series in\n%s", got)
	}
	if v := testutil.ToFloat64(e.gauges.highPressure); v != 18.61 {
		t.Errorf("high pressure = %v, want 18.61 (regular metric must still be set)", v)
	}
	if v := testutil.ToFloat64(e.gauges.outdoorTemperature); v != 10 {
		t.Errorf("outdoor temperature = %v, want 10", v)
	}
}

func TestTestMetricsDisabled(t *testing.T) {
	bus := &fakeBus{}
	e, reg := newTestExporter(t, bus)

	e.PollTest(context.Background())
	if len(bus.frames) != 0 {
		t.Errorf("test poll without test metrics sent %d requests", len(bus.frames))
	}

	e.HandleFrame(response(stiebel.Manager, 0x0074, 1))
	if n, err := testutil.GatherAndCount(reg, "test_stiebel_register_value"); err != nil || n != 0 {
		t.Errorf("got %d test series, %v", n, err)
	}
}

func TestTestMetricsUnknownIndexAndTestUnit(t *testing.T) {
	defer func(saved []uint16) { testIndexes = saved }(testIndexes)
	testIndexes = []uint16{0xFE09} // not in the Elster table
	reg := prometheus.NewRegistry()
	e, err := New(reg, &fakeBus{}, slog.New(slog.NewTextHandler(io.Discard, nil)), WithTestMetrics(time.Minute))
	if err != nil {
		t.Fatal(err)
	}

	// 0x700 only exists as unit with test metrics; its responses to the manager are picked up as well
	e.HandleFrame(responseTo(stiebel.Manager, stiebel.Fremdgeraet, 0xFE09, 215))

	got, err := testutil.CollectAndFormat(reg, expfmt.TypeTextPlain, "test_stiebel_register_value")
	if err != nil {
		t.Fatal(err)
	}
	if want := `test_stiebel_register_value{index="0xFE09",name="",unit="0x700"} 215`; !strings.Contains(string(got), want+"\n") {
		t.Errorf("expected %q in\n%s", want, got)
	}
}

func TestTestMetricsIgnoreAnswersToOthers(t *testing.T) {
	defer func(saved []uint16) { testIndexes = saved }(testIndexes)
	testIndexes = []uint16{0x0199} // SOFTWARE_NUMMER
	reg := prometheus.NewRegistry()
	e, err := New(reg, &fakeBus{}, slog.New(slog.NewTextHandler(io.Discard, nil)), WithTestMetrics(time.Minute))
	if err != nil {
		t.Fatal(err)
	}

	// the heat module answers the exporter 446 and the manager 70 (candump 2026-11-28)
	e.HandleFrame(response(stiebel.Heizmodul, 0x0199, 446))
	e.HandleFrame(responseTo(stiebel.Manager, stiebel.Heizmodul, 0x0199, 70))

	got, err := testutil.CollectAndFormat(reg, expfmt.TypeTextPlain, "test_stiebel_register_value")
	if err != nil {
		t.Fatal(err)
	}
	if want := `index="0x0199",name="SOFTWARE_NUMMER",unit="heater"} 446`; !strings.Contains(string(got), want+"\n") {
		t.Errorf("expected %q in\n%s", want, got)
	}
}

func TestTestIndexesAreUnique(t *testing.T) {
	seen := map[uint16]bool{}
	for _, index := range testIndexes {
		if seen[index] {
			t.Errorf("test index %04X is listed twice", index)
		}
		seen[index] = true
	}
}

func TestOperatingModeKeepsOnlyCurrentMode(t *testing.T) {
	e, reg := newTestExporter(t, &fakeBus{})
	e.HandleFrame(response(stiebel.Kessel, 0x0112, 0x0300)) // Komfortbetrieb
	e.HandleFrame(response(stiebel.Kessel, 0x0112, 0x0200)) // Programmbetrieb

	got, err := testutil.CollectAndFormat(reg, expfmt.TypeTextPlain, "stiebel_operating_mode")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(got), `stiebel_operating_mode{mode="Programmbetrieb"} 512`) || strings.Contains(string(got), "Komfortbetrieb") {
		t.Errorf("unexpected operating mode series:\n%s", got)
	}
}

func TestCompressorStarts(t *testing.T) {
	e, _ := newTestExporter(t, &fakeBus{})
	value := func() float64 { return testutil.ToFloat64(e.gauges.compressorStarts) }
	poll := func(high, low uint16) {
		e.HandleFrame(response(gatewayID, 0x071C, high))
		e.HandleFrame(response(gatewayID, 0x071D, low))
	}

	// the low part alone exports nothing
	e.HandleFrame(response(gatewayID, 0x071D, 567))
	if v := value(); v != 0 {
		t.Fatalf("starts = %v before the thousands", v)
	}
	poll(40, 950)
	if v := value(); v != 40950 {
		t.Fatalf("starts = %v, want 40950", v)
	}
	poll(40, 999)
	// carry read half way: thousands from after, rest from before (41999) and the other way round (40000)
	for _, p := range [][2]uint16{{41, 999}, {40, 0}} {
		poll(p[0], p[1])
		if v := value(); v != 40999 {
			t.Errorf("starts = %v after %v, want 40999", v, p)
		}
	}
	poll(41, 0)
	if v := value(); v != 41000 {
		t.Errorf("starts = %v, want 41000", v)
	}
	// a counter that really was reset is taken once it is read twice
	poll(0, 3)
	poll(0, 3)
	if v := value(); v != 3 {
		t.Errorf("starts = %v after a reset, want 3", v)
	}
}

// With another sender ID the requests go out with it, and only the responses addressed to it count for indexes the
// exporter polls (the manager answers 0x6A1 with D2 21, frame log 2026-12-22).
func TestSenderID(t *testing.T) {
	bus := &fakeBus{}
	reg := prometheus.NewRegistry()
	e, err := New(reg, bus, slog.New(slog.NewTextHandler(io.Discard, nil)), WithSenderID(0x6A1))
	if err != nil {
		t.Fatal(err)
	}
	e.requestGap = 0
	e.Poll(context.Background())
	if len(bus.frames) == 0 {
		t.Fatal("no requests")
	}
	for _, frm := range bus.frames {
		if frm.ID != 0x6A1 {
			t.Fatalf("request sent with ID 0x%X, want 0x6A1", frm.ID)
		}
	}

	e.HandleFrame(responseTo(stiebel.PC, stiebel.Kessel, 0x000C, 50)) // to 0x680: not ours
	if v := testutil.ToFloat64(e.gauges.outdoorTemperature); v != 0 {
		t.Errorf("outdoor temperature %v from a response to 0x680", v)
	}
	e.HandleFrame(responseTo(0x6A1, stiebel.Kessel, 0x000C, 47))
	if v := testutil.ToFloat64(e.gauges.outdoorTemperature); v != 4.7 {
		t.Errorf("outdoor temperature %v, want 4.7", v)
	}
}
