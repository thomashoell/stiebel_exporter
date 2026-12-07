package web

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/prometheus/client_golang/prometheus"
)

var now = time.Date(2026, 11, 25, 12, 0, 0, 0, time.UTC)

// testRegistry holds a few metrics like the exporter registers them.
func testRegistry(t *testing.T, answered bool, mode string) *prometheus.Registry {
	t.Helper()
	reg := prometheus.NewRegistry()
	gauge := func(name string, v float64) {
		g := prometheus.NewGauge(prometheus.GaugeOpts{Name: name, Help: name})
		g.Set(v)
		reg.MustRegister(g)
	}
	gauge("stiebel_outdoor_temperature_celsius", -3.27)
	gauge("stiebel_tank_temperature_celsius", 46.8)
	gauge("stiebel_tank_comfort_setpoint_celsius", 48)
	gauge("stiebel_tank_eco_setpoint_celsius", 47)
	gauge("stiebel_compressor_running", 1)
	gauge("stiebel_heater_defrost_active", 0)
	gauge("stiebel_compressor_modulation_percent", 43)
	gauge("stiebel_heater_last_defrost_duration_seconds", 192)
	gauge("stiebel_heater_defrosts", 8075)
	gauge("stiebel_booster_heater_stages", 2)

	ret := prometheus.NewGaugeVec(prometheus.GaugeOpts{Name: "stiebel_return_temperature_celsius", Help: "ret"},
		[]string{"sensor"})
	ret.WithLabelValues("manager").Set(31.4)
	ret.WithLabelValues("heat_pump").Set(30.2)
	reg.MustRegister(ret)

	modes := prometheus.NewGaugeVec(prometheus.GaugeOpts{Name: "stiebel_operating_mode", Help: "mode"}, []string{"mode"})
	modes.WithLabelValues(mode).Set(768)
	reg.MustRegister(modes)

	el := prometheus.NewGaugeVec(prometheus.GaugeOpts{Name: electrical, Help: "el"},
		[]string{"time_frame", "magnitude", "component"})
	el.WithLabelValues("total", "kWH", "heat").Set(297e3)
	el.WithLabelValues("total", "MWH", "heat").Set(17e6)
	el.WithLabelValues("total", "kWH", "water").Set(170e3)
	el.WithLabelValues("total", "MWH", "water").Set(5e6)
	reg.MustRegister(el)

	if answered {
		last := prometheus.NewGaugeVec(prometheus.GaugeOpts{
			Name: "stiebel_exporter_last_response_timestamp_seconds", Help: "last",
		}, []string{"unit"})
		last.WithLabelValues("manager").Set(float64(now.Add(-3 * time.Second).Unix()))
		last.WithLabelValues("heater").Set(float64(now.Add(-2 * time.Minute).Unix()))
		reg.MustRegister(last)
	}
	return reg
}

func testServer(t *testing.T, reg *prometheus.Registry) *httptest.Server {
	t.Helper()
	return testServerWithSetter(t, reg, nil)
}

func testServerWithSetter(t *testing.T, reg *prometheus.Registry, setter ModeSetter) *httptest.Server {
	t.Helper()
	return testServerWithWriters(t, reg, setter, nil)
}

func testServerWithWriters(t *testing.T, reg *prometheus.Registry, setter ModeSetter, clock ClockSetter,
) *httptest.Server {
	t.Helper()
	mux := http.NewServeMux()
	Register(mux, reg, Info{Version: "2.4.0", Commit: "abc1234"}, slog.New(slog.NewTextHandler(io.Discard, nil)),
		setter, clock)
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv
}

// get returns status, header and body of a GET request; the body is closed here.
func get(t *testing.T, url string) (int, http.Header, string) {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, url, nil)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	return resp.StatusCode, resp.Header, string(body)
}

func TestValues(t *testing.T) {
	s, err := collect(testRegistry(t, true, "Komfortbetrieb"), now)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{
		"outdoor":          "-3,3 °C",
		"tank":             "46,8 °C",
		"tank_setpoint":    "48,0 °C",
		"compressor":       "läuft",
		"modulation":       "43 %",
		"last_defrost":     "3:12 min",
		"defrosts":         "8.075",
		"booster":          "2 von 3",
		"electrical_total": "22,47 MWh",
		"age_manager":      "vor 3 s",
		"age_heater":       "vor 2 min",
	}
	got := map[string]value{}
	for _, it := range allItems() {
		got[it.key] = it.evaluate(s)
	}
	for key, text := range want {
		if got[key].Text != text {
			t.Errorf("%s: got %q, want %q", key, got[key].Text, text)
		}
	}
	if got["age_heater"].State != "warn" || got["age_manager"].State != "on" {
		t.Errorf("age states: manager %q, heater %q", got["age_manager"].State, got["age_heater"].State)
	}
	if got["booster"].State != "heat" {
		t.Errorf("booster state %q", got["booster"].State)
	}
	if got["compressor"].State != "on" {
		t.Errorf("compressor state %q", got["compressor"].State)
	}
}

func TestNumber(t *testing.T) {
	for _, tt := range []struct {
		v        float64
		decimals int
		want     string
	}{
		{8075, 0, "8.075"},
		{1234567.891, 2, "1.234.567,89"},
		{-1234.5, 1, "-1.234,5"},
		{999, 0, "999"},
		{-0.04, 1, "0,0"},
		{0, 1, "0,0"},
	} {
		if got := number(tt.v, tt.decimals); got != tt.want {
			t.Errorf("number(%v, %d) = %q, want %q", tt.v, tt.decimals, got, tt.want)
		}
	}
}

func TestEcoSetpoint(t *testing.T) {
	s, err := collect(testRegistry(t, true, "Eco-Betrieb"), now)
	if err != nil {
		t.Fatal(err)
	}
	if v, ok := s.tankSetpoint(); !ok || v != 47 {
		t.Errorf("effective set point in Eco-Betrieb: %v, %v", v, ok)
	}
}

func TestNoDataBeforeFirstResponse(t *testing.T) {
	s, err := collect(testRegistry(t, false, "Komfortbetrieb"), now)
	if err != nil {
		t.Fatal(err)
	}
	for _, it := range allItems() {
		if v := it.evaluate(s); v.Value != nil || v.Text != "–" {
			t.Errorf("%s: got %+v before the first response", it.key, v)
		}
	}
}

func TestPage(t *testing.T) {
	srv := testServer(t, testRegistry(t, true, "Komfortbetrieb"))
	status, header, body := get(t, srv.URL+"/")
	if status != http.StatusOK {
		t.Fatalf("status %d", status)
	}
	for _, want := range []string{
		`<strong id="mode">Komfortbetrieb</strong>`,
		`data-key="tank_setpoint"`,
		`46,8 °C`,
		`href="/metrics"`,
		`/static/app.js?v=abc1234`,
		`<div class="tile" data-key="booster" data-state="heat">`,
		`data-key="cycle"`,
		`<dd class="sub" data-key="tank_setpoint">Soll <span data-value>48,0 °C</span></dd>`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("page does not contain %q", want)
		}
	}
	if csp := header.Get("Content-Security-Policy"); !strings.Contains(csp, "default-src 'self'") {
		t.Errorf("Content-Security-Policy %q", csp)
	}
}

func TestValuesEndpoint(t *testing.T) {
	srv := testServer(t, testRegistry(t, true, "Komfortbetrieb"))
	_, header, body := get(t, srv.URL+"/api/v1/values")
	if ct := header.Get("Content-Type"); ct != "application/json" {
		t.Errorf("Content-Type %q", ct)
	}
	var v valuesResponse
	if err := json.Unmarshal([]byte(body), &v); err != nil {
		t.Fatal(err)
	}
	if v.Mode != "Komfortbetrieb" {
		t.Errorf("mode %q", v.Mode)
	}
	if it := v.Items["tank_comfort"]; it.Value == nil || *it.Value != 48 || it.Text != "48,0 °C" {
		t.Errorf("tank_comfort %+v", it)
	}
	if it := v.Items["return"]; it.Value == nil || *it.Value != 31.4 {
		t.Errorf("return: %+v, want the manager's sensor", it)
	}
	if it := v.Items["flow"]; it.Value != nil || it.Text != "–" {
		t.Errorf("flow without metric: %+v", it)
	}
}

func TestStatic(t *testing.T) {
	srv := testServer(t, testRegistry(t, true, "Komfortbetrieb"))
	for _, path := range []string{"/static/style.css", "/static/app.js", "/static/favicon.svg"} {
		if status, _, _ := get(t, srv.URL+path); status != http.StatusOK {
			t.Errorf("%s: status %d", path, status)
		}
	}
}

// fakeSetter records the operating modes set; err makes every write fail.
type fakeSetter struct {
	set []string
	err error
}

func (f *fakeSetter) OperatingModes() []string { return []string{"Komfortbetrieb", "Eco-Betrieb"} }

func (f *fakeSetter) SetOperatingMode(_ context.Context, name string) (string, error) {
	if f.err != nil {
		return "", f.err
	}
	f.set = append(f.set, name)
	return name, nil
}

// post sends body to url with the content type and optional extra headers and returns status and body.
func post(t *testing.T, url, contentType, body string, header map[string]string) (int, string) {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, url, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", contentType)
	for k, v := range header {
		req.Header.Set(k, v)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	return resp.StatusCode, string(b)
}

func TestPageReadOnlyHasNoModeForm(t *testing.T) {
	srv := testServer(t, testRegistry(t, true, "Komfortbetrieb"))
	if _, _, body := get(t, srv.URL+"/"); strings.Contains(body, "mode-form") {
		t.Error("read-only page contains the mode form")
	}
	status, _ := post(t, srv.URL+"/api/v1/operating-mode", "application/json", `{"mode":"Eco-Betrieb"}`, nil)
	if status != http.StatusNotFound {
		t.Errorf("read-only: status %d, want 404", status)
	}
}

func TestPageModeForm(t *testing.T) {
	srv := testServerWithSetter(t, testRegistry(t, true, "Komfortbetrieb"), &fakeSetter{})
	_, _, body := get(t, srv.URL+"/")
	for _, want := range []string{`id="mode-form"`, `<option selected>Komfortbetrieb</option>`, `<option>Eco-Betrieb</option>`} {
		if !strings.Contains(body, want) {
			t.Errorf("page does not contain %q", want)
		}
	}
	if strings.Contains(body, "disabled>") {
		t.Error("placeholder option for a settable mode")
	}
}

func TestPageModeFormNotSettable(t *testing.T) {
	srv := testServerWithSetter(t, testRegistry(t, true, "Notbetrieb"), &fakeSetter{})
	if _, _, body := get(t, srv.URL+"/"); !strings.Contains(body, `<option value="" selected disabled>Notbetrieb</option>`) {
		t.Error("no placeholder option for Notbetrieb")
	}
}

func TestSetOperatingMode(t *testing.T) {
	setter := &fakeSetter{}
	srv := testServerWithSetter(t, testRegistry(t, true, "Komfortbetrieb"), setter)
	url := srv.URL + "/api/v1/operating-mode"
	status, body := post(t, url, "application/json", `{"mode":"Eco-Betrieb"}`, nil)
	if status != http.StatusOK || !strings.Contains(body, `"mode":"Eco-Betrieb"`) {
		t.Errorf("status %d, body %s", status, body)
	}
	if len(setter.set) != 1 || setter.set[0] != "Eco-Betrieb" {
		t.Errorf("set %v", setter.set)
	}

	for _, tc := range []struct {
		name, contentType, body string
		header                  map[string]string
		want                    int
	}{
		{"not settable", "application/json", `{"mode":"Notbetrieb"}`, nil, http.StatusBadRequest},
		{"invalid JSON", "application/json", `{`, nil, http.StatusBadRequest},
		{"form", "application/x-www-form-urlencoded", `mode=Eco-Betrieb`, nil, http.StatusUnsupportedMediaType},
		{
			"other origin", "application/json", `{"mode":"Eco-Betrieb"}`,
			map[string]string{"Sec-Fetch-Site": "cross-site"}, http.StatusForbidden,
		},
	} {
		if status, _ := post(t, url, tc.contentType, tc.body, tc.header); status != tc.want {
			t.Errorf("%s: status %d, want %d", tc.name, status, tc.want)
		}
	}
	if len(setter.set) != 1 {
		t.Errorf("rejected requests were written: %v", setter.set)
	}
}

func TestSetOperatingModeFails(t *testing.T) {
	srv := testServerWithSetter(t, testRegistry(t, true, "Komfortbetrieb"), &fakeSetter{err: errors.New("no response")})
	status, body := post(t, srv.URL+"/api/v1/operating-mode", "application/json", `{"mode":"Eco-Betrieb"}`, nil)
	if status != http.StatusBadGateway || !strings.Contains(body, "no response") {
		t.Errorf("status %d, body %s", status, body)
	}
}

func TestAnalysis(t *testing.T) {
	reg := testRegistry(t, true, "Komfortbetrieb")
	test := prometheus.NewGaugeVec(prometheus.GaugeOpts{Name: "test_stiebel_register_value", Help: "test"},
		[]string{"unit", "index", "name"})
	test.WithLabelValues("heater", "0x033D", "INTEGRAL_REGELABWEICHUNG").Set(-17)
	test.WithLabelValues("heater", "0x07F8", "I_ANTEIL_EXV").Set(82)
	reg.MustRegister(test)
	current := prometheus.NewGauge(prometheus.GaugeOpts{Name: "stiebel_compressor_current_amperes", Help: "current"})
	current.Set(8.2)
	reg.MustRegister(current)
	inverter := prometheus.NewGaugeVec(prometheus.GaugeOpts{Name: "stiebel_inverter_temperature_celsius", Help: "inv"},
		[]string{"sensor"})
	inverter.WithLabelValues("housing").Set(38.7)
	reg.MustRegister(inverter)

	s, err := collect(reg, now)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]value{}
	for _, it := range allItems() {
		got[it.key] = it.evaluate(s)
	}
	for key, want := range map[string]string{
		"motor_current":       "8,2 A",
		"inverter_ambient":    "38,7 °C",
		"superheat_deviation": "-1,7 K",
		"exv_i":               "0,82",
		"exv_opening":         "–", // not polled
	} {
		if got[key].Text != want {
			t.Errorf("%s: got %q, want %q", key, got[key].Text, want)
		}
	}

	srv := testServer(t, reg)
	_, _, body := get(t, srv.URL+"/")
	for _, want := range []string{`id="panel-analysis"`, `data-key="motor_current"`, `8,2 A`} {
		if !strings.Contains(body, want) {
			t.Errorf("page does not contain %q", want)
		}
	}
	if strings.Contains(body, "hat dem Exporter noch nicht geantwortet") {
		t.Error("hint about missing analysis values although they are known")
	}
}

func TestAnalysisWithoutValues(t *testing.T) {
	srv := testServer(t, testRegistry(t, true, "Komfortbetrieb"))
	if _, _, body := get(t, srv.URL+"/"); !strings.Contains(body, "hat dem Exporter noch nicht geantwortet") {
		t.Error("no hint about missing analysis values")
	}
}

// fakeClock records the synchronizations requested; err makes them fail.
type fakeClock struct {
	synced int
	err    error
}

func (f *fakeClock) SyncClock() (time.Time, error) {
	if f.err != nil {
		return time.Time{}, f.err
	}
	f.synced++
	return time.Date(2026, 12, 6, 8, 39, 0, 0, time.UTC), nil
}

func TestClockOffset(t *testing.T) {
	for _, tc := range []struct {
		seconds     float64
		text, state string
	}{
		{0.4, "genau", "on"},
		{-1.2, "genau", "on"},
		{-12, "12 s nach", "on"},
		{-539, "8 min 59 s nach", "warn"},
		{75.4, "1 min 15 s vor", "warn"},
		{-3725, "1 h 2 min nach", "warn"},
	} {
		if text, state := clockOffset(tc.seconds); text != tc.text || state != tc.state {
			t.Errorf("clockOffset(%v) = %q, %q, want %q, %q", tc.seconds, text, state, tc.text, tc.state)
		}
	}
}

func TestPageReadOnlyHasNoClockForm(t *testing.T) {
	srv := testServerWithSetter(t, testRegistry(t, true, "Komfortbetrieb"), &fakeSetter{})
	if _, _, body := get(t, srv.URL+"/"); strings.Contains(body, "clock-form") {
		t.Error("page without a clock setter contains the clock form")
	}
	if status, _ := post(t, srv.URL+"/api/v1/clock/sync", "application/json", `{}`, nil); status != http.StatusNotFound {
		t.Errorf("without a clock setter: status %d, want 404", status)
	}
}

func TestSyncClock(t *testing.T) {
	reg := testRegistry(t, true, "Komfortbetrieb")
	offset := prometheus.NewGauge(prometheus.GaugeOpts{Name: "stiebel_manager_clock_offset_seconds", Help: "offset"})
	offset.Set(-539)
	reg.MustRegister(offset)
	clock := &fakeClock{}
	srv := testServerWithWriters(t, reg, nil, clock)

	_, _, body := get(t, srv.URL+"/")
	for _, want := range []string{`id="clock-form"`, "8 min 59 s nach"} {
		if !strings.Contains(body, want) {
			t.Errorf("page does not contain %q", want)
		}
	}
	if strings.Contains(body, `id="mode-form"`) {
		t.Error("page without a mode setter contains the mode form")
	}

	url := srv.URL + "/api/v1/clock/sync"
	status, body := post(t, url, "application/json", `{}`, nil)
	if status != http.StatusAccepted || !strings.Contains(body, `"at":"2026-12-06T08:39:00Z"`) {
		t.Errorf("status %d, body %s", status, body)
	}
	for _, tc := range []struct {
		name, contentType string
		header            map[string]string
		want              int
	}{
		{"form", "application/x-www-form-urlencoded", nil, http.StatusUnsupportedMediaType},
		{"other origin", "application/json", map[string]string{"Sec-Fetch-Site": "cross-site"}, http.StatusForbidden},
	} {
		if status, _ := post(t, url, tc.contentType, `{}`, tc.header); status != tc.want {
			t.Errorf("%s: status %d, want %d", tc.name, status, tc.want)
		}
	}
	if clock.synced != 1 {
		t.Errorf("%d synchronizations, want 1", clock.synced)
	}
}

func TestSyncClockFails(t *testing.T) {
	clock := &fakeClock{err: errors.New("the time of the manager is not known yet")}
	srv := testServerWithWriters(t, testRegistry(t, true, "Komfortbetrieb"), nil, clock)
	status, body := post(t, srv.URL+"/api/v1/clock/sync", "application/json", `{}`, nil)
	if status != http.StatusConflict || !strings.Contains(body, "not known yet") {
		t.Errorf("status %d, body %s", status, body)
	}
}

func TestPressure(t *testing.T) {
	for _, tc := range []struct {
		v           float64
		text, state string
	}{
		{1.59, "1,59 bar", "on"},
		{1.25, "1,25 bar", "warn"},
		{2.6, "2,60 bar", "warn"},
	} {
		if text, state := pressure(tc.v); text != tc.text || state != tc.state {
			t.Errorf("pressure(%v) = %q, %q, want %q, %q", tc.v, text, state, tc.text, tc.state)
		}
	}
}
