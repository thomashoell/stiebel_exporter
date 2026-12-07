// Package web serves a small web UI with the current values of the heat pump. The values come from the Prometheus
// registry of the exporter, so the UI causes no additional requests on the CAN bus. With a ModeSetter, the UI can
// also change the operating mode, with a ClockSetter set the clock of the manager.
package web

import (
	"context"
	"embed"
	"encoding/json"
	"html/template"
	"io/fs"
	"log/slog"
	"mime"
	"net/http"
	"slices"
	"time"

	"github.com/prometheus/client_golang/prometheus"
)

//go:embed templates static
var content embed.FS

// Info describes the running exporter.
type Info struct {
	Version string
	Commit  string
}

// ModeSetter changes the operating mode of the heat pump.
type ModeSetter interface {
	// OperatingModes returns the names of the operating modes that may be set.
	OperatingModes() []string
	// SetOperatingMode sets the operating mode and returns the name read back from the heat pump.
	SetOperatingMode(ctx context.Context, name string) (string, error)
}

// ClockSetter sets the clock of the manager to the system clock.
type ClockSetter interface {
	// SyncClock schedules the synchronization and returns the time at which the clock is set.
	SyncClock() (time.Time, error)
}

// setTimeout bounds a write including waiting for a running one; below the write timeout of the HTTP server.
const setTimeout = 12 * time.Second

// item is one value shown in the UI.
type item struct {
	key, label string
	get        func(s *snapshot) (float64, bool)
	format     func(float64) (text, state string)
}

type section struct {
	title string
	items []item
}

func gauge(unit, name string) func(*snapshot) (float64, bool) {
	return func(s *snapshot) (float64, bool) { return s.gauge(unit, name) }
}

func energyOf(metric, timeFrame string) func(*snapshot) (float64, bool) {
	return func(s *snapshot) (float64, bool) { return s.energyOf(metric, timeFrame) }
}

func testValue(unit, index string, divisor float64) func(*snapshot) (float64, bool) {
	return func(s *snapshot) (float64, bool) { return s.testValue(unit, index, divisor) }
}

func age(unit string) func(*snapshot) (float64, bool) {
	return func(s *snapshot) (float64, bool) { return s.age(unit) }
}

const (
	electrical = "stiebel_electrical_power_consumption_watt_hours"
	heat       = "stiebel_heat_produced_watt_hours"
)

// overview holds the values of the tiles at the top (see hero); they have no section of their own.
var overview = []item{
	{"outdoor", "Außentemperatur", gauge("manager", "stiebel_outdoor_temperature_celsius"), celsius},
	{"tank", "Warmwasser", gauge("manager", "stiebel_tank_temperature_celsius"), celsius},
	{"compressor", "Verdichter", (*snapshot).compressorState, compressorText},
	{"modulation", "Modulation", gauge("heater", "stiebel_compressor_modulation_percent"), percent},
	{"booster", "Heizstäbe", gauge("heater", "stiebel_booster_heater_stages"), stages},
}

// sections defines the cards below the tiles; the labels follow the Grafana dashboard.
var sections = []section{
	{"Heizkreis", []item{
		{"flow", "Vorlauf", gauge("manager", "stiebel_flow_temperature_celsius/manager"), celsius},
		{"return", "Rücklauf", gauge("manager", "stiebel_return_temperature_celsius/manager"), celsius},
		{"flow_setpoint", "Vorlauf-Soll", gauge("manager", "stiebel_heating_flow_setpoint_celsius"), celsius},
		{"room_setpoint", "Raum-Soll (Komfort)", gauge("manager", "stiebel_room_comfort_setpoint_celsius"), celsius},
		{"heating_pressure", "Heizungsdruck", gauge("manager", "stiebel_heating_pressure_bar"), pressure},
		{"flow_rate", "Volumenstrom", gauge("manager", "stiebel_heating_flow_rate_liters_per_minute"), litersPerMinute},
	}},
	{"Warmwasser", []item{
		{"tank_setpoint", "Soll (wirksam)", (*snapshot).tankSetpoint, celsius},
		{"tank_comfort", "Soll Komfort", gauge("manager", "stiebel_tank_comfort_setpoint_celsius"), celsius},
		{"tank_eco", "Soll Eco", gauge("manager", "stiebel_tank_eco_setpoint_celsius"), celsius},
		{"hot_water_charging", "Ladung aktiv", gauge("manager", "stiebel_hot_water_charging"), yesNo},
	}},
	{"Kältekreis", []item{
		{"cycle", "Heizzyklus", gauge("heater", "stiebel_heating_cycle_active"), yesNo},
		{"hot_gas", "Heißgas", gauge("heater", "stiebel_heater_hot_gas_temperature_celsius"), celsius},
		{"high_pressure", "Hochdruck", gauge("heater", "stiebel_heater_high_pressure_bar"), bar},
		{"low_pressure", "Niederdruck", gauge("heater", "stiebel_heater_low_pressure_bar"), bar},
		{"fan", "Lüfter", gauge("heater", "stiebel_heater_fan_speed_percent"), percent},
	}},
	{"Abtauung", []item{
		{"defrost", "Abtauung aktiv", gauge("heater", "stiebel_heater_defrost_active"), yesNo},
		{"defrosts", "Abtauungen gesamt", gauge("heater", "stiebel_heater_defrosts"), count},
		{"last_defrost", "Letzte Abtaudauer", gauge("heater", "stiebel_heater_last_defrost_duration_seconds"), duration},
	}},
	{"Energie", []item{
		{"electrical_day", "Strom heute", energyOf(electrical, "day"), energy},
		{"electrical_total", "Strom gesamt", energyOf(electrical, "total"), energy},
		{"heat_day", "Wärme heute", energyOf(heat, "day"), energy},
		{"heat_total", "Wärme gesamt", energyOf(heat, "total"), energy},
	}},
	{"Verbindung", []item{
		{"age_manager", "Manager (WPM)", age("manager"), ageText},
		{"age_heater", "Wärmepumpe", age("heater"), ageText},
		{"clock_offset", "Uhr des Managers", gauge("manager", "stiebel_manager_clock_offset_seconds"), clockOffset},
	}},
}

// analysis are the values of the heat pump analysis menu of the control panel (expansion valve, superheat
// control, inverter): regular metrics, except the control deviation and the controller factors, which are test
// values (-test-metrics, raw values scaled by 10 or 100; docs/heat-pump-registers.md, 2026-11-28).
var analysis = []section{
	{"Expansionsventil", []item{
		{"exv_opening", "Öffnungsgrad EXV", gauge("heater", "stiebel_expansion_valve_opening_percent/actual"), percent1},
		{"exv_pilot", "Vorsteuer-Öffnungsgrad", gauge("heater", "stiebel_expansion_valve_opening_percent/pilot"), percent1},
		{"bypass_opening", "Öffnungsgrad Bypassventil", gauge("heater", "stiebel_bypass_valve_opening_percent"), percent1},
	}},
	{"Überhitzung", []item{
		{"superheat_setpoint", "Soll", gauge("heater", "stiebel_superheat_kelvin/setpoint"), kelvin},
		{"superheat", "Ist (Verdampfer)", gauge("heater", "stiebel_superheat_kelvin/actual"), kelvin},
		{"superheat_deviation", "Regelabweichung", testValue("heater", "0x033D", 10), kelvin},
		{"exv_p", "P-Faktor", testValue("heater", "0x07F7", 100), factor},
		{"exv_i", "I-Faktor", testValue("heater", "0x07F8", 100), factor},
		{"exv_d", "D-Faktor", testValue("heater", "0x07F9", 100), factor},
	}},
	{"Inverter", []item{
		{"motor_current", "Strom Motor", gauge("heater", "stiebel_compressor_current_amperes"), ampere},
		{"inverter_compressor", "Endstufe Verdichter", gauge("heater", "stiebel_inverter_temperature_celsius/compressor_stage"), celsius},
		{"inverter_fan", "Endstufe Lüfter", gauge("heater", "stiebel_inverter_temperature_celsius/fan_stage"), celsius},
		{"inverter_ambient", "Inverter innen", gauge("heater", "stiebel_inverter_temperature_celsius/housing"), celsius},
	}},
}

// hints explain values in a tooltip; the analysis values carry the control panel's name in quotes. The inverter
// temperatures are interpreted from their behavior (docs/heat-pump-registers.md, 2026-11-29).
var hints = map[string]string{
	"clock_offset": "Abweichung der Uhr des Wärmepumpenmanagers von der Systemuhr des Exporters, abgeleitet aus der " +
		"Uhrzeit, die der Manager auf dem Bus verteilt. Nach ihr laufen Zeitprogramme und Tageszähler.",
	"exv_opening": "Öffnung des elektronischen Expansionsventils (EXV). Damit stellt der Regler die Überhitzung ein. " +
		"Bedienteil: „Öffnungsgrad EXV“.",
	"exv_pilot": "Vorsteuerwert: die Öffnung, die der Regler für den aktuellen Betriebspunkt erwartet; die " +
		"Überhitzungsregelung korrigiert davon ausgehend. Bedienteil: „Vorsteuer-Öffnungsgrad EXV“.",
	"bypass_opening": "Öffnung des Bypassventils im Kältekreis; die genaue Funktion ist nicht dokumentiert. " +
		"Bedienteil: „Öffnungsgrad Bypassventil“.",
	"superheat_setpoint": "Gewünschte Überhitzung: um so viel soll das Kältemittel am Verdampferaustritt wärmer " +
		"sein als seine Verdampfungstemperatur. Bedienteil: „Soll-Überhitzung“.",
	"superheat": "Gemessene Überhitzung am Verdampfer. Während einer Abtauung ohne Aussage (die Regelung ist dann " +
		"aus). Bedienteil: „Ist-Überhitzung-V“.",
	"superheat_deviation": "Ist minus Soll der Überhitzung. Bedienteil: „Regelabweichung“.",
	"exv_p":               "Proportionalanteil des Reglers für das Expansionsventil. Bedienteil: „P-Faktor“.",
	"exv_i":               "Integralanteil des Reglers für das Expansionsventil. Bedienteil: „I-Faktor“.",
	"exv_d":               "Differentialanteil des Reglers für das Expansionsventil. Bedienteil: „D-Faktor“.",
	"motor_current":       "Strom des Verdichtermotors, gemessen vom Inverter. Bedienteil: „Strom Motor“.",
	"inverter_compressor": "Kühlkörper der Leistungselektronik, die den Verdichtermotor antreibt; folgt dem " +
		"Motorstrom und kühlt bei Stillstand schnell ab. Bedienteil: „Temperatur INV-Verdichter“.",
	"inverter_fan": "Leistungselektronik des Lüftermotors – nicht die Luft am Lüfter. Kühlt ab, wenn der Lüfter " +
		"steht. Bedienteil: „Temperatur INV-Lüfter“.",
	"inverter_ambient": "Luft im Inverter-Gehäuse des Außengeräts, nicht die Außentemperatur. Steigt bei " +
		"Stillstand, weil der Lüfter dann nicht mehr kühlt. Bedienteil: „Umgebungstemperatur INV“.",
}

// value is the JSON representation of an item; Value is null without data.
type value struct {
	Value *float64 `json:"value"`
	Text  string   `json:"text"`
	State string   `json:"state,omitempty"`
}

func (it item) evaluate(s *snapshot) value {
	v, ok := it.get(s)
	if !ok {
		return value{Text: "–"}
	}
	text, state := it.format(v)
	return value{Value: &v, Text: text, State: state}
}

type handler struct {
	gatherer prometheus.Gatherer
	info     Info
	logger   *slog.Logger
	page     *template.Template
	now      func() time.Time
	setter   ModeSetter
	clock    ClockSetter
}

// Register adds the UI to mux: the page at /, its assets at /static/ and the current values at /api/v1/values.
// With a setter (may be nil), POST /api/v1/operating-mode changes the operating mode, with a clock (may be nil)
// POST /api/v1/clock/sync sets the clock of the manager; requests from other origins are rejected.
func Register(mux *http.ServeMux, g prometheus.Gatherer, info Info, logger *slog.Logger, setter ModeSetter,
	clock ClockSetter,
) {
	static, err := fs.Sub(content, "static")
	if err != nil {
		panic(err) // the embedded directory always exists
	}
	h := &handler{
		gatherer: g,
		info:     info,
		logger:   logger,
		page:     template.Must(template.ParseFS(content, "templates/index.html")),
		now:      time.Now,
		setter:   setter,
		clock:    clock,
	}
	mux.Handle("GET /static/", secure(http.StripPrefix("/static/", http.FileServerFS(static))))
	mux.Handle("GET /{$}", secure(http.HandlerFunc(h.servePage)))
	mux.Handle("GET /api/v1/values", secure(http.HandlerFunc(h.serveValues)))
	if setter != nil {
		mux.Handle("POST /api/v1/operating-mode",
			secure(http.NewCrossOriginProtection().Handler(http.HandlerFunc(h.setOperatingMode))))
	}
	if clock != nil {
		mux.Handle("POST /api/v1/clock/sync",
			secure(http.NewCrossOriginProtection().Handler(http.HandlerFunc(h.syncClock))))
	}
}

// secure sets headers that keep the page from loading anything but its own assets.
func secure(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Security-Policy", "default-src 'self'; frame-ancestors 'none'")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "no-referrer")
		next.ServeHTTP(w, r)
	})
}

type pageItem struct {
	Key, Label, Text, State, Hint string
}

type pageSection struct {
	Title string
	Items []pageItem
}

// hero lists the values shown as large tiles at the top, each with an optional secondary value.
var hero = []struct{ key, sub, subLabel string }{
	{"outdoor", "", ""},
	{"tank", "tank_setpoint", "Soll"},
	{"compressor", "modulation", "Modulation"},
	{"booster", "", ""},
}

type heroTile struct {
	Key, Label, Text, State   string
	SubKey, SubLabel, SubText string
}

type pageData struct {
	Info     Info
	Mode     string
	Hero     []heroTile
	Sections []pageSection
	// Modes are the operating modes that can be set; empty if the UI is read-only.
	Modes []string
	// ModeSettable is set if the current mode is one of Modes.
	ModeSettable bool
	// ClockSettable is set if the UI can set the clock of the manager; ClockOffset is its current offset as text.
	ClockSettable bool
	ClockOffset   string
	// Analysis holds the cards of the analysis tab; AnalysisAvailable is set if at least one value is known.
	Analysis          []pageSection
	AnalysisAvailable bool
}

// allItems returns the items of the tiles and of all sections.
func allItems() []item {
	items := append([]item{}, overview...)
	for _, sec := range sections {
		items = append(items, sec.items...)
	}
	for _, sec := range analysis {
		items = append(items, sec.items...)
	}
	return items
}

// pageSections evaluates the items of the sections for the page; known reports whether any value is known.
func pageSections(secs []section, s *snapshot) (pages []pageSection, known bool) {
	for _, sec := range secs {
		ps := pageSection{Title: sec.title}
		for _, it := range sec.items {
			v := it.evaluate(s)
			known = known || v.Value != nil
			ps.Items = append(ps.Items, pageItem{
				Key: it.key, Label: it.label, Text: v.Text, State: v.State, Hint: hints[it.key],
			})
		}
		pages = append(pages, ps)
	}
	return pages, known
}

// itemByKey returns the item definition with the key.
func itemByKey(key string) (item, bool) {
	for _, it := range allItems() {
		if it.key == key {
			return it, true
		}
	}
	return item{}, false
}

func (h *handler) servePage(w http.ResponseWriter, _ *http.Request) {
	s, err := collect(h.gatherer, h.now())
	if err != nil {
		h.logger.Warn("cannot render web UI", "error", err)
		http.Error(w, "cannot collect values", http.StatusInternalServerError)
		return
	}
	data := pageData{Info: h.info, Mode: s.mode}
	if h.setter != nil {
		data.Modes = h.setter.OperatingModes()
		data.ModeSettable = slices.Contains(data.Modes, s.mode)
	}
	if h.clock != nil {
		data.ClockSettable = true
		if it, ok := itemByKey("clock_offset"); ok {
			data.ClockOffset = it.evaluate(s).Text
		}
	}
	for _, t := range hero {
		it, ok := itemByKey(t.key)
		if !ok {
			continue
		}
		v := it.evaluate(s)
		tile := heroTile{Key: it.key, Label: it.label, Text: v.Text, State: v.State}
		if subItem, ok := itemByKey(t.sub); ok {
			tile.SubKey, tile.SubLabel, tile.SubText = subItem.key, t.subLabel, subItem.evaluate(s).Text
		}
		data.Hero = append(data.Hero, tile)
	}
	data.Sections, _ = pageSections(sections, s)
	data.Analysis, data.AnalysisAvailable = pageSections(analysis, s)
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if err := h.page.Execute(w, data); err != nil {
		h.logger.Warn("cannot render web UI", "error", err)
	}
}

type valuesResponse struct {
	Time  time.Time        `json:"time"`
	Mode  string           `json:"mode"`
	Items map[string]value `json:"items"`
}

func (h *handler) serveValues(w http.ResponseWriter, _ *http.Request) {
	s, err := collect(h.gatherer, h.now())
	if err != nil {
		h.logger.Warn("cannot collect values for the web UI", "error", err)
		http.Error(w, "cannot collect values", http.StatusInternalServerError)
		return
	}
	resp := valuesResponse{Time: s.now, Mode: s.mode, Items: map[string]value{}}
	for _, it := range allItems() {
		resp.Items[it.key] = it.evaluate(s)
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	if err := json.NewEncoder(w).Encode(resp); err != nil {
		h.logger.Warn("cannot write values", "error", err)
	}
}

type modeRequest struct {
	Mode string `json:"mode"`
}

type modeResponse struct {
	Mode  string `json:"mode,omitempty"`
	Error string `json:"error,omitempty"`
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

// setOperatingMode handles POST /api/v1/operating-mode with a JSON body {"mode": "<name>"}.
func (h *handler) setOperatingMode(w http.ResponseWriter, r *http.Request) {
	if ct, _, err := mime.ParseMediaType(r.Header.Get("Content-Type")); err != nil || ct != "application/json" {
		writeJSON(w, http.StatusUnsupportedMediaType, modeResponse{Error: "content type must be application/json"})
		return
	}
	var req modeRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1024)).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, modeResponse{Error: "invalid request"})
		return
	}
	if !slices.Contains(h.setter.OperatingModes(), req.Mode) {
		writeJSON(w, http.StatusBadRequest, modeResponse{Error: "operating mode cannot be set"})
		return
	}
	logger := h.logger.With("mode", req.Mode, "remote", r.RemoteAddr, "forwarded_for", r.Header.Get("X-Forwarded-For"))
	logger.Info("operating mode change requested in the web UI")
	ctx, cancel := context.WithTimeout(r.Context(), setTimeout)
	defer cancel()
	mode, err := h.setter.SetOperatingMode(ctx, req.Mode)
	if err != nil {
		logger.Warn("cannot set the operating mode", "error", err)
		writeJSON(w, http.StatusBadGateway, modeResponse{Error: err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, modeResponse{Mode: mode})
}

type clockResponse struct {
	// At is the time at which the clock is set.
	At    *time.Time `json:"at,omitempty"`
	Error string     `json:"error,omitempty"`
}

// syncClock handles POST /api/v1/clock/sync; the body is ignored, but must be JSON like for the operating mode, so
// a form of another page can't trigger it.
func (h *handler) syncClock(w http.ResponseWriter, r *http.Request) {
	if ct, _, err := mime.ParseMediaType(r.Header.Get("Content-Type")); err != nil || ct != "application/json" {
		writeJSON(w, http.StatusUnsupportedMediaType, clockResponse{Error: "content type must be application/json"})
		return
	}
	logger := h.logger.With("remote", r.RemoteAddr, "forwarded_for", r.Header.Get("X-Forwarded-For"))
	logger.Info("clock synchronization requested in the web UI")
	at, err := h.clock.SyncClock()
	if err != nil {
		logger.Warn("cannot set the clock of the manager", "error", err)
		writeJSON(w, http.StatusConflict, clockResponse{Error: err.Error()})
		return
	}
	writeJSON(w, http.StatusAccepted, clockResponse{At: &at})
}
