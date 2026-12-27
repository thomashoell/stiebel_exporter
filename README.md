# stiebel_exporter - Prometheus exporter for Stiebel Eltron heat pumps

[![CI](https://github.com/thomashoell/stiebel_exporter/actions/workflows/release.yml/badge.svg?branch=main)](https://github.com/thomashoell/stiebel_exporter/actions/workflows/release.yml)
[![OpenSSF Scorecard](https://api.scorecard.dev/projects/github.com/thomashoell/stiebel_exporter/badge)](https://scorecard.dev/viewer/?uri=github.com/thomashoell/stiebel_exporter)

*stiebel_exporter* reads values from a Stiebel Eltron heat pump over its CAN bus (Elster protocol) and exports
them as Prometheus metrics. It acts like ComfortSoft (CAN ID `0x680`): every interval it requests a fixed set
of values from the heat pump manager (WPM, `0x180` – "Kessel" in the Elster table) and the heat module (`0x500`)
and exports the responses.

**Renamed in 3.0:** the `stiebel_boiler_*` metrics lost the misleading "boiler" (0x180 is the heat pump manager):
`stiebel_boiler_flow/return_temperature_celsius` → `stiebel_flow/return_temperature_celsius{sensor="manager"}`,
the heat pump's own sensors `stiebel_heater_flow/return_temperature_celsius` →
`stiebel_flow/return_temperature_celsius{sensor="heat_pump"}`, `stiebel_boiler_tank_*` → `stiebel_tank_*`; the label
`unit="boiler"` of the exporter metrics → `unit="manager"`, the test unit `manager` (0x480) → `0x480`. The
dashboard only queries the new names, so it shows no data recorded before 3.0.

The project was called *wlp_exporter* before; the metric names did not change then. When upgrading a host, stop and
disable the old `wlp_exporter` service before enabling `stiebel_exporter`.

## Metrics

Values come from the manager (`0x180`, `unit="manager"`), the heat module (`0x500`, `unit="heater"`) and the
manager's gateway (`0x514`, `unit="gateway"`), from which the control panel reads its menu Info › Wärmepumpe.

| Metric | Labels | Elster indexes |
|---|---|---|
| `stiebel_flow_temperature_celsius` | `sensor` | `manager`: `WPVORLAUFIST` (0x01D6), heating circuit, sensor of the manager – the value the heating curve controls; `heat_pump`: `VORLAUFISTTEMP_WP_IWS` (0x0822), sensor inside the heat pump (~0.5 K higher while running, several K lower while the compressor stands still) |
| `stiebel_return_temperature_celsius` | `sensor` | `manager`: `RUECKLAUFISTTEMP` (0x0016), heating circuit; `heat_pump`: `RUECKLAUFISTTEMP_WP_IWS` (0x0823), sensor inside the heat pump (~1 K lower while running) |
| `stiebel_tank_temperature_celsius` | | `SPEICHERISTTEMP` (0x000E) |
| `stiebel_outdoor_temperature_celsius` | | `AUSSENTEMP` (0x000C) |
| `stiebel_heater_hot_gas_temperature_celsius` | | `HEISSGAS_TEMP` (0x0265) |
| `stiebel_compressor_modulation_percent` | | `SOLLDREHZAHL_VERDICHTER_2` (0x063D): 0 while standing still (also at the start of a defrost), otherwise ~28–100 |
| `stiebel_compressor_running` | | bit 0x10 of `VERDICHTER` (0x07A8); also 1 in the reverse-cycle part of a defrost |
| `stiebel_booster_heater_stages` | | bits 0x40/0x80 of `VERDICHTER` (0x07A8): number of active electric heating elements, 0–3 |
| `stiebel_heating_flow_setpoint_celsius` | | `KESSELSOLLTEMP` (0x0002) |
| `stiebel_tank_setpoint_celsius` | | `SPEICHERSOLLTEMP` (0x0003); not the effective set point, keeps the Komfort value in Eco-Betrieb |
| `stiebel_tank_comfort_setpoint_celsius` | | `EINSTELL_SPEICHERSOLLTEMP` (0x0013): hot water set point of Komfortbetrieb |
| `stiebel_tank_eco_setpoint_celsius` | | `EINSTELL_SPEICHERSOLLTEMP2` (0x0A06): hot water set point of Eco-Betrieb |
| `stiebel_room_comfort_setpoint_celsius` | | `RAUMSOLLTEMP_I` (0x0005) |
| `stiebel_operating_mode` | `mode` | `PROGRAMMSCHALTER` (0x0112); value = raw code, e.g. 768 = `Komfortbetrieb` |
| `stiebel_heater_fan_speed_percent` | | `LUEFTERDREHZAHL` (0x0833) |
| `stiebel_heater_high_pressure_bar`, `stiebel_heater_low_pressure_bar` | | `ANZEIGE_HOCHDRUCK`/`ANZEIGE_NIEDERDRUCK` (0x07A6/0x07A7) |
| `stiebel_heating_cycle_active` | | bit 0x0200 of `ABTAUUNGAKTIV` (0x0061): compressor start to stop, including the defrosts in between |
| `stiebel_heater_defrost_active` | | bit 0x100 of `VERDICHTER` (0x07A8) |
| `stiebel_hot_water_charging` | | bit 0x4000 of `PUMPENSTATUS` (0x01D2) |
| `stiebel_heater_defrosts` | | `STARTS_ABTAUUNG` (0x0806), counted by the heat pump |
| `stiebel_heater_last_defrost_duration_seconds` | | `ZEITDAUER_LETZTE_ABTAUUNG` (0x0807), unit assumed |
| `stiebel_heating_pressure_bar` | | 0x0674 of the manager: water pressure of the heating circuit (panel: Heizungsdruck) |
| `stiebel_heating_flow_rate_liters_per_minute` | | 0x0673 of the manager: volume flow of the heating circuit (panel: Volumenstrom) |
| `stiebel_inverter_voltage_volts`, `stiebel_inverter_input_current_amperes` | | 0x06B1/0x06B2 (gateway): supply voltage and input current of the inverter (panel: Spannung/Strom Inverter); their product is the electrical power of the outdoor unit |
| `stiebel_compressor_frequency_hertz` | `value` | `actual` (0x06EB), `setpoint` (0x06EC) (gateway; panel: Ist-/Solldrehzahl Verdichter) |
| `stiebel_heater_fan_frequency_hertz` | `value` | `actual` (0xC281), `setpoint` (0xC283) (gateway; panel: Ist-/Solldrehzahl Lüfter) |
| `stiebel_refrigerant_temperature_celsius` | `sensor` | `suction_gas` (0x06D9), `evaporator` (0x07A9), `evaporator_inlet` (0xC2BF) (gateway) |
| `stiebel_compressor_oil_sump_temperature_celsius` | | 0x0A39 (gateway; panel: Ölsumpftemperatur) |
| `stiebel_operating_time_seconds` | `component`, `mode` | operating time as on the panel (Info › Wärmepumpe › Laufzeit, gateway; whole hours, in seconds): `compressor` `heating`/`hot_water`/`defrost` (0x07FC/0x0802/0x0808), `booster_heater` `stage_1`/`stage_2`/`stage_1_2` (NHZ 1/2/1/2, 0x0259/0x025A/0x0805) |
| `stiebel_compressor_starts` | | compressor starts (gateway, 1000 × 0x071C + 0x071D; panel: Info › Wärmepumpe › Starts) |
| `stiebel_compressor_current_amperes` | | 0x06B4: current of the compressor motor (panel: Strom Motor) |
| `stiebel_expansion_valve_opening_percent` | `value` | `actual`: `EXV_OEFFNUNGSGRAD` (0x07CA), `pilot`: `VORSTEUER_OEFFNUNGSGRAD` (0x07F6) |
| `stiebel_superheat_kelvin` | `value` | `setpoint`: `SOLLWERT_UEBERHITZUNG` (0x07F3), `actual`: `ISTWERT_UEBERHITZUNG_VERDAMPFER` (0x07F4); meaningless during defrosts |
| `stiebel_bypass_valve_opening_percent` | | 0xC2C3: bypass valve in the refrigerant circuit |
| `stiebel_inverter_temperature_celsius` | `sensor` | `compressor_stage` (0xC1E7), `fan_stage` (0xC2C2), `housing` (0xC1E6, air in the inverter housing) |
| `stiebel_electrical_power_consumption_watt_hours` | `time_frame`, `magnitude`, `component` | `EL_AUFNAHMELEISTUNG_*` (0x091A–0x0921) |
| `stiebel_heat_produced_watt_hours` | `time_frame`, `magnitude`, `component`, `heat_generator` | `WAERMEERTRAG_*` (0x0922–0x0931) |

What the registers mean on the real device (and why `ISTDREHZAHL_VERDICHTER_*` is not exported) is documented in
[docs/heat-pump-registers.md](docs/heat-pump-registers.md).

The heat pump reports energy in parts (Wh and kWh of the day, kWh and MWh of the total). Each part is
exported in Wh with its `magnitude` (`WH`, `kWH`, `MWH`); the value of a `time_frame` is the sum of its parts.

### Control values (observed writes)

The manager and the heat module tell each other how the heat pump is controlled by *writing* registers. The exporter
doesn't request these, it takes them from the writes it sees on the bus – so a value has no series until its first
write after the exporter started, and some are only written when they change:

| Metric | Written by | Elster index | Meaning |
|---|---|---|---|
| `stiebel_compressor_switch_integral` | manager → heat module, ~10 s | `INTEGRAL_REGELABWEICHUNG_RELATIV` (0x0917) | falls while the compressor stands, starts it at about −1000; rises while it runs, stops it at about +1000; 0 during hot water charges |
| `stiebel_heat_request` | manager → heat module, ~10 s | bit 0x200 of `SPEICHERBEDARF` (0x005F) | 1 while heat is requested (heating or hot water) |
| `stiebel_hot_water_request` | manager → heat module, on change | `LAUFZEIT_VERD_BEI_SPEICHERBEDARF` (0x081D) | 1 while a hot water charge is requested (from ~3 min before it starts) |
| `stiebel_heat_pump_state` | heat module → manager, on change | `BETRIEBSART_WP` (0x07F2) | 0 off, 1 defrost, 3 compressor running, 6 briefly before a start |
| `stiebel_heat_pump_flow_setpoint_celsius` | manager → heat module, ~10 s | `HILFSKESSELSOLL` (0x01D7) | flow set point sent to the heat pump |

`stiebel_control_last_write_timestamp_seconds{value}` tells how fresh each of them is.

The manager also broadcasts its time (minute at every change, date and hour every few minutes).
`stiebel_manager_clock_offset_seconds` is its clock minus the system clock of the exporter, negative if the manager
is behind; time programs and the day counters follow that clock. It is good to about a second, appears a few
minutes after a start. The manager shows wall time: if the host of the exporter runs in another time zone (e.g.
UTC), set the manager's one with `-manager-timezone Europe/Berlin` (default `Local`, the time zone of the host).

The exporter itself exposes `stiebel_exporter_build_info`, `stiebel_exporter_responses_total{unit}`,
`stiebel_exporter_last_response_timestamp_seconds{unit}` (alert on stale data with this),
`stiebel_exporter_publish_errors_total` and the Go/process metrics.

### Experimental metrics

With `-test-metrics`, the exporter additionally asks the manager (`0x180`, `unit="manager"`, and its second address
`0x480`), the heat module and the gateway (`0x514`, `unit="gateway"`) for
the Elster indexes listed in `metrics/testmetrics.go` and exports every answer as

```
test_stiebel_register_value{unit="0x480",index="0x0074",name="EVU_SPERRE_AKTIV"} 1
```

Indexes a unit doesn't know never show up. An index that already feeds a regular metric is not requested twice;
its decoded value is exported as test value in addition (e.g. all bits of a bit field). Indexes missing in the
Elster table are exported with an empty `name`, decoded as plain 16 bit integers. With test metrics, the two bus
participants that are not identified yet (`unit="0x100"`, `unit="0x700"`) are listened to: they don't answer
requests, but their responses to other participants are picked up. Mind the bus load: every test index is requested
from every asked unit once per `-test-interval` (~50 ms each), so use `-test-interval 1m` or longer with
many test indexes. Names and scaling come from the can_progs table and are not verified:
compare the values with the heat pump's display, then promote the useful ones to proper `stiebel_*` metrics.
The test values are polled once per `-test-interval` (each request takes ~50 ms of bus time).

What the registers mean on a real device, and the current investigations, are documented in
[docs/heat-pump-registers.md](docs/heat-pump-registers.md).

Planned features (web UI, writing set points, PV surplus integration): [docs/roadmap.md](docs/roadmap.md).

## Usage

```
stiebel_exporter [-device can0] [-listen :9000] [-interval 10s] [-log-level info]
```

| Flag | Default | Description |
|---|---|---|
| `-device` | `can0` | CAN interface connected to the heat pump |
| `-listen` | `:9000` | address of the metrics endpoint (`/metrics`) |
| `-interval` | `10s` | interval between two polls of the heat pump |
| `-log-level` | `info` | `debug` logs every frame that is not exported |
| `-test-metrics` | `false` | also request experimental values, see below |
| `-test-interval` | `1m` | interval between two polls of the experimental values |
| `-clock-sync` | `false` | set the manager's clock to the system clock whenever it is off by more than a minute, see below |
| `-manager-timezone` | `Local` | time zone of the manager's clock (IANA name, e.g. `Europe/Berlin`); `Local` is the time zone of the host |
| `-sender-id` | `0x680` | CAN ID the exporter sends with (`0x680`–`0x6FF`). While the exporter uses `0x680`, a bus configuration frame with the same CAN ID appears every 8 minutes; with `0x6A1`, which all units answer as well, it doesn't |
| `-version` | | print the version and exit |

The CAN interface has to be up before the exporter starts. The exporter exits with a non-zero status if the
interface fails, so systemd can restart it.

## Installation

The [releases](https://github.com/thomashoell/stiebel_exporter/releases) contain Linux binaries for `amd64`,
`arm64` and `armv7` (Raspberry Pi with a 32 bit OS; with a 64 bit kernel, `uname -m` = `aarch64`, the `arm64`
binary runs as well). `checksums.txt` is signed with Sigstore and the archives
have build provenance attestations:

```bash
version=1.0.0
curl -fsSLO "https://github.com/thomashoell/stiebel_exporter/releases/download/${version}/stiebel_exporter_${version}_linux_armv7.tar.gz"
gh attestation verify "stiebel_exporter_${version}_linux_armv7.tar.gz" --repo thomashoell/stiebel_exporter
tar xzf "stiebel_exporter_${version}_linux_armv7.tar.gz"
sudo install -m 0755 stiebel_exporter /usr/local/bin/
sudo install -m 0644 stiebel_exporter.service /etc/systemd/system/
sudo systemctl daemon-reload && sudo systemctl enable --now stiebel_exporter
```

### Experimental: setting the operating mode

```
stiebel_exporter -set-operating-mode Eco-Betrieb [-write-receiver 0x480] [-dry-run]
```

Writes the operating mode once (`Bereitschaftsbetrieb`, `Programmbetrieb`, `Komfortbetrieb`, `Eco-Betrieb`,
`Warmwasserbetrieb`; not `Notbetrieb`), reads it back before and after, prints both and exits non-zero if the heat
pump didn't take it. `-dry-run` only prints the frame. Like the control panel, it writes to the manager (0x480) by default and reads
the mode back from the same address. It can run while the exporter is running. This is a first
test of write support, see [docs/roadmap.md](docs/roadmap.md) – it changes the same setting as the control panel.

### Frame log for register analysis

```
stiebel_exporter -log-frames …
```

logs every frame on the bus (not only the exporter's own) as one line, decoded, at level info:

```
level=INFO msg=frame frame=500#9200FA01990046 sender=0x500 receiver=0x480 type=response index=0x0199 name=SOFTWARE_NUMMER raw=0x0046 value=70
```

`value` is decoded with the type from the Elster table (unknown indexes as plain integer) and missing for requests
and "no value" (0x8000). That's about 10 lines per second, so only switch it on while looking for registers. With
the journal in Loki: `{unit="stiebel_exporter.service"} |= "msg=frame" | logfmt | index="0x0199"`.

## Web UI

The exporter serves a small page with the current values at `/` (e.g. `http://daedalus:9000/`):
temperatures, set points (including the effective hot water set point of the current operating mode),
compressor state, refrigerant circuit, defrosts, energy and the age of the last responses. It refreshes itself
every 10 seconds, follows the light/dark setting of the browser and loads nothing from outside the exporter.

The same values are available as JSON at `/api/v1/values` – per item the raw `value` (`null` without data), the
formatted `text` and an optional `state` (`on`, `off`, `warn`):

```json
{"time":"2026-11-25T12:00:00Z","mode":"Komfortbetrieb","items":{"tank_comfort":{"value":48,"text":"48,0 °C"}, …}}
```

The values come from the exporter's own metrics, so the page causes no additional requests on the CAN bus.

A second tab *Analyse* (`/#analyse`) shows the values of the control panel menu *Analyse Wärmepumpe*: opening of
the expansion valve (EXV), its pilot value and the bypass valve, set point, actual value and control deviation of
the superheat with the P/I/D factors, motor current and the inverter temperatures. They are no regular metrics
yet: the page shows them only while the exporter runs with `-test-metrics`.

### Experimental: changing the operating mode in the web UI

With `-web-write`, the page shows a selection of the operating modes (same list as `-set-operating-mode`). A change
is confirmed in the browser, written to the `-write-receiver` (default: manager 0x480) and read back after 3 s; the
page shows whether the heat pump took it. The API behind it:

```
curl -X POST -H 'Content-Type: application/json' -d '{"mode":"Eco-Betrieb"}' http://daedalus:9000/api/v1/operating-mode
```

It answers `{"mode":"Eco-Betrieb"}` (200), 400 for a mode that cannot be set and 502 if the heat pump did not answer
or did not take the mode. Requests from other origins (`Sec-Fetch-Site`/`Origin`) are rejected, and only one write
runs at a time. **There is no authentication yet** – only enable it in a trusted network (authentication via
Keycloak is planned, see [docs/roadmap.md](docs/roadmap.md)). Every change is logged with the client address.

### Experimental: setting the manager's clock in the web UI

With `-web-write`, the page also shows the offset of the manager's clock and a button that sets it to the system
clock of the exporter, as wall time of `-manager-timezone`. The manager takes no seconds, so the exporter writes at the next full minute: `STUNDE` and
`MINUTE` (little endian, to the `-write-receiver`), and `TAG`/`MONAT`/`JAHR` only if the date differs. Whether it
worked shows in `stiebel_manager_clock_offset_seconds` after the manager's next minute change.

```
curl -X POST -H 'Content-Type: application/json' -d '{}' http://daedalus:9000/api/v1/clock/sync
```

It answers `{"at":"<time of the write>"}` (202), or 409 while the manager's time is unknown or a synchronization
is already scheduled. Tested on a WPM3 (2026-12-06): the manager takes the writes, restarts its seconds and broadcasts
the new time at once; its clock ends up within about 2 s of the system clock. A wrong day was corrected the same way.

### Keeping the manager's clock in sync

With `-clock-sync`, the exporter sets the manager's clock by itself, with the same writes as the button, whenever
`stiebel_manager_clock_offset_seconds` is beyond ±60 s. It needs neither `-web-write` nor the web UI. It checks every
30 s and writes once a deviation has lasted 5 minutes – so a daylight saving change the manager makes itself a
moment later is not written twice – and at most every 15 minutes. Every synchronization is logged with the offset
before. Set `-manager-timezone` if the host runs in another time zone than the manager shows, otherwise the clock
is set to the host's wall time.

## Grafana dashboard

[`dashboards/stiebel-heat-pump.json`](dashboards/stiebel-heat-pump.json) is a ready-made dashboard (labels in
German) for the metrics of this exporter: outdoor and hot water temperature, compressor, operating mode, defrosts,
energy consumption, produced heat, coefficient of performance, compressor starts per day and on time, heating circuit
and hot water.

[`dashboards/stiebel-heat-pump-diagnostics.json`](dashboards/stiebel-heat-pump-diagnostics.json) (uid
`stiebel-exporter-diagnostics`) shows how the heat pump is controlled: the manager's start/stop integral, heat and
hot water requests, the state of the heat pump, set points against the flow temperature, modulation and motor
current, starts per hour, pressures and hot gas, superheat, expansion and bypass valve, inverter temperatures, both
flow/return sensors and the age of the data. Defrosts, hot water charges and the booster heater are annotations. Both
dashboards link to each other (the links expect the uids above).

Import it in Grafana under *Dashboards → New → Import* (upload the file or paste its content) and pick your
Prometheus data source in the *Datenquelle* variable at the top. With provisioning (file provider, Kubernetes
sidecar), use the file as it is – the data source is a dashboard variable, there are no import inputs. It was
exported from a current Grafana (dashboard schema version 41); older versions may not render every option.

## Development

Requires Go 1.26 or later. CI runs [golangci-lint](https://golangci-lint.run) (including `gofmt`/`goimports`)
on every pull request. To catch issues before pushing, install [pre-commit](https://pre-commit.com) and enable
the hooks once per clone:

```bash
sudo dnf install pre-commit   # or: pipx install pre-commit
make hooks                    # runs `pre-commit install`
```

`make fmt` formats the code, `make lint` runs the linters, `make test` runs the tests, `make build-daedalus`
builds the binary for the Raspberry Pi.

To try the exporter without a heat pump, use a virtual CAN interface and answer its requests with `cansend`
(can-utils):

```bash
sudo modprobe vcan && sudo ip link add dev vcan0 type vcan && sudo ip link set up vcan0
./stiebel_exporter -device vcan0 -log-level debug &
cansend vcan0 180#D2000C007B    # manager (0x180): outdoor temperature 12.3 °C
curl -s localhost:9000/metrics | grep outdoor
```

### Releases

Pull requests are squash-merged; the PR title has to be a [Conventional Commit](https://www.conventionalcommits.org/)
(checked by CI). On every push to `main`, the release workflow runs CI, lets
[semantic-release](https://github.com/semantic-release/semantic-release) derive the next version from the
commits (`feat` → minor, `fix`/`perf`/`build(deps)` → patch, `!` → major), updates `CHANGELOG.md`, creates the
tag and the GitHub release, and GoReleaser attaches the binaries, checksums, signatures and SBOMs.

## Credits

The Elster index definitions are taken from [can_progs](http://juerg5524.ch/list_data.php) by Jürg Müller.
