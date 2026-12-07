package metrics

import (
	"math"
	"math/bits"
	"slices"

	"github.com/prometheus/client_golang/prometheus"

	"github.com/thomashoell/stiebel_exporter/stiebel"
)

// Metric names and labels are used by the Grafana dashboards, keep them stable.
const (
	namespace = "stiebel"

	// label values
	day   = "day"
	total = "total"
	wh    = "WH"
	kwh   = "kWH"
	mwh   = "MWH"
	water = "water"
	heat  = "heat"
	we1   = "1"
	we2   = "2"

	// sensor of the flow and return temperatures
	sensorManager  = "manager"
	sensorHeatPump = "heat_pump"
)

// gauges holds the metrics with values read from the heat pump.
type gauges struct {
	// flowTemperature and returnTemperature have the label sensor: where the value is measured
	flowTemperature         *prometheus.GaugeVec
	returnTemperature       *prometheus.GaugeVec
	outdoorTemperature      prometheus.Gauge
	tankTemperature         prometheus.Gauge
	hotGasTemperature       prometheus.Gauge
	electricalPowerConsumed *prometheus.GaugeVec
	heatProduced            *prometheus.GaugeVec
	compressorModulation    prometheus.Gauge
	compressorRunning       prometheus.Gauge
	boosterHeaterStages     prometheus.Gauge

	heatingFlowSetpoint prometheus.Gauge
	tankSetpoint        prometheus.Gauge
	tankComfortSetpoint prometheus.Gauge
	tankEcoSetpoint     prometheus.Gauge
	roomComfortSetpoint prometheus.Gauge
	operatingMode       *prometheus.GaugeVec
	fanSpeed            prometheus.Gauge
	heatingCycleActive  prometheus.Gauge
	defrostActive       prometheus.Gauge
	highPressure        prometheus.Gauge
	lowPressure         prometheus.Gauge
	hotWaterCharging    prometheus.Gauge
	defrosts            prometheus.Gauge
	lastDefrostDuration prometheus.Gauge

	// expansion valve, superheat control and inverter (heat pump analysis menu of the panel, docs/heat-pump-registers.md)
	compressorCurrent   prometheus.Gauge
	heatingPressure     prometheus.Gauge
	flowRate            prometheus.Gauge
	expansionValve      *prometheus.GaugeVec
	superheat           *prometheus.GaugeVec
	bypassValve         prometheus.Gauge
	inverterTemperature *prometheus.GaugeVec

	// process data, operating hours and starts as the panel shows them (Info › Wärmepumpe, read from 0x514)
	inverterVoltage        prometheus.Gauge
	inverterInputCurrent   prometheus.Gauge
	compressorFrequency    *prometheus.GaugeVec
	fanFrequency           *prometheus.GaugeVec
	refrigerantTemperature *prometheus.GaugeVec
	oilSumpTemperature     prometheus.Gauge
	operatingTime          *prometheus.GaugeVec
	compressorStarts       prometheus.Gauge
}

func newGauges() *gauges {
	return &gauges{
		flowTemperature: prometheus.NewGaugeVec(prometheus.GaugeOpts{
			Namespace: namespace,
			Name:      "flow_temperature_celsius",
			Help: "Flow temperature of the heating water by sensor: manager = heating circuit, sensor of the heat " +
				"pump manager (WPVORLAUFIST) – the value the heating curve controls against " +
				"stiebel_heating_flow_setpoint_celsius; heat_pump = sensor inside the heat pump " +
				"(VORLAUFISTTEMP_WP_IWS), about 0.5 K higher while the compressor runs and several K lower while it " +
				"stands still (no flow, the sensor cools down).",
		}, []string{"sensor"}),
		returnTemperature: prometheus.NewGaugeVec(prometheus.GaugeOpts{
			Namespace: namespace,
			Name:      "return_temperature_celsius",
			Help: "Return temperature of the heating water by sensor: manager = heating circuit, sensor of the heat " +
				"pump manager (RUECKLAUFISTTEMP); heat_pump = sensor inside the heat pump (RUECKLAUFISTTEMP_WP_IWS), " +
				"about 1 K lower while the compressor runs.",
		}, []string{"sensor"}),
		outdoorTemperature: prometheus.NewGauge(prometheus.GaugeOpts{
			Namespace: namespace,
			Name:      "outdoor_temperature_celsius",
			Help:      "Temperature measured by the external sensor.",
		}),
		tankTemperature: prometheus.NewGauge(prometheus.GaugeOpts{
			Namespace: namespace,
			Name:      "tank_temperature_celsius",
			Help:      "Temperature of the water in the hot water tank (SPEICHERISTTEMP).",
		}),
		hotGasTemperature: prometheus.NewGauge(prometheus.GaugeOpts{
			Namespace: namespace,
			Subsystem: "heater",
			Name:      "hot_gas_temperature_celsius",
			Help:      "Hot gas temperature.",
		}),
		electricalPowerConsumed: prometheus.NewGaugeVec(prometheus.GaugeOpts{
			Namespace: namespace,
			Name:      "electrical_power_consumption_watt_hours",
			Help:      "The total amount of electrical power consumed.",
		}, []string{"time_frame", "magnitude", "component"}),
		heatProduced: prometheus.NewGaugeVec(prometheus.GaugeOpts{
			Namespace: namespace,
			Name:      "heat_produced_watt_hours",
			Help:      "The total amount of heat generated.",
		}, []string{"time_frame", "magnitude", "component", "heat_generator"}),
		compressorModulation: prometheus.NewGauge(prometheus.GaugeOpts{
			Namespace: namespace,
			Name:      "compressor_modulation_percent",
			Help: "Modulation of the inverter compressor in percent (SOLLDREHZAHL_VERDICHTER_2): 0 while it stands " +
				"still (also at the start of a defrost), otherwise from the lowest stage (~28) to 100.",
		}),
		compressorRunning: prometheus.NewGauge(prometheus.GaugeOpts{
			Namespace: namespace,
			Name:      "compressor_running",
			Help:      "1 while the compressor runs (bit 0x10 of VERDICHTER), including the reverse-cycle part of a defrost.",
		}),
		boosterHeaterStages: prometheus.NewGauge(prometheus.GaugeOpts{
			Namespace: namespace,
			Name:      "booster_heater_stages",
			Help: "Number of active electric heating elements of the booster heater (bits 0x40/0x80 of VERDICHTER as " +
				"a 2-bit count, 0-3; one element per phase, ~2.9 kW each on the reference device).",
		}),

		heatingFlowSetpoint: prometheus.NewGauge(prometheus.GaugeOpts{
			Namespace: namespace,
			Name:      "heating_flow_setpoint_celsius",
			Help:      "Set point of the heating flow temperature (KESSELSOLLTEMP), from the heating curve.",
		}),
		tankSetpoint: prometheus.NewGauge(prometheus.GaugeOpts{
			Namespace: namespace,
			Name:      "tank_setpoint_celsius",
			Help: "Hot water set point as reported in SPEICHERSOLLTEMP; not the effective one, it keeps the Komfort " +
				"value in Eco-Betrieb.",
		}),
		tankComfortSetpoint: prometheus.NewGauge(prometheus.GaugeOpts{
			Namespace: namespace,
			Name:      "tank_comfort_setpoint_celsius",
			Help:      "Hot water set point of Komfortbetrieb (EINSTELL_SPEICHERSOLLTEMP).",
		}),
		tankEcoSetpoint: prometheus.NewGauge(prometheus.GaugeOpts{
			Namespace: namespace,
			Name:      "tank_eco_setpoint_celsius",
			Help:      "Hot water set point of Eco-Betrieb (EINSTELL_SPEICHERSOLLTEMP2).",
		}),
		roomComfortSetpoint: prometheus.NewGauge(prometheus.GaugeOpts{
			Namespace: namespace,
			Name:      "room_comfort_setpoint_celsius",
			Help:      "Room temperature set point for comfort (day) mode (RAUMSOLLTEMP_I).",
		}),
		operatingMode: prometheus.NewGaugeVec(prometheus.GaugeOpts{
			Namespace: namespace,
			Name:      "operating_mode",
			Help:      "Operating mode selected with the program switch (PROGRAMMSCHALTER); the value is the raw code.",
		}, []string{"mode"}),
		fanSpeed: prometheus.NewGauge(prometheus.GaugeOpts{
			Namespace: namespace,
			Subsystem: "heater",
			Name:      "fan_speed_percent",
			Help:      "Speed of the evaporator fan in percent (LUEFTERDREHZAHL).",
		}),
		heatingCycleActive: prometheus.NewGauge(prometheus.GaugeOpts{
			Namespace: namespace,
			Name:      "heating_cycle_active",
			Help: "1 from the start of the compressor to its stop, including the defrosts in between (bit 0x0200 " +
				"of ABTAUUNGAKTIV), 0 while the compressor stands still.",
		}),
		defrostActive: prometheus.NewGauge(prometheus.GaugeOpts{
			Namespace: namespace,
			Subsystem: "heater",
			Name:      "defrost_active",
			Help:      "1 while the evaporator is defrosted (bit 0x100 of VERDICHTER), 0 otherwise.",
		}),
		highPressure: prometheus.NewGauge(prometheus.GaugeOpts{
			Namespace: namespace,
			Subsystem: "heater",
			Name:      "high_pressure_bar",
			Help:      "High pressure of the refrigerant circuit (ANZEIGE_HOCHDRUCK).",
		}),
		lowPressure: prometheus.NewGauge(prometheus.GaugeOpts{
			Namespace: namespace,
			Subsystem: "heater",
			Name:      "low_pressure_bar",
			Help:      "Low pressure of the refrigerant circuit (ANZEIGE_NIEDERDRUCK).",
		}),
		hotWaterCharging: prometheus.NewGauge(prometheus.GaugeOpts{
			Namespace: namespace,
			Name:      "hot_water_charging",
			Help:      "1 while the hot water tank is charged (bit 0x4000 of PUMPENSTATUS), 0 otherwise.",
		}),
		defrosts: prometheus.NewGauge(prometheus.GaugeOpts{
			Namespace: namespace,
			Subsystem: "heater",
			Name:      "defrosts",
			Help:      "Number of defrosts as counted by the heat pump (STARTS_ABTAUUNG).",
		}),
		lastDefrostDuration: prometheus.NewGauge(prometheus.GaugeOpts{
			Namespace: namespace,
			Subsystem: "heater",
			Name:      "last_defrost_duration_seconds",
			Help:      "Duration of the last defrost (ZEITDAUER_LETZTE_ABTAUUNG); the unit is assumed to be seconds.",
		}),
		heatingPressure: prometheus.NewGauge(prometheus.GaugeOpts{
			Namespace: namespace,
			Name:      "heating_pressure_bar",
			Help: "Water pressure of the heating circuit (0x0674 of the manager, panel: Heizungsdruck; matches the " +
				"manometer).",
		}),
		flowRate: prometheus.NewGauge(prometheus.GaugeOpts{
			Namespace: namespace,
			Name:      "heating_flow_rate_liters_per_minute",
			Help:      "Volume flow of the heating circuit (0x0673 of the manager, panel: Volumenstrom).",
		}),
		compressorCurrent: prometheus.NewGauge(prometheus.GaugeOpts{
			Namespace: namespace,
			Name:      "compressor_current_amperes",
			Help:      "Current of the compressor motor, measured by the inverter (0x06B4, panel: Strom Motor).",
		}),
		expansionValve: prometheus.NewGaugeVec(prometheus.GaugeOpts{
			Namespace: namespace,
			Name:      "expansion_valve_opening_percent",
			Help: "Opening of the electronic expansion valve (EXV) by value: actual = EXV_OEFFNUNGSGRAD (0x07CA), " +
				"pilot = the opening the controller expects for the operating point (VORSTEUER_OEFFNUNGSGRAD, 0x07F6).",
		}, []string{"value"}),
		superheat: prometheus.NewGaugeVec(prometheus.GaugeOpts{
			Namespace: namespace,
			Name:      "superheat_kelvin",
			Help: "Superheat of the refrigerant at the evaporator outlet by value: setpoint = SOLLWERT_UEBERHITZUNG " +
				"(0x07F3), actual = ISTWERT_UEBERHITZUNG_VERDAMPFER (0x07F4). Meaningless during defrosts.",
		}, []string{"value"}),
		bypassValve: prometheus.NewGauge(prometheus.GaugeOpts{
			Namespace: namespace,
			Name:      "bypass_valve_opening_percent",
			Help:      "Opening of the bypass valve in the refrigerant circuit (0xC2C3, panel: Öffnungsgrad Bypassventil).",
		}),
		inverterTemperature: prometheus.NewGaugeVec(prometheus.GaugeOpts{
			Namespace: namespace,
			Name:      "inverter_temperature_celsius",
			Help: "Temperatures in the inverter of the outdoor unit by sensor: compressor_stage = heat sink of the " +
				"compressor power stage (0xC1E7), fan_stage = power stage of the fan motor (0xC2C2), housing = air " +
				"inside the inverter housing (0xC1E6), not the outdoor temperature.",
		}, []string{"sensor"}),
		inverterVoltage: prometheus.NewGauge(prometheus.GaugeOpts{
			Namespace: namespace,
			Name:      "inverter_voltage_volts",
			Help:      "Supply voltage of the inverter of the outdoor unit (0x06B1, panel: Spannung Inverter).",
		}),
		inverterInputCurrent: prometheus.NewGauge(prometheus.GaugeOpts{
			Namespace: namespace,
			Name:      "inverter_input_current_amperes",
			Help: "Input current of the inverter (0x06B2, panel: Strom Inverter); voltage × input current is the " +
				"electrical power of the outdoor unit. stiebel_compressor_current_amperes is the motor current.",
		}),
		compressorFrequency: prometheus.NewGaugeVec(prometheus.GaugeOpts{
			Namespace: namespace,
			Name:      "compressor_frequency_hertz",
			Help: "Speed of the compressor as inverter frequency by value: actual (0x06EB, panel: Istdrehzahl " +
				"Verdichter), setpoint (0x06EC, panel: Solldrehzahl Verdichter).",
		}, []string{"value"}),
		fanFrequency: prometheus.NewGaugeVec(prometheus.GaugeOpts{
			Namespace: namespace,
			Subsystem: "heater",
			Name:      "fan_frequency_hertz",
			Help: "Speed of the fan by value: actual (0xC281, panel: Istdrehzahl Lüfter), setpoint (0xC283, panel: " +
				"Solldrehzahl Lüfter).",
		}, []string{"value"}),
		refrigerantTemperature: prometheus.NewGaugeVec(prometheus.GaugeOpts{
			Namespace: namespace,
			Name:      "refrigerant_temperature_celsius",
			Help: "Temperatures in the refrigerant circuit by sensor: suction_gas = suction gas of the compressor " +
				"(0x06D9), evaporator = evaporator (0x07A9), evaporator_inlet = evaporator inlet (0xC2BF).",
		}, []string{"sensor"}),
		oilSumpTemperature: prometheus.NewGauge(prometheus.GaugeOpts{
			Namespace: namespace,
			Name:      "compressor_oil_sump_temperature_celsius",
			Help:      "Oil sump temperature of the compressor (0x0A39, panel: Ölsumpftemperatur).",
		}),
		operatingTime: prometheus.NewGaugeVec(prometheus.GaugeOpts{
			Namespace: namespace,
			Name:      "operating_time_seconds",
			Help: "Operating time as counted by the heat pump in whole hours (panel: Info › Wärmepumpe › Laufzeit), " +
				"in seconds, by component " +
				"and mode: compressor heating (0x07FC), hot_water (0x0802), defrost (0x0808); booster_heater " +
				"stage_1 (NHZ 1, 0x0259), stage_2 (NHZ 2, 0x025A), stage_1_2 (NHZ 1/2, 0x0805).",
		}, []string{"component", "mode"}),
		compressorStarts: prometheus.NewGauge(prometheus.GaugeOpts{
			Namespace: namespace,
			Name:      "compressor_starts",
			Help: "Compressor starts as counted by the heat pump (0x071C thousands + 0x071D, panel: Info › " +
				"Wärmepumpe › Starts).",
		}),
	}
}

func (g *gauges) collectors() []prometheus.Collector {
	return []prometheus.Collector{
		g.flowTemperature,
		g.returnTemperature,
		g.outdoorTemperature,
		g.tankTemperature,
		g.hotGasTemperature,
		g.electricalPowerConsumed,
		g.heatProduced,
		g.compressorModulation,
		g.compressorRunning,
		g.boosterHeaterStages,
		g.heatingFlowSetpoint,
		g.tankSetpoint,
		g.tankComfortSetpoint,
		g.tankEcoSetpoint,
		g.roomComfortSetpoint,
		g.operatingMode,
		g.fanSpeed,
		g.heatingCycleActive,
		g.defrostActive,
		g.highPressure,
		g.lowPressure,
		g.hotWaterCharging,
		g.defrosts,
		g.lastDefrostDuration,
		g.compressorCurrent,
		g.inverterVoltage,
		g.inverterInputCurrent,
		g.compressorFrequency,
		g.fanFrequency,
		g.refrigerantTemperature,
		g.oilSumpTemperature,
		g.operatingTime,
		g.compressorStarts,
		g.heatingPressure,
		g.flowRate,
		g.expansionValve,
		g.superheat,
		g.bypassValve,
		g.inverterTemperature,
	}
}

// setter stores a decoded value in a metric.
type setter func(float64)

func set(g prometheus.Gauge) setter {
	return g.Set
}

// energyParts describes four consecutive Elster indexes that together make up an energy value:
// the Wh and kWh of the current day and the kWh and MWh of the total. Each part is exported in Wh.
var energyParts = []struct {
	timeFrame, magnitude string
	factor               float64
}{
	{day, wh, 1},
	{day, kwh, 1e3},
	{total, kwh, 1e3},
	{total, mwh, 1e6},
}

// energyIndexes returns the setters for the eight consecutive Elster indexes starting at first:
// four for hot water, followed by four for heating. extraLabels are appended to the label values.
func energyIndexes(first uint16, vec *prometheus.GaugeVec, extraLabels ...string) []indexSetter {
	setters := make([]indexSetter, 0, 2*len(energyParts))
	index := first
	for _, component := range []string{water, heat} {
		for _, part := range energyParts {
			labels := append([]string{part.timeFrame, part.magnitude, component}, extraLabels...)
			g := vec.WithLabelValues(labels...)
			factor := part.factor
			setters = append(setters, indexSetter{index, func(v float64) { g.Set(v * factor) }})
			index++
		}
	}
	return setters
}

type indexSetter struct {
	index uint16
	set   setter
}

// unit is a bus participant whose values are exported.
type unit struct {
	name string
	id   uint16
	// polled lists the Elster indexes requested from this unit in every poll cycle.
	polled []uint16
	// setters maps the Elster indexes in responses of this unit to metrics. Responses to indexes that are
	// not polled are exported too, e.g. if another participant (ComfortSoft) requested them; for polled indexes
	// only the responses to the exporter count (see requests).
	setters map[uint16]setter
	// testPolled lists the test indexes requested from this unit, see testIndexes.
	testPolled []uint16
}

func newUnits(g *gauges) []*unit {
	// 0x180 ("Kessel" in the Elster table) is the heat pump manager (WPM3); it also answers as 0x480
	wpm := newUnit("manager", stiebel.Kessel)
	wpm.add(true,
		indexSetter{0x0016, set(g.returnTemperature.WithLabelValues(sensorManager))}, // RUECKLAUFISTTEMP
		indexSetter{0x01D6, set(g.flowTemperature.WithLabelValues(sensorManager))},   // WPVORLAUFIST
		indexSetter{0x000C, set(g.outdoorTemperature)},                               // AUSSENTEMP
		indexSetter{0x000E, set(g.tankTemperature)},                                  // SPEICHERISTTEMP
	)
	wpm.add(true,
		indexSetter{0x0002, set(g.heatingFlowSetpoint)},         // KESSELSOLLTEMP
		indexSetter{0x0003, set(g.tankSetpoint)},                // SPEICHERSOLLTEMP
		indexSetter{0x0013, set(g.tankComfortSetpoint)},         // EINSTELL_SPEICHERSOLLTEMP
		indexSetter{0x0A06, set(g.tankEcoSetpoint)},             // EINSTELL_SPEICHERSOLLTEMP2
		indexSetter{0x0005, set(g.roomComfortSetpoint)},         // RAUMSOLLTEMP_I
		indexSetter{0x0112, setOperatingMode(g.operatingMode)},  // PROGRAMMSCHALTER
		indexSetter{0x01D2, setBit(g.hotWaterCharging, 0x4000)}, // PUMPENSTATUS
	)
	// heating pressure and volume flow, as the control panel shows them (Info › Anlage › Heizung, 2026-12-07)
	wpm.add(true,
		indexSetter{0x0674, setDivided(g.heatingPressure, 100)}, // TEST_OBJEKT_51
		indexSetter{0x0673, setDivided(g.flowRate, 100)},        // TEST_OBJEKT_50
	)
	wpm.add(true, energyIndexes(0x091A, g.electricalPowerConsumed)...) // EL_AUFNAHMELEISTUNG_*
	wpm.add(false, energyIndexes(0x0922, g.heatProduced, we2)...)      // WAERMEERTRAG_2WE_* (polled from the heater)
	wpm.add(true, energyIndexes(0x092A, g.heatProduced, we1)...)       // WAERMEERTRAG_*

	heater := newUnit("heater", stiebel.Heizmodul)
	heater.add(true, energyIndexes(0x0922, g.heatProduced, we2)...) // WAERMEERTRAG_2WE_* (booster heater)
	heater.add(true,
		// SOLLDREHZAHL_VERDICHTER_2; ISTDREHZAHL_VERDICHTER_1/2 (0x063E/0x063F) are not the compressor speed on a
		// WPM, see docs/heat-pump-registers.md
		indexSetter{0x063D, set(g.compressorModulation)},
		// VERDICHTER, bit field: 0x10 = compressor running, 0x40/0x80 = number of heating elements, 0x100 = defrost
		indexSetter{0x07A8, setAll(
			setBit(g.compressorRunning, 0x0010),
			setBits(g.boosterHeaterStages, 0x00C0),
			setBit(g.defrostActive, 0x0100),
		)},
		indexSetter{0x0265, set(g.hotGasTemperature)}, // HEISSGAS_TEMP
	)
	heater.add(true,
		indexSetter{0x0822, set(g.flowTemperature.WithLabelValues(sensorHeatPump))},   // VORLAUFISTTEMP_WP_IWS
		indexSetter{0x0823, set(g.returnTemperature.WithLabelValues(sensorHeatPump))}, // RUECKLAUFISTTEMP_WP_IWS
		indexSetter{0x0833, set(g.fanSpeed)},                                          // LUEFTERDREHZAHL
		indexSetter{0x0061, setBit(g.heatingCycleActive, 0x0200)},                     // ABTAUUNGAKTIV
		indexSetter{0x07A6, setDivided(g.highPressure, 10)},                           // ANZEIGE_HOCHDRUCK, decoded value is bar * 10
		indexSetter{0x07A7, setDivided(g.lowPressure, 10)},                            // ANZEIGE_NIEDERDRUCK, decoded value is bar * 10
		indexSetter{0x0806, set(g.defrosts)},                                          // STARTS_ABTAUUNG
		indexSetter{0x0807, set(g.lastDefrostDuration)},                               // ZEITDAUER_LETZTE_ABTAUUNG
	)
	// expansion valve, superheat and inverter; the raw values are scaled by 10 (verified against the panel)
	heater.add(true,
		indexSetter{0x06B4, setDivided(g.compressorCurrent, 10)},
		indexSetter{0x07CA, setDivided(g.expansionValve.WithLabelValues("actual"), 10)},
		indexSetter{0x07F6, setDivided(g.expansionValve.WithLabelValues("pilot"), 10)},
		indexSetter{0x07F3, setDivided(g.superheat.WithLabelValues("setpoint"), 10)},
		indexSetter{0x07F4, setDivided(g.superheat.WithLabelValues("actual"), 10)},
		indexSetter{0xC2C3, setDivided(g.bypassValve, 10)},
		indexSetter{0xC1E7, setDivided(g.inverterTemperature.WithLabelValues("compressor_stage"), 10)},
		indexSetter{0xC2C2, setDivided(g.inverterTemperature.WithLabelValues("fan_stage"), 10)},
		indexSetter{0xC1E6, setDivided(g.inverterTemperature.WithLabelValues("housing"), 10)},
	)

	// 0x480 is the second address of the manager; it is not polled for regular metrics, only for test values
	manager480 := newUnit("0x480", stiebel.Manager)

	// 0x514 is the gateway of the manager the control panel reads the menu Info › Wärmepumpe from: it answers
	// values the manager polls anyway and forwards the others to the heat module (frame log 2026-12-07). Its
	// counters differ from the heat module's own (e.g. 0x0802: 3959 h here and on the panel, 4157 at 0x500).
	gateway := newUnit("gateway", gatewayID)
	starts := &splitCounter{g: g.compressorStarts}
	// the panel counts whole hours, exported in seconds (base unit); perHour is the decoded value of one hour
	hours := func(component, mode string, perHour float64) setter {
		return setDivided(g.operatingTime.WithLabelValues(component, mode), perHour/secondsPerHour)
	}
	gateway.add(true,
		indexSetter{0x06B1, setDivided(g.inverterVoltage, 10)},
		indexSetter{0x06B2, setDivided(g.inverterInputCurrent, 10)},
		indexSetter{0x06EB, set(g.compressorFrequency.WithLabelValues("actual"))},
		indexSetter{0x06EC, set(g.compressorFrequency.WithLabelValues("setpoint"))},
		indexSetter{0xC281, set(g.fanFrequency.WithLabelValues("actual"))},
		indexSetter{0xC283, set(g.fanFrequency.WithLabelValues("setpoint"))},
		indexSetter{0x06D9, setDivided(g.refrigerantTemperature.WithLabelValues("suction_gas"), 10)},
		indexSetter{0x07A9, setDivided(g.refrigerantTemperature.WithLabelValues("evaporator"), 10)},
		indexSetter{0xC2BF, setDivided(g.refrigerantTemperature.WithLabelValues("evaporator_inlet"), 10)},
		indexSetter{0x0A39, setDivided(g.oilSumpTemperature, 10)},
	)
	gateway.add(true,
		indexSetter{0x071C, starts.setHigh}, // thousands
		indexSetter{0x071D, starts.setLow},
		// LZ_VERD_1_HEIZBETRIEB is TypeMilVal in the table: the decoded value is the hours / 1000
		indexSetter{0x07FC, hours("compressor", "heating", 0.001)},
		indexSetter{0x0802, hours("compressor", "hot_water", 1)},
		indexSetter{0x0808, hours("compressor", "defrost", 1)},
		indexSetter{0x0259, hours("booster_heater", "stage_1", 1)},
		indexSetter{0x025A, hours("booster_heater", "stage_2", 1)},
		indexSetter{0x0805, hours("booster_heater", "stage_1_2", 1)},
	)

	return []*unit{wpm, heater, manager480, gateway}
}

// secondsPerHour converts the operating hours of the heat pump to seconds.
const secondsPerHour = 3600

// gatewayID is the CAN ID of the manager's gateway (see newUnits).
const gatewayID uint16 = 0x514

// splitCounter combines a counter the heat pump sends in two registers, thousands and the rest. The two are read
// one after the other, so at a carry (…999 → …000) one of them can be from before and the other from after it.
// A value is exported when it rises by less than maxCounterStep from the last one; any other value (a drop, or a
// jump by about 1000) only counts once it is read twice in a row.
type splitCounter struct {
	g                prometheus.Gauge
	high             float64
	haveHigh         bool
	last, pending    float64
	known, isPending bool
}

// maxCounterStep is the largest plausible rise of a split counter between two polls.
const maxCounterStep = 100

func (c *splitCounter) setHigh(v float64) {
	c.high, c.haveHigh = v, true
}

func (c *splitCounter) setLow(v float64) {
	if !c.haveHigh {
		return
	}
	v += c.high * 1000
	if c.known && (v < c.last || v-c.last >= maxCounterStep) && (!c.isPending || c.pending != v) {
		c.pending, c.isPending = v, true
		return
	}
	c.last, c.known, c.isPending = v, true, false
	c.g.Set(v)
}

// setBit sets g to 1 if the bit in mask is set in the 16 bit register value, to 0 otherwise.
func setBit(g prometheus.Gauge, mask uint16) setter {
	return func(v float64) {
		if uint16(int16(v))&mask != 0 { //nolint:gosec // the decoded value is a 16 bit register
			g.Set(1)
		} else {
			g.Set(0)
		}
	}
}

// setAll passes the value to all setters, for registers with several metrics (bit fields).
func setAll(setters ...setter) setter {
	return func(v float64) {
		for _, s := range setters {
			s(v)
		}
	}
}

// setBits sets g to the bits in mask of the 16 bit register value, shifted down to start at bit 0.
func setBits(g prometheus.Gauge, mask uint16) setter {
	shift := bits.TrailingZeros16(mask)
	return func(v float64) {
		g.Set(float64(uint16(int16(v)) & mask >> shift)) //nolint:gosec // the decoded value is a 16 bit register
	}
}

// setDivided sets g to the value divided by divisor, rounded to 3 decimals to hide floating point artifacts.
func setDivided(g prometheus.Gauge, divisor float64) setter {
	return func(v float64) { g.Set(math.Round(v/divisor*1000) / 1000) }
}

// setOperatingMode exports the raw operating mode code with its name as label; only the current mode has a series.
func setOperatingMode(vec *prometheus.GaugeVec) setter {
	return func(v float64) {
		code := uint16(int16(v)) //nolint:gosec // the decoded value is a 16 bit register
		mode, ok := stiebel.OperatingModeName(code)
		if !ok {
			mode = "unknown"
		}
		vec.Reset()
		vec.WithLabelValues(mode).Set(v)
	}
}

func newUnit(name string, id uint16) *unit {
	return &unit{name: name, id: id, setters: map[uint16]setter{}}
}

// add registers setters for responses of the unit; with poll, their indexes are requested in every poll cycle.
func (u *unit) add(poll bool, setters ...indexSetter) {
	for _, s := range setters {
		u.setters[s.index] = s.set
		if poll {
			u.polled = append(u.polled, s.index)
		}
	}
}

// requests reports whether the exporter requests index from this unit itself (regular or test poll).
func (u *unit) requests(index uint16) bool {
	return slices.Contains(u.polled, index) || slices.Contains(u.testPolled, index)
}
