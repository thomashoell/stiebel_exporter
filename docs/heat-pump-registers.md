# Heat pump registers – findings on the real device

What the Elster indexes mean on the heat pump this exporter was developed against, verified with test polls
(`-test-metrics`) and Prometheus data. Index names come from the can_progs table (`stiebel/readings.go`); their
meaning and scaling on a WPL/WPM often differ from the name. This document is kept up to date while registers are
investigated – open questions are marked **open**, interpretations that turned out wrong are kept (struck out or
noted) so the history stays traceable.

## Device

- Stiebel Eltron air-to-water heat pump (WPL, inverter compressor) with heat pump manager (WPM), read via CAN bus.
- Units (CAN IDs): boiler / WPM `0x180` ("Kessel"), heat module `0x500` ("Heizmodul", label `heater`),
  manager `0x480`. The exporter acts like ComfortSoft (`0x680`).
- Set points (0x0002, 0x0003, 0x0005, 0x0112) answer identically from boiler and manager.
- A response with value `0x8000` means "not available".
- Bus participants (panel: Hauptmenü › Diagnose › System › Busteilnehmer): WPM3 software 390-13, FES 417-07, MFG 18,
  WP1 446-04; heat pump type (… › Wärmepumpentypen): WPL 17 ACS classic, DIP 1.
- candump 2026-11-26 (2 min): besides 0x180, 0x480, 0x500 and the exporter (0x680) two more senders – **0x100**
  reads outdoor, tank and return temperature from the boiler and gets the time and settings from the manager
  (probably the FES remote control), **0x700** answers the manager every 5 s on 0xFDF3–0xFE4C (values like
  temperatures in 0.1 °C: 36.2, 28.0, 36.5, 2.7, 21.5 °C).
- Software numbers (test poll 2026-11-26): 0x180 and 0x480 answer 390/13 (WPM3 390-13 – one device, two
  addresses), 0x500 answers 446/4 (WP1 446-04). INFO_TYP (0x019C) boiler 129, GERAETE_KENNUNG (0x0148) heater 3;
  GERAETE_ID (0x000B) unanswered. **0x100 and 0x700 don't answer requests** at all; 0x700's answers to the manager
  are picked up passively.
- 0x700, first values: 0xFDF3 40.0 and 0xFDF5 40.3 ≈ boiler flow 40.3 °C; 0xFDF4 32.5 matches nothing known;
  0xFE07 2.8 vs. 1.9 °C outdoor at the boiler; 0xFE09 21.9; 0xFE4C 18. No mixer circuit, buffer tank or room
  sensor known in the installation (Thomas). The boiler's outdoor temperature (0x000C) comes from the sensor on
  the house wall at ~2.5 m; 0xFE07 could be a separate sensor at the heat pump itself (Thomas) – which suggests
  0x700 might rather be the outdoor unit's (inverter) controller than the MFG. Superseded by one day of data:
  0xFE07 is no temperature, 0x700 reports flow/return, diverter valve and heating elements (investigation
  2026-11-27). 0x100 is the control panel (below).
- **0x100 is the control panel** (most likely the FES in the list of bus participants): when the operating mode is
  changed on the panel, 0x100 writes PROGRAMMSCHALTER to the manager (`100#9000FA01120400` = write 0x0112 = 0x0400
  to 0x480), the manager passes it on to 0x100 and 0x519 (0x?19 look like group addresses), and the boiler reports
  the new value about 5 s later (candump 2026-11-26).

## Verified registers

| Index | Name | Unit | Meaning on this device |
|---|---|---|---|
| 0x0002 | KESSELSOLLTEMP | boiler | heating flow set point (heating curve), °C (dec) |
| 0x0003 | SPEICHERSOLLTEMP | boiler | hot water set point, °C – most likely the **effective** one: 10 °C in Bereitschaftsbetrieb, 48 °C (Komfort) in Komfort- and Eco-Betrieb (see investigation 2026-11-26, Eco period of Programmbetrieb still to check) |
| 0x0013 | EINSTELL_SPEICHERSOLLTEMP | boiler, manager | hot water set point of **Komfortbetrieb**, °C (dec); 48 °C as set on the panel (2026-11-25); panel: Hauptmenü › Einstellungen › Warmwasser › Warmwassertemperatur › Komfort Temperatur |
| 0x0A06 | EINSTELL_SPEICHERSOLLTEMP2 | boiler, manager | hot water set point of **Eco-Betrieb**, °C (dec); 47 °C as set on the panel (2026-11-25); panel: Hauptmenü › Einstellungen › Warmwasser › Warmwassertemperatur › Eco Temperatur |
| 0x0005 | RAUMSOLLTEMP_I | boiler | room comfort set point, °C |
| 0x000C | AUSSENTEMP | boiler | outdoor temperature, °C |
| 0x0112 | PROGRAMMSCHALTER | boiler | operating mode, raw code; all six programs of the WPM verified (2026-11-25/26): 0x0000 = 0 **Notbetrieb**, 0x0100 = 256 **Bereitschaftsbetrieb**, 0x0200 = 512 **Programmbetrieb**, 0x0300 = 768 **Komfortbetrieb**, 0x0400 = 1024 **Eco-Betrieb**, 0x0500 = 1280 **Warmwasserbetrieb** (can_progs: Notbetrieb, Bereitschaft, Automatik, Tagbetrieb, Absenkbetrieb, Warmwasser). Eco-Betrieb lowered the heating flow set point from 35 to 32.1 °C; Bereitschaftsbetrieb and Warmwasserbetrieb set it to 7.9 °C (frost protection / heating off) |
| 0x01D2 | PUMPENSTATUS | boiler | bit field, **little endian**: 0x4000 = hot water charging, 0x0100 = same as bit 0x0200 of 0x0061 (see below), 0x1000 and 0x0002 always set |
| 0x0265 | HEISSGAS_TEMP | heater | hot gas °C: ~100 °C while the compressor runs (up to 113 while charging hot water), decays exponentially towards ~50 °C when it stops – a good plausibility check for the compressor state |
| 0x0822/0x0823 | VORLAUF/RUECKLAUFISTTEMP_WP_IWS | heater | flow/return measured in the heat pump, °C |
| 0x0833 | LUEFTERDREHZAHL | heater | evaporator fan in **percent** (0–100), not rpm; 90–100 % while the compressor runs, pulses 0/30 % every ~4 min while it stands still |
| 0x07A6/0x07A7 | ANZEIGE_HOCH/NIEDERDRUCK | heater | refrigerant pressures, decoded (dec) value ÷ 10 = bar. HD 26–29 bar while heating, 32–37 bar while charging hot water, falls to ~19 bar when the compressor stops; ND 4–9 bar |
| 0x0061 | ABTAUUNGAKTIV | heater | bit field; bit 0x0200 = **heating cycle active**: set from compressor start to stop, *including* the defrosts inside the cycle (~~defrost phase~~, see investigation 2026-11-24); 0x0100 seen briefly (768) at cycle start |
| 0x063D | SOLLDREHZAHL_VERDICHTER_2 | heater | **compressor modulation in percent**: 0 while the compressor stands still and during defrosts, otherwise 28–100 (28 % = lowest stage, never above 100). Ramps up to 100 within ~3 min after a start at −4 °C, then modulates down; at 0 °C it stayed ≤ 76 %. Was 0 in the test polls of 2026-11-06/07 (taken while the compressor stood still) |
| 0x07A8 | VERDICHTER | heater | **bit field**, not a decimal value (the can_progs table says `TypeDecVal`, which divides by 10): 0x08 always set, **0x10 = compressor running**, **0x40/0x80 = number of active heating elements of the booster heater** (2-bit count, 0–3), **0x100 = defrost**. Sequence of every defrost: 0x18 → 0x08 (~1 min stop, presumably switching the 4-way valve) → 0x108 → 0x118 → 0x18 |
| 0x0806 | STARTS_ABTAUUNG | heater | defrost counter (~7 per day at −5 °C) |
| 0x0807 | ZEITDAUER_LETZTE_ABTAUUNG | heater | last defrost duration, seconds assumed (128–232) |

## Questionable registers

| Index | Name | Unit | Observation |
|---|---|---|---|
| 0x063F | ISTDREHZAHL_VERDICHTER_2 | heater | exported as `stiebel_compressor_speed_rpm{unit="2"}`, but **not the compressor speed** (see investigation 2026-11-24): rises while the compressor stands still, negative while it runs. Signed 16 bit, values on a grid of ~2.55 (0, 3, 5, 8, 10, 13, …), range −106 … 497. **open:** what it really is |
| 0x063E | ISTDREHZAHL_VERDICHTER_1 | heater | always 0 |
| 0x033D | INTEGRAL_REGELABWEICHUNG | heater | behaves like a heating integral: rises while the compressor stands still (to ~200–240), around 0 (−50 … +15) while it runs, spikes up to 674 during defrosts. No fixed start threshold (233, 194 before two starts). Scale/unit **open** |
| 0x0176 | BETRIEBS_STATUS | boiler | bit field: 65 (0x41) during a heating cycle including its defrosts, 0 while the compressor stands still (once dropped 1 min after the other signals). Meaning of the single bits **open** |

## Not usable on this device

- 0x063C SOLLDREHZAHL_VERDICHTER_1 – always 0.
- 0x0074 EVU_SPERRE_AKTIV – always 1 (heat pump running), probably "released"; no information.
- 0x01DA VOLUMENSTROM, 0x0059 HEIZKREIS_STATUS, 0x005A SPEICHER_STATUS (2 boiler / 129 heater), 0x01C4
  LAUFZEIT_WP1, 0xFDB8 WAERMEMENGE – constant.
- 0x0004 VORLAUFSOLLTEMP (5), 0x000F VORLAUFISTTEMP (−400 = sensor missing) – unused circuit.
- No answer to the hot water set point candidates 0x013E EINSTELL_SPEICHERSOLLTEMP3, 0x0133 WW_SOLLWERT_REDUZIERT,
  0x0118 ECO_BETRIEB (2026-11-25).
- No unit answered: room, evaporator, condenser, source temperatures, water pressure, compressor run times
  (0x000D, 0x0011, 0x0014, 0x01D4, 0x0264, 0x034F, 0x001F, 0x05A5–0x05A9).

## Investigations

### 2026-11-24: Does the compressor run continuously? What is 0x063F?

**Trigger:** the alert `HeatPumpCompressorStopped` (`max_over_time(stiebel_compressor_speed_rpm{unit="2"}[30m]) == 0`)
fired once at 05:56 at −5 °C outside. The night before every "defrost phase" had pushed 0x063F below zero; at 05:56
the 30 min window happened to hold only values ≤ 0 with a maximum of exactly 0.

**Assumption so far:** the inverter compressor runs continuously and only slows down (~70 rpm) during "defrost
phases" (bit 0x0200 of 0x0061, 16 min–5 h, ~38 % of the time in November).

**Observation (Prometheus, 2026-11-24 05:00–07:00, −5 °C):**

| Phase | Hot gas | High pressure | Fan | Flow | 0x063F |
|---|---|---|---|---|---|
| 04:57–05:24 (bit 0) | 89 → 51 °C, exponential decay | 25 → 19 bar | pulses 0/30 % | falls | rises 159 → 337 |
| 05:24–06:11 (bit 1) | jumps to ~100 °C | 26–29 bar | 90–100 % | 39 → 44 °C | negative, rises slowly to ~33 |
| 06:11–06:36 (bit 0) | 96 → 57 °C | falls | pulses | falls | rises 277 → 360 |

**Conclusions:**

- Bit 0x0200 of 0x0061 is set exactly while the compressor runs (hot gas ~100 °C, high pressure rising, fan at
  full speed, flow temperature rising). It is not a defrost phase. The actual defrosts (counter 0x0806 +1, high
  pressure drops to ~9 bar, low pressure up to 18 bar, fan off, short spike of 0x063F to 150–265) happen
  *inside* these phases.
- The compressor **cycles**: at −5 °C it runs ~45–90 min and stands still ~25–30 min.
- 0x063F is anti-correlated with compressor activity, so it is not an actual speed. At every compressor start it
  stood at ~330–360 – it might be a controller value such as the heating integral (**open**).
- The decoding in the exporter is correct (raw signed 16 bit big endian, `TypeNone`); the WPM itself sends the
  negative values.

**Next step:** test poll of candidate registers (`metrics/testmetrics.go`, snapshot 1.4.3-snapshot.bc37d5b on
daedalus with `-test-metrics` since 2026-11-24 09:14): 0x0062 WAERMEPUMPEN_STATUS, 0x0068 BETRIEBSART, 0x0070
DREHZAHLREG_JA_NEIN, 0x0176 BETRIEBS_STATUS, 0x033D INTEGRAL_REGELABWEICHUNG, 0x063C/0x063D SOLLDREHZAHL_VERDICHTER_1/2,
0x063F (from boiler and manager), 0x0640, 0x07A8 VERDICHTER.

First answers (09:14, compressor running):

| Index | Name | Unit | Value |
|---|---|---|---|
| 0x0176 | BETRIEBS_STATUS | boiler | bit field: 65 (0x41) during a heating cycle including its defrosts, 0 while the compressor stands still (once dropped 1 min after the other signals). Meaning of the single bits **open** |
| 0x033D | INTEGRAL_REGELABWEICHUNG | heater | behaves like a heating integral: rises while the compressor stands still (to ~200–240), around 0 (−50 … +15) while it runs, spikes up to 674 during defrosts. No fixed start threshold (233, 194 before two starts). Scale/unit **open** |
| 0x063C | SOLLDREHZAHL_VERDICHTER_1 | heater | 0 |
| 0x063D | SOLLDREHZAHL_VERDICHTER_2 | heater | 37 |
| 0x0640 | ZWISCHENEINSPRITZUNG_ISTTEMP_VND | heater / boiler, manager | 34 / 16 |
| 0x07A8 | VERDICHTER | heater | 2.4 |

No answer: 0x0062, 0x0068, 0x0070, 0x063F from boiler and manager.

First full cycle (09:15–10:27, −5 … −3 °C; compressor stops 09:18, starts 09:52, defrost 10:04 with counter +1):

| Time | Hot gas | Bit 0x0200 of 0x0061 | 0x063D | 0x0176 | 0x07A8 (raw) | 0x033D | 0x063F |
|---|---|---|---|---|---|---|---|
| 09:15 (running) | ~95 °C | 1 | 36 | 65 | 0x18 | −4 | 28 |
| 09:18 stop | falls to ~55 °C | 0 | 0 | 0 | 0x08 | rises to ~240 | rises to ~355 |
| 09:52 start | rises to ~100 °C | 1 | 43 → 100 within 3 min | 65 | 0x18 | drops to ~0 | drops to −76 |
| 10:04 defrost | drops briefly | 1 | 0 | 65 | 0x108 / 0x118 | spike 674 | spike 270 |
| 10:09–10:27 | ~90 °C | 1 | 76 → 83, then down to 44 | 65 | 0x18 | −18 … +3 | −7 … 33 |

0x0640 (ZWISCHENEINSPRITZUNG_ISTTEMP_VND) stayed constant (heater 34, boiler/manager 16) – no information so far.

**Interim result:** compressor running is confirmed by four independent signals (hot gas, bit 0x0200 of 0x0061,
0x0176 = 65, bit 0x10 of 0x07A8). 0x063D is the best candidate for the compressor's modulation and should replace
0x063F as the "speed" metric. 0x063F and 0x033D both behave like controller values (rising while standing still),
with different scales – what 0x063F is stays **open**. More cycles are needed to confirm, especially whether
0x063D ever exceeds 100.

**Evaluation of three cycles (09:14–12:53, −5 … 0 °C, three defrosts at 10:04, 10:41, 11:59):**

| Cycle | Phase (bit 0x0200 of 0x0061) | Hot gas | 0x063D | Notes |
|---|---|---|---|---|
| stop | 09:18–09:51 (34 min) | 94 → 53 °C | 0 | 0x063F before start 355, 0x033D 233 |
| run | 09:52–10:44 (53 min) | up to 105 °C | 0, 43 … 100 | defrosts 10:04 and 10:41 |
| stop | 10:45–11:18 (34 min) | 73 → 45 °C | 0 | 0x063F before start 277, 0x033D 194 |
| run | 11:19–12:24 (66 min) | up to 86 °C | 0, 28 … 76 | defrost 11:59, outdoor ~0 °C |
| stop | 12:25– | 75 → 46 °C | 0 | |

- **0x063D is the compressor modulation in percent** (values 0 or 28–100, maximum exactly 100).
- **Bit 0x100 of 0x07A8 is the defrost**: set at all three defrosts, to the minute together with the defrost
  counter 0x0806.
- **Compressor running**: bit 0x10 of 0x07A8 and 0x063D > 0 match exactly. A defrost starts with the compressor
  standing still (0x108, ~1–2 min) and continues with the compressor running in reverse cycle (0x118, modulation
  ~50–60 %) – `stiebel_compressor_running` and `stiebel_heater_defrost_active` are both 1 then (corrected
  2026-11-25, seen at all 10 defrosts of a day). Bit 0x0200
  of 0x0061 and 0x0176 = 65 mark the whole heating cycle including its defrosts.
- 0x063F and 0x033D have no fixed start threshold – their meaning stays **open**; they are not needed for the
  metrics.
- 0x0640 stayed constant (heater 34, boiler/manager 16).

**Consequences** (implemented in the PR "feat!: compressor metrics from verified registers"):

- export 0x063D as `stiebel_compressor_modulation_percent` and drop `stiebel_compressor_speed_rpm` (0x063E is
  always 0, 0x063F is not a speed);
- new `stiebel_compressor_running` from bit 0x10 of 0x07A8 and `stiebel_heater_defrost_active` from bit 0x100;
- `stiebel_heater_defrost_phase` becomes `stiebel_heating_cycle_active` (bit 0x0200 of 0x0061);
- the alert `HeatPumpCompressorStopped` is based on these metrics (e.g. no heating cycle for longer than the
  usual standstill).

### 2026-11-26: Is the electric booster heater on?

**Trigger:** the grid meter shows peaks of ~12 kW for some minutes, about once a day.

**Observation (2026-11-23 … 26):** every peak falls into a hot water charge (23.11. 23:02–23:22, 24.11. 23:38–23:56,
26.11. 07:09–07:27), and only then the heat of the 2nd heat generator for hot water rises
(`stiebel_heat_produced_watt_hours{heat_generator="2",component="water"}`: day counter 0.51 kWh at 23:10 on the 23rd,
1.57 kWh at 08:10 on the 26th; the charge of the 24th only shows in the total counter, +1 kWh at 00:12, because the
day counter is reset at ~00:10 before the last hour is booked). Other charges (24.11. 13:26, 25.11. 09:50, 16:37,
21:19) had no peak and no WE2 heat; WE2 for heating stays 0.

**Conclusion so far:** the booster heater only helps with hot water, and not at every charge. Its energy is
visible (hourly counter resolution), its on/off state is not.

**Next step:** test poll of 0x01CB LAUFZEIT_2WE, 0x0137 KESSELSOLLTEMP_2WE and the raw values of the bit fields
0x07A8 VERDICHTER and 0x01D2 PUMPENSTATUS (besides 0x0176 BETRIEBS_STATUS) – compare during the next charge with a
peak.

**Test in Notbetrieb (2026-11-26 12:40–12:50, compressor off, hot water charge running, PV feeding ~2 kW):**

| Time | Grid meter | 0x07A8 VERDICHTER | 0x0176 BETRIEBS_STATUS | Interpretation |
|---|---|---|---|---|
| until 12:40 | ~0.5 kW | 0x18 | 0x4041 | compressor running, hot water charge (0x4000) |
| 12:40:15 | | 0x08 | 0x5040 | Notbetrieb, compressor off |
| 12:40:45 | phase C +~3 kW | 0x48 | 0x5040 → | 1 heating element |
| 12:42:00 | phase A +~3 kW, total ~4 kW | 0x88 | 0x6040 | 2 heating elements |
| 12:44:15 | phase B +~3 kW, total ~6.75 kW | 0xC8 | 0x7040 | 3 heating elements |
| 12:50:00 (Bereitschaftsbetrieb) | ~0 kW | 0x08 | 0x4000 | all off |

- **0x07A8 bits 0x40/0x80** are the **number of active heating elements** as a 2-bit count (0x40 = 1, 0x80 = 2,
  0xC0 = 3), not one bit per element; the WPM adds one element (one phase each, ~2.9 kW, ~8.7 kW in total) about
  every 1.5 min. **0x0176 bits 0x1000/0x2000** count the same (0x1000, 0x2000, 0x3000).
- 0x01D2 PUMPENSTATUS sets bit 0x0004 in Notbetrieb.
- WE2 counters and 0x01CB LAUFZEIT_2WE (452 from the manager) did not change within 10 min (hourly booking).
  0x0137 KESSELSOLLTEMP_2WE doesn't answer.
- The nightly ~12 kW peaks are 3 heating elements plus compressor and household.
- Exported as `stiebel_booster_heater_stages` (0–3) since 2026-11-26; shown in the web UI ("Heizstäbe").

### 2026-11-26: SPEICHERSOLLTEMP (0x0003) is the effective hot water set point after all

In Bereitschaftsbetrieb 0x0003 dropped to **10 °C** (frost protection) and came back to 48 °C in Programmbetrieb –
it follows the operating mode. That it stayed at 48 °C (the Komfort value) in Eco-Betrieb with an Eco hot water set
point of 47 °C rather means: **Eco-Betrieb only lowers the heating, hot water stays at Komfort**; the Eco hot water
set point (0x0A06) probably applies in the Eco periods of Programmbetrieb. **Open:** confirm during an Eco period
of Programmbetrieb (0x0003 should show 47 °C then). If confirmed, the "effective set point" logic of the web UI and
the dashboard (Eco value in Eco-Betrieb) is wrong and 0x0003 should be shown instead.

### 2026-11-26: When does the booster heater run? Bivalence point hot water

Settings on the WPM (Thomas, 2026-11-26):

| Setting | Hot water | Heating |
|---|---|---|
| Bivalence temperature | **−2 °C** | **−5 °C** |
| Lower operating limit | −20 °C | −20 °C |
| Number of stages (heating elements) | | 3 |
| Delay | | 60 min |

Heating: Hauptmenü › Einstellungen › Heizen › Elektrische Nacherwärmung (breadcrumb truncated on the display).

Registers (test poll 2026-11-26, boiler and manager answer identically):

| Index | can_progs name | Value | Setting |
|---|---|---|---|
| 0x01AC | BIVALENTPARALLELTEMPERATUR_HZG | −5.0 | bivalence temperature heating ✓ |
| 0x01AD | BIVALENTPARALLELTEMPERATUR_WW | −2.0 | bivalence temperature hot water ✓ |
| 0x01AE | BIVALENZALTERNATIVTEMPERATUR_HZG | −20.0 | lower operating limit heating ✓ |
| 0x01AF | BIVALENZALTERNATIVTEMPERATUR_WW | −20.0 | lower operating limit hot water ✓ |
| 0x05A0 | NHZ_ANZAHL_STUFEN | 60 | the **delay** (60 min), not the number of stages – the table is shifted by one here |
| 0x059F | FUSSPUNKT_HEIZKURVE | 3 | the **number of stages** (3) – confirms the shift; 0x05A2 doesn't answer |

No answer: 0x05A1 NHZ_VERZOEGERUNG, 0x0589 NHZ_VERZOEGERUNG_WW, 0x058B NHZ_ANZAHL_STUFEN_WW, 0x05A8/0x05A9
LAUFZEIT_NHZ_WW/_HEIZEN.

Heating: below −5 °C the heating elements may help, but only after the delay of 60 min. Consistent with the data:
the outdoor temperature fell below −5 °C only briefly (minimum −5.7 °C on the morning of 2026-11-24, a few
minutes) and the booster heater's heat for heating (WE2, component heat) stayed 0.

All hot water charges 2026-11-20 … 26 against the outdoor temperature at their start: the three charges below −2 °C
(23.11. 23:03 at −2.4 °C, 24.11. 23:39 at −4.4 °C, 26.11. 07:10 at −3.7 °C) ran with the heating elements, all 17
charges at −0.9 … +6.4 °C without. Below the bivalence point the WPM adds the heating elements to the heat pump for
hot water; the charges are shorter then (17–19 min instead of 30–45 min). Below −20 °C the elements would heat hot
water alone. This explains the high hot water share of the booster heater counter (2.9 of 4.6 MWh since
commissioning).

The WPM's electrical energy counters (EL_AUFNAHMELEISTUNG_*) most likely don't include the heating elements: from
12:15 to 13:15 on 2026-11-26 (Notbetrieb test) they rose by 0.93 kWh while the booster heater's heat (WE2, equal to
its electrical energy) rose by 1.13 kWh – a single comparison so far. The dashboard adds WE2 to the electrical
energy.

Anti-legionella protection: no run visible in the data of 2026-11-07 … 26 (tank never above 50.2 °C, set point never
above 48 °C). The control panel has no anti-legionella setting in the user menus (Thomas, 2026-11-26) – it is either
in the installer level or a built-in function of the WPM. A weekly run (common: once a week to 60 °C, usually
with the heating elements) would have shown up in these 19 days; so it is off, runs less often, or doesn't heat
the tank sensor's zone. A trigger depending on the drawn volume (Thomas) is possible in principle, but the WPM has
no flow meter for hot water – it could only estimate the draw from the charges or the temperature drop.
**Open:** watch for a run (tank > 55 °C or heating elements without a cold start) over
the next weeks.

### 2026-11-27: What does 0x700 send? Test registers after one day

24 h of test values (1-minute steps) correlated with the known metrics; the 0x700 values divided by 10:

| Index (0x700) | Range (raw) | Behaviour | Interpretation |
|---|---|---|---|
| 0xFDF5 | 225–624 | equals the boiler flow temperature (r = 1.00, mean deviation 0.1 K) | **flow temperature** (copy) |
| 0xFDF3 | 227–573 | follows the boiler flow (r = 0.99, 0.8 K) | a second flow temperature (sensor or smoothed value) |
| 0xFDF4 | 276–451 | follows the heat pump return (r = 0.84, 2.4 K) | probably a **return temperature** |
| 0xFE07 | 0–42 | 0 while the heating cycle is off, 25–35 while heating or charging hot water | **not** an outdoor temperature (the first value 2.8 was a coincidence); looks like a **flow rate** (unit unknown) |
| 0xFE09 | 200–220 | 20.0–20.5 in standby, up to 22.0 while running | a temperature near the electronics/hydraulics (open) |
| 0xFE1B | 0–100 | 100 in standby, 0 during hot water charges and defrosts, 0–74 while heating | a valve or pump in % (open) |
| 0xFE1D | 1 / 98–100 | 1 while heating or in standby, **98 during every hot water charge** | **diverter valve** heating/hot water in % |
| 0xFE1E | 0, 1, 3, 7 | 1/3/7 exactly with booster heater stages 1/2/3 | **heating elements as a bit mask** (one bit per element) |
| 0xFE4C | 18 | constant | open |

0x700 thus knows the flow and return, the diverter valve and the single heating elements – rather the hydraulic
part (heat module / internal controller) than the outdoor unit or the MFG. Still listen-only: it only answers the
manager.

Other test registers:

- LAUFZEIT_2WE (0x01CB, manager) = 452 → 453 within the day – a run-time counter of the second heat generator
  (booster heater), most likely hours (see 2026-11-28).
- INFO_TYP (0x019C, boiler) alternates between 129 and 193 (bit 0x40, 4 changes a day) – see 2026-11-28.
- SOFTWARE_NUMMER (0x0199) of the heat module alternates between 446 and 70 (1193 changes a day) while 0x019A
  stays 4 – two different answers to the same request; open.
- BETRIEBS_STATUS (0x0176) and PUMPENSTATUS (0x01D2) as known; the setting registers stay constant.

**Open:** FE07/FE1B/FE09 units; candidates for regular metrics: diverter valve (0xFE1D) and heating element mask
(0xFE1E), once confirmed over a few days.

### 2026-11-28: Two days of test registers

48 h (2026-11-26/27, 1-minute steps):

- **0xFE1D (0x700) = diverter valve** confirmed: > 50 exactly during hot water charges (1 deviation in 2881
  minutes, timing). **0xFE1E (0x700) = heating element bit mask** confirmed: 0/1/3/7 for 0–3 booster stages
  without a single deviation. Both are ready to become regular metrics.
- **INFO_TYP (0x019C, boiler) bit 0x40 = booster heater on**: 129 → 193 at the start of both booster runs
  (26.11. 22:08, 27.11. 06:37 – hot water charges at −3.2/−1.6 °C) and back to 129 at their end (22:24, 06:49).
- **LAUFZEIT_2WE (0x01CB) counts hours**: the only step (452 → 453) came at 26.11. 23:10, after the 16-minute run
  at 22:08; 27 booster minutes in 48 h in total – consistent with an hour counter that keeps the fraction
  internally.
- SOFTWARE_NUMMER of the heat module: 70 in ~87 % of the polls, 446 in ~13 %, independent of the state (heating,
  standby, hot water) and without a pattern. **Cause (candump 2026-11-28):** the answer depends on who asks.
  The manager polls 0x0199 from 0x500 every 10 s (`480#A100FA01990000`) and gets **70**
  (`500#9200FA01990046`); the exporter gets **446** (`500#D200FA019901BE`). The exporter picked up every response
  passively, so the manager's answers overwrote its own. Fix: for indexes the exporter requests itself, only
  responses addressed to 0x680 count; other indexes and the listen-only units are still picked up passively.
  What 70 means to the manager is open. Opening the bus participants menu on the panel sent no request – the
  panel apparently shows values the manager already has.
- 0xFE07, 0xFE1B and 0xFE09 within heating cycles: only weak correlations with fan, flow temperature and spread
  (|r| ≤ 0.43) – no known metric explains them. 0xFE07 stays the flow rate candidate (no flow metric to compare
  with). 0xFE4C stays 18.

### 2026-11-28: Panel menu "Analyse Wärmepumpe" (expansion valve, inverter)

The panel (Hauptmenü › Diagnose › Analyse Wärmepumpe) shows 13 values on three pages. candump while paging
through it: the panel reads them from **0x514** – a participant that never showed up before and answers requests
(probably a second address of the heat module). Mapped by value (photos and candump a few minutes apart, a
defrost started during the candump, so the valve values differed):

| Index | can_progs name | Panel | Scale | candump / photo |
|---|---|---|---|---|
| 0x07F3 | SOLLWERT_UEBERHITZUNG | Soll-Überhitzung | 0.1 K | 68, 69 / 6.4 °C |
| 0x07F4 | ISTWERT_UEBERHITZUNG_VERDAMPFER | Ist-Überhitzung-V | 0.1 K | 17, −202 / 6.2 °C |
| 0x033D | INTEGRAL_REGELABWEICHUNG | Regelabweichung | 0.1 K | −51, −271 / −0.1 K – equals actual − set point (1.7 − 6.8, −20.2 − 6.9) |
| 0x07F7 | P_ANTEIL_EXV | P-Faktor | 0.01 | 86, 100 / 0.99 |
| 0x07F8 | I_ANTEIL_EXV | I-Faktor | 0.01 | 82, 100 / 0.82 |
| 0x07F9 | D_ANTEIL_EXV | D-Faktor | 0.01 | 100 / 1.00 |
| 0x07F6 | VORSTEUER_OEFFNUNGSGRAD | Vorsteuer-Öffnungsgrad EXV | 0.1 % | 80 / 25.9 % |
| 0x07CA | EXV_OEFFNUNGSGRAD | Öffnungsgrad EXV | 0.1 % | 70 / 21.1 % |
| 0xC1E6 | – | Umgebungstemperatur INV | 0.1 °C | 362 / 36.1 °C |
| 0xC1E7 | – | Temperatur INV-Verdichter | 0.1 °C | 441 / 43.8 °C |
| 0xC2C2 | – | Temperatur INV-Lüfter | 0.1 °C | 377 / 37.8 °C |
| 0xC2C3 | – | Öffnungsgrad Bypassventil | 0.1 % | 157 / 15.6 % |
| 0x06B4 | TEST_OBJEKT_115 | Strom Motor | 0.1 A | 82 / 8.2 A |

This also explains 0x033D (test value of the heat module since 2026-11-24): it is the control deviation of the
superheat controller of the electronic expansion valve, not an integral.

Seen in the same candump: 0x500 **writes** to the manager every ~2 s – 0x0A36 ("EINGANG14", fell from 48.4 to 34.2
during the defrost), and at the start of the defrost 0x0060, 0x0067, 0x07F2 (BETRIEBSART_WP = 1), 0x068D, 0xC2C4.
The panel reads the operating mode and 0x0122–0x0126 from the manager and 0x011A, 0x000C, 0x000E, 0x0016 from the
boiler for its start screen.

Next: the 13 indexes are test values (heat module and 0x514) to see which address answers and whether the scaling
holds over heating cycles and defrosts. Candidates for regular metrics: motor current, EXV opening, superheat,
inverter temperatures.

First minutes with 2.7.1-snapshot.c3e1d59 (filter for answers addressed to the exporter + the analysis indexes):

- SOFTWARE_NUMMER of the heat module stays **446** – the alternation with 70 is gone.
- The heat module (0x500) answers all 13 analysis indexes itself, with the same values as 0x514 (differences of
  1–2 digits from the timing). 0x514 answers the manager's registers like the manager (software 390/13, the
  bivalence settings) and the heat module's registers like the heat module – it looks like an address of the
  WPM3 that passes requests on to the heat pump. Polling 0x514 is therefore redundant; it can be dropped from the
  test units again.

### 2026-11-29: Night 28./29.11. (22:00–07:00, −2.8 … +0.2 °C)

- Compressor on 94 % of the time; 5 defrosts of 4 min each (23:03, 00:46, 02:21, 04:00, 06:14 – every 1.5–2 h); no
  hot water charge, no booster heater.
- One stop without defrost, 05:04–05:25: the flow stayed 2.5–3 K above its set point (38–39 °C vs. 35.9 °C) while
  the modulation went down to 36 %, then the heating cycle ended (BETRIEBS_STATUS 65 → 0, fan in standby). Restart
  at 05:26 after the return had cooled to 29.8 °C, with 100 % modulation for a few minutes. A regular stop at low
  load, not a fault; no alert fired.
- Analysis values while running: motor current 8.9 A on average (up to 10.4 A), EXV 25.5 % on average,
  superheat set point 6.4 K (up to 7.7), actual superheat 6.4 K on average, bypass valve 13–18 %; inverter
  ambient 35.5–40.4 °C, compressor 33–50 °C, fan 30–41 °C. During defrosts the actual superheat jumps to −14 … +66 K
  (control off). 0x033D = actual − set point confirmed over the night (mean deviation 0.18 K, timing).
- SOFTWARE_NUMMER of the heat module 446 in all 541 minutes; 0xFE1D and 0xFE1E without a single deviation.
- The motor current only loosely follows the modulation (r = 0.42 while running) – not usable as a simple
  proxy for the modulation; compare it with the WPM's power counters next.

### 2026-11-29: What do the inverter temperatures measure?

The heat pump stands outside, the fan sits in front of the inverter. Data since 28.11. 22:00 (outdoor −3.1 … +0.2 °C,
correlations while the compressor runs):

| Index | Panel | Range | Behaviour | Interpretation |
|---|---|---|---|---|
| 0xC1E7 | Temperatur INV-Verdichter | 31.9–62.8 °C | follows the motor current (r = 0.74) and the hot gas (0.73); falls by 8–20 K within 20 min of a stop | heat sink of the **compressor power stage** |
| 0xC2C2 | Temperatur INV-Lüfter | 29.4–45.7 °C | follows the hot gas (0.81), less the current (0.46); falls when the fan stops (defrost, standstill) | **power stage of the fan motor** (likely on the same heat sink) – not the air at the fan |
| 0xC1E6 | Umgebungstemperatur INV | 35.5–49.7 °C | hardly follows the current (0.07); **rises by 1.5–3 K during a stop** | **air inside the inverter housing** – cooled by the fan's air flow while running, heated by the residual heat of the power stages when it stops |

None of them falls below ~30 °C even after an hour of standstill (08:00–09:04) at −3 °C – the housing cools down
slowly or is kept warm (condensation protection?). The web UI labels them "Endstufe Verdichter", "Endstufe Lüfter"
and "Inverter innen", with the panel's name in the tooltip.

### 2026-11-29: First frame log (-log-frames, 11:00–13:15 UTC)

Everything the participants exchange besides the exporter (counts per 2 h 15 min). New findings:

- **0x700 is an actuator, commanded by the manager:** the manager *writes* 0xFE1B (0–100), 0xFE1D (diverter valve) and
  0xFE1E (heating element bit mask) to 0x700, and 0x700 confirms them. 0xFE07 is read by the manager *and* by the
  heat module (0x500 → 0x700), i.e. a measurement both need (flow rate candidate). The manager polls 0xFDF3–0xFE4C
  every 5 s.
- **The manager sends the heat pump its flow set point:** 0x180 writes HILFSKESSELSOLL (0x01D7, 34.5–35.0 °C) to 0x500
  every ~10 s, and 0x480 writes SPEICHERBEDARF (0x005F, 0 / 512 = hot water demand) and
  INTEGRAL_REGELABWEICHUNG_RELATIV (0x0917, −995 … 999) – candidates for regular metrics.
- **Run-time counters of the heat module** (polled by the manager every few minutes): LZ_VERD_1_HEIZBETRIEB (0x07FC)
  8394 h, LZ_VERD_1_WW_BETRIEB (0x0802) 4146 h, LZ_DHC12 (0x0805) 455 h (≈ LAUFZEIT_2WE 453 h of the booster heater),
  LAUFZEIT_DHC1/2 (0x0259/0x025A) 56 h each, ABTAUZEIT_VERD1 (0x0808) 186 h; compressor 2 and cooling all 0. Units
  assumed hours (0x07FC decoded with the table's TypeMilVal as 8.394).
- The heat module writes to the manager: 0x0A36 (EINGANG14, 23.1–55.7, every ~2 s), BETRIEBSART_WP (0x07F2, 0–6),
  ABTAUUNGAKTIV, SCHALTFKT_IWS, SONDERKREIS_STATUS, 0x068D, 0xC2C4 – mostly on state changes; and KUEHLFUNKTION
  (0x063B) to an unknown 0x380.
- The manager polls 0x0669 (TEST_OBJEKT_40, 1444–7879, changing) from the heat module every ~10 s – meaning open.
- The panel (0x100) only reads outdoor, tank and return temperature from 0x180 and gets the time from the manager.
- The heat module answers the manager's 0x0199 with 70 although it reports 446 to the exporter, and the manager writes
  0x0199 = 331 / 0x019A = 13 (its own software 390-13?) to it – the 70 is probably something else.

**Open:** what 0x0669, 0x0A36 and 0xFE1B are; check the run-time counters against the panel (Diagnose › Laufzeiten?);
HILFSKESSELSOLL vs. stiebel_heating_flow_setpoint_celsius (35.9 °C at the same time).

### 2026-11-30: Night 29./30.11. – how the manager switches the compressor

29.11. 14:15 – 30.11. 07:35, outdoor −0.3 … +1.9 °C. At this mild weather the compressor cycles: ~45 min on,
~40 min off (51 % on time), 10 defrosts, 3 hot water charges (16:38, 23:14, 06:40; 27–37 min, no booster heater –
always above the −2 °C bivalence point). Values of the frame log per state (2-minute samples, state from 0x07A8
and the diverter valve 0xFE1D):

- **INTEGRAL_REGELABWEICHUNG_RELATIV (0x0917, manager → heat module) is the start/stop integral:** it falls while
  the compressor stands and **starts it at about −1000** (−992, −935, −998, …), rises while it runs and **stops it at
  about +1000** (983, 971, 999, …); it is reset to ~0 at every switch and stays 0 during hot water charges. The
  integral of the deviation from the flow set point (unit unknown) – the switching logic behind the cycles.
- **SPEICHERBEDARF (0x005F, manager → heat module) is the heat request, not hot water:** 512 (bit 0x200) whenever the
  compressor runs, heating or hot water (r = 0.94 with running), 0 while it stands.
- **LAUFZEIT_VERD_BEI_SPEICHERBEDARF (0x081D, manager → heat module) is the hot water request:** written once as 1
  about 3 min before every hot water charge (16:35, 23:10, 06:37) and as 0 at its end (17:12, 23:39, 07:04). During
  the charges the manager also writes BITSCHALTER (0x0073) = 0 every ~10 s.
- **BETRIEBSART_WP (0x07F2, heat module → manager):** 0 = off, 3 = compressor running (heating *and* hot water),
  1 = defrost, 6 briefly before a start.
- **0x0A36 (EINGANG14, heat module → manager every ~2 s)** is a refrigerant temperature: 23–73 (÷10 °C), follows the
  high pressure (r = 0.97 while running) and the heat pump's flow (0.95); ~51 °C while heating, ~62 °C during hot
  water. Probably the condensing temperature (the values come in discrete steps; they don't match a plain R410A
  saturation table).
- **KUEHLFUNKTION (0x063B, heat module → 0x380)** is 0 while standing and 0–76 while running – looks like the speed
  demand to an unknown participant 0x380 (the inverter?), which the heat module also asks for 0x063D.
- **0xFE07 (0x700)**: 0 while standing, ~25 while running, ~28 during defrosts (the water keeps flowing) – flow rate
  of the heating water stays the best guess. **0xFE1B (manager → 0x700)**: 100 while standing, 0–68 while running,
  0 during defrosts – exactly inverse to the compressor (r = −0.92); open.
- HILFSKESSELSOLL (0x01D7) stays 34.0–35.0 °C all night, independent of the state – a set point, not used for the
  switching above. 0x0669 (1444–8099) and 0x02CA (280–405) still without an interpretation.

Exporter side: SOFTWARE_NUMMER of the heat module 446 in all 1042 minutes, 0xFE1D/0xFE1E without deviation, no
booster run, so LAUFZEIT_2WE stayed 453, tank max 49.0 °C (no anti-legionella run).

### 2026-12-01: Day 30.11./1.12. – set point, hot water priority, 0x0669, circulation pump

30.11. 09:40 – 1.12. 09:45, outdoor +0.5 … +4.7 °C, 17 heating cycles (20–76 min, on 59 %), 11 defrosts, 3 hot water
charges (16:16 62 min, 23:12 29 min, 05:58 27 min), no booster heater, tank ≤ 49.0 °C.

- **HILFSKESSELSOLL (0x01D7) is the heating curve set point:** equal to KESSELSOLLTEMP (0x0002) in 93 % of the minutes,
  otherwise ±0.1 K (timing), and it keeps the heating value during hot water charges. So
  `stiebel_heat_pump_flow_setpoint_celsius` duplicates `stiebel_heating_flow_setpoint_celsius` (the 34.5 vs. 35.9 °C
  of 2026-11-29 were from different moments).
- **Hot water has priority and interrupts heating:** when the hot water request (0x081D) is set, a running heating
  cycle stops at once with the integral half way (553, 608), the compressor restarts ~3 min later for the charge
  (integral held at 0). After the charge the next heating cycle starts after ~40 min with the integral still at about
  0 (−19, −12, 0) – not via the −1000 threshold – and then runs long (60–75 min) until +1000. (Stops at ~0 without hot
  water were a sampling artifact, see 2026-12-02.)
- **0x0669 (polled by the manager every ~10 s) = modulation × 100:** r = 0.98 with SOLLDREHZAHL_VERDICHTER_2 while
  running, 2353 / 2921 / 3895 / 5030 / 5876 / 6619 at 20 / 30 / 40 / 50 / 60 / 70 % (slope 102 per %); it keeps its
  last value while the compressor stands. Either the modulation in 0.01 % or a speed in rpm (100 % ≈ 10 000 rpm).
- **0xFE1B is most likely the PWM signal of the circulation pump, 0xFE07 its flow:** they move exactly against each
  other (r = −0.93): 0xFE1B 100 while standing (pump off) and 0–68 while running, 0xFE07 0 while standing and ~25 while
  running. High-efficiency pumps with a heating PWM profile run faster the *lower* the PWM duty cycle and stop at ~100 %.
- **0x514 forwards requests via 0x480:** since the analysis indexes left the test indexes (3.6), the frames
  `0x480 → 0x500 read 0x06B4/0x07CA/0x07F3/…` are gone – they were the exporter's test requests to 0x514, passed on
  by the manager. 0x514 is a gateway address of the WPM3.
- 0x0A36 follows the inverter compressor stage temperature (0.95), the hot gas (0.93) and the high pressure (0.89);
  0x02CA still without a clear relation.

### 2026-12-02: Day 1./2.12. – start/stop integral at 15 s resolution (correction)

1.12. 09:45 – 2.12. 09:55, outdoor −0.9 … +3.6 °C, 18 heating cycles (7–105 min, avg 47, on 59 %), 13 defrosts, 3 hot
water charges (14:25 49 min with tank 41.1 → 48.7 °C, 22:48 31 min, 05:53 26 min), no booster heater, tank 40.5–49.0 °C.
Compressor current avg 9.3 A while running (max 13.2), modulation up to 97 %, superheat 1.5–59.6 K (avg 6.3), high
pressure 19.3–36.9 bar, no scrape gaps.

Rechecked all heat request edges since 2026-11-30 08:45 UTC with `step=15s` instead of minute samples:

- **Heating starts always come at the −1000 threshold:** every start that does not follow a hot water charge has the
  integral at −980 … −996 in the last sample before the start; `stiebel_heating_cycle_active` follows 15–30 s later.
  The "start integral ≈ 0" values of the minute data were the value right after the reset (sampling artifact).
- **Heating stops always come at the +1000 threshold:** every stop without hot water has max(integral, 5 min) of
  +970 … +998. The stops "at ~0" (incl. 10:45 and 15:41 on 30.11. claimed above) are the ends of hot water charges:
  the heat request is active again during the charge and drops when the charge ends, with the flow ~20 K above the
  heating set point and the integral held at 0. There is **no** additional stop criterion – the entry of 2026-12-01 is
  wrong on this point.
- **Exceptions are tied to hot water only:** a hot water request interrupts a running cycle with the integral mid-way
  (553, 608, −176, −112 – positive or negative), and the first heating start ~40 min after a charge comes with the
  integral at 0 (min over 5 min = 0), i.e. without the −1000 threshold.

### 2026-12-06: Days 1.–5.12. – motor current vs. electricity counter

Outdoor daily mean −0.1 … +5.9 °C, 15–17 heating cycles and 3–4 hot water charges per day, compressor on 52–67 %,
7–14 defrosts per day, no booster heater, tank 39.5–49.0 °C, no scrape gaps, no publish errors, no log lines besides
frames. Frame log: no new sender/receiver/index combinations compared with 2.12.

The day counters of the manager (`…_watt_hours{time_frame="day"}`) reset at **00:12 local time** (its clock is 12 min
behind), `time_frame="total"` is only updated at that moment (whole kWh). Day values therefore have to be read right
before 00:12 (`increase()` or the total at midnight give shifted values).

| Day | Outdoor | Electricity heating / hot water | Heat heating / hot water | COP | ∫ I dt | Wh per Ah | ∫ I·mod dt | Wh per A·%·h |
|---|---|---|---|---|---|---|---|---|
| 1.12. | 1.4 °C | 16.6 / 3.0 kWh | 76.3 / 12.8 kWh | 4.55 | 129 Ah | 152 | 5941 | 3.30 |
| 2.12. | 3.8 °C | 11.9 / 2.2 kWh | 61.7 / 10.5 kWh | 5.11 | 113 Ah | 125 | 4448 | 3.17 |
| 3.12. | 5.9 °C | 9.6 / 2.3 kWh | 57.5 / 11.3 kWh | 5.78 | 108 Ah | 110 | 3604 | 3.31 |
| 4.12. | 1.8 °C | 18.6 / 3.1 kWh | 85.5 / 13.3 kWh | 4.56 | 144 Ah | 151 | 6522 | 3.32 |
| 5.12. | −0.1 °C | 20.9 / 3.6 kWh | 87.0 / 15.7 kWh | 4.19 | 148 Ah | 165 | 7761 | 3.16 |

- **The motor current (0x06B4) is the phase current behind the inverter, not the mains current:** energy per Ah
  varies by 50 % between the days (110–165 Wh/Ah; regression slope 286 Wh/Ah with an intercept of −18 kWh), so there
  is no fixed voltage. The inverter raises the motor voltage with the speed (V/f).
- **Current × modulation gives the power:** the daily integral of `current × modulation` matches the counter within
  ±3 % (3.16–3.32 Wh per A·%·h, r = 0.996, intercept 0.5 kWh/day ≈ 22 W for fan, electronics, standby):
  **P ≈ 3.2 W × I [A] × modulation [%]**, e.g. 10 A at 100 % ≈ 3.2 kW. That gives an electrical power estimate with
  15 s resolution, where the counter only yields day sums.
- The split into heating and hot water fits less well (2.0–3.4 for hot water): the hot water counter has few kWh per
  day and the assignment by `stiebel_hot_water_request` is coarse.

**Clock of the manager (frame log):** the manager (0x480) broadcasts its time as writes, little endian
(`0x1E00` = 30):

| Index | Name | To | Interval |
|---|---|---|---|
| 0x0126 | MINUTE | 0x519 (group) and 0x100 (control panel) | at every minute change |
| 0x0125 | STUNDE | 0x100 | at every hour change |
| 0x0122 | TAG | 0x100 | at every day change |
| 0x0126, 0x0125, 0x0122, 0x0123, 0x0124 | MINUTE, STUNDE, TAG, MONAT, JAHR (+2000) | 0x519 | as a block every 1–6 min (~410 per day) |

WOCHENTAG (0x0121) and SEKUNDE (0x0127) never appear. The minute change comes at second 59 of the real minute and the
manager is 9 minutes behind (2026-12-06 08:38:59 CET → 08:30), so its clock runs **8 min 59 s slow**; the day
counters reset shortly after its midnight. `stiebel_manager_clock_offset_seconds` measures the offset passively
(minute change for the seconds, the block for hours and date). With `-web-write` the web UI can set the clock: at
the next full system minute it writes STUNDE and MINUTE (and the date fields that differ) to the manager –
tested on 2026-12-06 (3.7.0, `-manager-timezone Europe/Berlin` because the host runs on UTC):

- Offset before −539.3 s. Write of STUNDE = 9 and MINUTE = 9 to 0x480 at 09:09:00.06 CET.
- About 1.3 s later, at 09:09:01.36, the manager broadcast MINUTE and STUNDE to 0x519 and to the
  control panel (0x100), and 0x180 sent DATUM (0x000A, `0x060C` = day 6, month 12) and UHRZEIT (0x0009, `0x0909` =
  09:09) to 0x319.
- The manager restarts its seconds with the write: its minute change moved from second 59.2 to second 1.98 of the
  system minute. Offset afterwards −2.0 s (−1.4 s in the first minute, measured from the immediate broadcast).
- So the manager takes clock writes from 0x680 without any further handshake; the remaining ~2 s are its processing
  time and can't be written away (no seconds register).

Date test on the same day: `cansend can0 680#9000FA01220500` (TAG = 5 instead of 6) at 09:17:57.81.

- The manager took it within 30 ms: DATUM `0x050C` to 0x319, TAG = 5 to 0x519 and 0x100; the offset went to
  −86 458 s once the next block arrived (09:19:30).
- **Any clock write restarts the manager's seconds, also one of TAG only:** its minute change moved from second 1.1
  to second 58.2 of the system minute – the extra 58 s. Clock writes therefore belong at a full minute.
- Back with the web UI at 09:27:00.1: the exporter wrote TAG, STUNDE and MINUTE (`offset_before=-24h0m58.2s`); the
  manager broadcast the full block with TAG = 6 0.7 s later. Offset afterwards −0.8 s, then −0.3 s.
- The day and total counters for electricity and heat did not change through either date change (no reset, no
  carry-over). MONAT and JAHR were not written, they take the same path.

### 2026-12-06: Unknown registers against the known metrics (24 h, 1 min means)

Frame log (Loki) correlated with the Prometheus metrics, 5.12. 10:40 – 6.12. 10:40, by state (heating, hot water,
defrost, standstill).

| Index | Elster name | Path | Result |
|---|---|---|---|
| 0x02CA | MATERIALNUMMER_HIGH | manager → heat module, ~10 s | **return temperature of the manager × 10**: r = 0.999, mean difference 0.00 K, mean absolute 0.09 K in every state. The manager passes its return sensor on. |
| 0xFDF5 | ANTILEGIONELLEN_ZEITPUNKT | 0x700 → manager | **flow temperature of the manager × 10**: r = 0.990, median difference 0.0 K in every state |
| 0xFDF3 | STATUS_MULTIFUNKTIONSAUSGANG | 0x700 → manager | a second flow temperature: r = 0.982 with the manager's flow, 0.3 K below 0xFDF5 while running and 0.9 K below at standstill – a neighboring sensor (e.g. behind the booster heater / buffer), not the heat pump's own flow (differs by up to 20 K) |
| 0xFDF4 | MODE_MULTIFUNKTIONSAUSGANG | 0x700 → manager | a temperature, 27.5–45.1 °C, **still open**: 1.8 K below the heat pump's return while heating (r = 0.87), 42 °C median during hot water charges (3 K below the tank), 30 °C at standstill |
| 0x068D | TEST_OBJEKT_76 | heat module → manager, on change | **electrical power in 0.1 kW**: r = 0.98 with 3.2 W × current × modulation, slope 0.996, offset +0.07 kW (the fan); 0 at standstill, up to 3.3 kW |
| 0x063B | KUEHLFUNKTION | heat module → 0x380, on change | **compressor modulation in %**: slope 0.97, offset 0.06 against `stiebel_compressor_modulation_percent` while running (46/45, 65/65, 77/76) |
| 0xFE09 | – | 0x700 → manager | **not a room temperature**: 20.0–20.1 at standstill, 21.6–21.8 while the heat pump runs, and it jumps between the two within 1–3 min of a start or stop. Fits a **system pressure in 0.01 bar** (2.00 bar, +0.17 bar with the circulation pump running) – to be checked against the pressure shown at the control panel or a manometer |

**Installation documents (photos 2026-12-06):**

- Expansion vessel sticker: pre-charge (Vordruck) **1.2 bar**, checked 2020–2025. A system pressure of about 2.0 bar
  is plausible with it, which supports 0xFE09 = system pressure in 0.01 bar (still to be read at the manometer).
- Hydraulic module HM, 3-phase: booster heater (DHC) **2.9 / 5.8 / 8.7 kW** on L1 / L1+L2 / L1+L2+L3. This matches
  0xFE1E = 1 / 3 / 7 (one bit per phase); booster power ≈ 2.9 kW × stages. 0x068D (electrical power of the heat
  module) does not include it.
- Sensor inputs X2 of the HM (candidates for 0xFDF3/0xFDF4): T(MK) mixer circuit, T(Aussen), T(WW), T(KOLL),
  T(KUE)/T(WW) (flow for cooling or lower tank sensor with solar), T(2.WE) second heat generator, T(Puffer) buffer.
  Outputs X4: hot water charge pump, circulation/2nd heat generator, mixer, mixer circuit pump, heating circuit pump,
  cooling/solar, 2nd heat generator, EVU release input.
- Type plate of the manager: WPM 3, order no. 303623, no. 9436-000871, V39013.
- Terminal block X2 of the HM (photo 2026-12-07): wired are **T(Aussen)**, **T(WW)** and **T(Puffer)** (confirmed by
  the control panel, see below). Fernb.1/3, T(MK), T(KOLL), T(KUE)/T(WW) and T(2.WE) are free – no mixer circuit,
  no solar, no cooling sensor. Without a buffer tank the buffer sensor is the **heating return sensor**: the panel
  shows PUFFERISTTEMPERATUR = RÜCKLAUFISTTEMPERATUR. 0xFDF3 and 0xFDF4 therefore come from sensors inside the HM
  or the heat pump. X1 (CAN) carries several red/black twisted pairs (bus to outdoor unit, control
  panel and the exporter).

### 2026-12-07: Control panel menu "Info › Anlage › Heizung" mapped to indexes

While the menu is open, the control panel (0x100) requests its values from the manager (0x180); the frame log
shows those requests at the moment of the photos (12:39 CET), so each line can be matched to its index:

| Display | Value | Index (0x180 → 0x100) | Raw | Scale |
|---|---|---|---|---|
| RÜCKLAUFISTTEMPERATUR WP | 27.6 °C | 0x06AC (TEST_OBJEKT_107) | 276 | ÷10 |
| VORLAUFISTTEMPERATUR | 36.2 °C | 0x06A2 (TEST_OBJEKT_97) | 362 | ÷10 |
| RÜCKLAUFISTTEMPERATUR | 30.2 °C | 0x0078 PUFFERTEMP_UNTEN1 / 0x02CA | 30.2 / 302 | – / ÷10 |
| FESTWERTSOLLTEMPERATUR | AUS | 0x01C0 FESTWERT | 144 | marker for "off" |
| PUFFERISTTEMPERATUR | 30.2 °C | 0x0078 PUFFERTEMP_UNTEN1 | 30.2 | – |
| PUFFERSOLLTEMPERATUR | 34.2 °C | 0x01D5 PUFFERSOLL | 34.2 | – (= heating flow set point) |
| **HEIZUNGSDRUCK** | **1.59 bar** | **0x0674 (TEST_OBJEKT_51)** | 159 | ÷100 |
| **VOLUMENSTROM** | 0.00 l/min | **0x0673 (TEST_OBJEKT_50)** | 0 | probably ÷100, to confirm while the pump runs |
| ANLAGENFROST | 4.0 °C | 0x0A00 AUSSEN_FROSTTEMP | 4 | – |

Also requested on the way through the menu: 0x06A0 (362) and 0x06A1 (355), 0x06A4 (0), 0x068F (1), the bivalence
points 0x01AC −5, 0x01AD −2, 0x01AE −20, 0x01AF −20 °C.

- **0xFE09 is not the heating pressure** (200 vs. 1.59 bar on the display) – still unknown.
- **0xFDF4 ≈ RÜCKLAUFISTTEMPERATUR WP** (27.8 vs. 27.6 °C at the same moment): the return sensor of the heat pump in
  the HM. 0xFDF5 (36.1) ≈ VORLAUFISTTEMPERATUR, 0xFDF3 (35.1) a second flow sensor.
- Candidates for regular metrics: heating pressure 0x0674 and flow rate 0x0673 from 0x180 (to be checked whether
  the manager answers them to 0x680 as well).
- Manometer of the heating circuit (Caleffi 0–4 bar, class 1.6 = ±0.06 bar, photo 2026-12-07): about **1.6 bar**,
  matching HEIZUNGSDRUCK 1.59 bar (0x0674). Green range ~1.5–2.5 bar, red mark at 3 bar (safety valve), red drag
  pointer ~1.0 bar. With the expansion vessel pre-charge of 1.2 bar the minimum cold fill pressure is ~1.5 bar
  (pre-charge + 0.3 bar). Possible alert thresholds: warning below 1.3 bar, critical below 1.0 bar, warning above
  2.5 bar.

### 2026-12-07: Verified with 3.9.0 during a hot water charge

The panel (Info › Anlage › Heizung) and `stiebel_heating_pressure_bar` / `stiebel_heating_flow_rate_liters_per_minute`
showed the same values: **1.88 bar** (0x0674 = 188) and **14.29 l/min** (0x0673 = 1429) – both scales (÷100) are
confirmed. The pressure rises from 1.59 bar (pump off, cold) to 1.88 bar while charging at 50 °C.

The third page of the menu, matched the same way (0x180 → 0x100 at 13:16 CET):

| Display | Value | Index |
|---|---|---|
| AUSSENTEMPERATUR | 1.9 °C | 0x000C |
| ISTTEMPERATUR HK 1 | 27.9 °C | 0x02CA (279, ÷10) – the heating circuit is controlled on the return sensor (T(Puffer)) |
| SOLLTEMPERATUR HK 1 | 34.0 °C | 0x01D7 HILFSKESSELSOLL |
| VORLAUFISTTEMPERATUR WP | 50.7 °C | 0x06A0 / 0x06A1 (507–511, ÷10) |
| VORLAUFISTTEMPERATUR NHZ | 50.8 °C | 0x06A0 / 0x06A1 – flow behind the booster heater (Nachheizstufe) |

At the same moment 0xFDF3 = 50.8, 0xFDF5 = 51.1 and 0xFDF4 = 41.8 (RÜCKLAUFISTTEMPERATUR WP 41.4): 0x700 reports
**0xFDF3 ≈ flow of the heat pump, 0xFDF5 ≈ flow behind the booster heater (NHZ), 0xFDF4 ≈ return of the heat pump**.

### 2026-12-07: Control panel menu "Info › Wärmepumpe" mapped to indexes

The control panel reads this menu from **0x514** (the gateway address of the manager). 0x514 answers some indexes
itself (values the manager polls anyway) and forwards the others as 0x480 → 0x500 reads to the heat module. Matched
with the frame log at 13:22–13:24 CET during a hot water charge:

| Page | Display | Value | Index | Raw | Scale | Exported? |
|---|---|---|---|---|---|---|
| Prozessdaten | RÜCKLAUFTEMPERATUR | 47.2 °C | 0x0016 | | | yes (return, manager) |
| | VORLAUFTEMPERATUR | 52.1 °C | 0x01D6 WPVORLAUFIST | | | yes (flow, manager) |
| | FROSTSCHUTZTEMPERATUR | 68.5 °C | **0x0A36** EINGANG14 | 685 | ÷10 | no – the "condensing temperature" hypothesis is wrong, the panel calls it frost protection temperature |
| | AUSSENTEMPERATUR | 0.5 °C | 0x0662 | 5 | ÷10 | outdoor sensor of the heat pump (manager's: 0x000C) |
| | VERDAMPFERTEMPERATUR | −0.3 °C | 0x07A9 VERDAMPFERISTTEMP_KOMPENSIERT | −3 | ÷10 | no |
| | SAUGGASTEMP VERDICHTER | 4.9 °C | 0x06D9 | 49 | ÷10 | no |
| | HEISSGASTEMPERATUR | 109.4 °C | 0x0265 | | | yes |
| | ÖLSUMPFTEMPERATUR | 95.2 °C | 0x0A39 EINGANG17 | 952 | ÷10 | no |
| | DRUCK NIEDERDRUCK / HOCHDRUCK | 6.34 / 34.28 bar | 0x07A7 / 0x07A6 | 63.4 / 342.8 | ÷10 | yes |
| | WP WASSERVOLUMENSTROM | 14.3 l/min | 0x02E2 WE_KONFIGURATION | 143 | ÷10 | no (manager's 0x0673 is exported) |
| | STROM INVERTER | 10.5 A | 0x06B2 | 105 | ÷10 | no – input current of the inverter (0x06B4 = motor current) |
| | SPANNUNG INVERTER | 224.5 V | 0x06B1 | 2245 | ÷10 | no |
| | ISTDREHZAHL / SOLLDREHZAHL VERDICHTER | 54 / 54 Hz | 0x06EB / 0x06EC | 54 | – | no |
| | SOLLDREHZAHL / ISTDREHZAHL LÜFTER | 11 / 11 Hz | 0xC283 / 0xC281 | 11 | – | no |
| | VERDAMPFEREINGANGSTEMPE(RATUR) | 6.1 °C | 0xC2BF | 61 | ÷10 | no |
| Laufzeit | VD HEIZEN | 17149 h | 0x07FC LZ_VERD_1_HEIZBETRIEB | 17.149 | ×1000 (decoded value) | no |
| | VD WARMWASSER | 3959 h | 0x0802 | 3959 | – | no |
| | VD ABTAUEN | 189 h | 0x0808 ABTAUZEIT_VERD1 | 189 | – | no |
| | NHZ 1 / NHZ 2 / NHZ 1/2 | 58 / 58 / 330 h | 0x0259 / 0x025A / 0x0805 | | – | no |
| | ZEIT ABTAUEN | 4 min | 0x0807 ZEITDAUER_LETZTE_ABTAUUNG | 4 | minutes (0x514) | yes, from the heat module, which answers in seconds (109–267 s over 7 days) |
| | STARTS ABTAUEN | 8212 | 0x0806 | | | yes |
| Starts | VERDICHTER | 40567 | **0x071C (thousands) + 0x071D** | 40 / 567 | 1000 × hi + lo | no |
| Leistungsaufnahme, Wärmemenge | VD/NHZ day and total | | 0x091A–0x0931 | | | yes |

Inverter input power at that moment: 224.5 V × 10.5 A = 2.36 kW.

0x514 and the heat module answer some indexes differently: 0x0807 in minutes (0x514) vs. seconds (0x500), the
operating hours 0x07FC/0x0802 as on the panel (17149 h / 3959 h) at 0x514 vs. 8475 / 4157 at the heat module (its
own counters, probably since a replacement). The exporter reads the panel's values from 0x514 (unit "gateway").

### 2026-12-08: First night with 3.10.0 (gateway metrics)

7.12. 13:49 – 8.12. 08:02 CET, outdoor about 1–2 °C, no booster heater, no scrape gaps or publish errors.

- **Counters are consistent:** `stiebel_compressor_starts` +13 = 13 heating cycles; operating time compressor heating
  +9 h, hot water +1 h (whole hours) against 10.5 h of `stiebel_compressor_running`.
- **Compressor frequency = modulation:** `stiebel_compressor_frequency_hertz` / `stiebel_compressor_modulation_percent`
  = 1.00 while running, so the "modulation" (SOLLDREHZAHL_VERDICHTER_2) is the speed in Hz; up to 75 Hz tonight.
- Fan: 11 Hz ≈ 0.13 × fan speed in %. Heating pressure 1.59–1.94 bar, flow rate 13.6 l/min on average while running
  (max 22.2). Inverter voltage 220–240 V. Oil sump 45–102 °C.
- Refrigerant temperatures while running: suction gas 7.1, evaporator 3.3, evaporator inlet 6.5 °C (suction gas −
  evaporator 3.8 K vs. controlled superheat 6.2 K); at standstill 24–34 °C – the sensors warm up after a stop (heat
  from the compressor/inverter, refrigerant migration), not meaningful then.
- **Electrical energy disagrees:** ∫ inverter voltage × input current is 1.6–1.9 × the manager's electricity
  counter (13:52–23:57: 13.2 vs. 8.3 kWh; 00:05–08:01: 8.3 vs. 4.5 kWh). COP with the counter 4.9 / 5.7, with V × I
  3.1 / 3.1. The counter, the estimate 3.2 W × current × modulation (fitted to it) and 0x068D (heat module's own
  power) agree with each other; V × I is apparent power (power factor < 1) and may be a different quantity. A
  COP of 5–5.7 at 1–2 °C outdoor is implausibly high, ~3 is typical – so the counter (calculated by the manager,
  not metered) probably underestimates. To be settled with a real meter (heat pump tariff meter, read over a day).
- The day counters now reset at about 00:03 CET (00:12 before the clock synchronization).

**Check against the house meter (Shelly Pro 3EM, `shelly_meter_power_current_watts`, 30 s):** the heat pump runs on
phase a. At each compressor stop since 7.12. 13:50 the house power drops by about as much as the estimate
3.2 W × current × modulation, not by V × I:

- 16 clean stops: drop of 630–940 W at low modulation (estimate 570–1000 W, V × I 1600–2500 W) and 1960–2270 W at
  high modulation during hot water charges (estimate 1690–1990 W, V × I 1980–2360 W). Drop / estimate: median about
  1.2 (0.8–1.4, household loads add noise); the drop also contains the circulation pump and the fan.
- Night 23:30–06:30, house phase a against both: slope 1.30 (r = 0.86) against the estimate, 0.60 (r = 0.68)
  against V × I.

So **V × I of the inverter is not the electrical power** – at low load it stays at 1.6–2.0 kW while the house meter
sees well under 1 kW (apparent power with a poor power factor, or another current). The manager's counter (and the
estimate fitted to it) is the better value, probably about 10–30 % low; the COP is then rather 4–4.7 than 4.9–5.7.

### 2026-12-10: Two more days, electrical power calibrated against the house meter

8./9.12.: outdoor mean 6.1 / 6.4 °C, 16 / 15 compressor starts (16 / 16 heating cycles – one cycle on 9.12. without
a counted start, not investigated), on 49 / 55 %, 4 / 3 hot water charges, 7 / 7 defrosts, no booster heater, max
56 Hz, heating pressure 1.59–1.94 bar (no drift), tank 40.8–49.1 °C, oil sump ≤ 98.7 °C, hot gas ≤ 111.6 °C. No scrape
gaps, no publish errors, no alerts. Manager's counters: 11.8 / 12.1 kWh electricity, 68.1 / 70.6 kWh heat (COP
5.75 / 5.85); the estimate 3.2 W × I × modulation stays within 3 % of the counter (11.5 / 11.7 kWh).

**Calibration against the Shelly (phase a), 7.12. 13:50 – 10.12. 13:00:** 68 compressor stops, 39 without a defrost
and with a quiet house (standard deviation of phase a < 150 W before and after). The drop of phase a at the stop:

- drop / estimate: median **1.32** (quartiles 1.20 / 1.36)
- linear fit: **drop = 3.44 W × I [A] × modulation [%] + 168 W**, r = 0.982 – the offset is the circulation pump,
  fan and electronics that stop with the compressor

So the heat pump draws about 20–30 % more than the manager's counter says (the counter is calculated, not
metered): with ~12 h of running a day, 3.44 / 3.2 × 11.6 kWh + 0.168 kW × 12.5 h ≈ 14.5 kWh instead of 11.8–12.1 kWh,
COP about 4.7–4.9 at 6 °C instead of 5.8 (if the heat counter is right).

**Manager clock:** the real drift is only about −0.25 s/day (−0.3 → −1.0 s since 7.12.). Single samples of
`stiebel_manager_clock_offset_seconds` drop to −4 … −11 s for one minute about three times a day – the manager
broadcasts that MINUTE late (bus busy), the next one is on time again. Harmless for `-clock-sync` (60 s threshold);
the maximum of the last few minute changes would filter it.

### 2026-12-16: Days 10.–15.12. – the switch integral follows the return temperature

Six days with 3.10.0, outdoor mean 1.9–10.0 °C (min −1.6 °C on 12.12.). Day values of the manager's counters read
right before the reset (~00:03 CET), calibrated estimate = 3.44 W × I × modulation + 168 W while running:

| Day | Outdoor °C | Starts | On | WW | Defrosts | Electricity WPM kWh | Heat kWh | COP WPM | Calibrated kWh | COP calibrated |
|---|---|---|---|---|---|---|---|---|---|---|
| 10.12. | 8.1 | 16 | 56 % | 3 | 6 | 10.4 | 67.1 | 6.5 | 13.4 | 5.0 |
| 11.12. | 2.7 | 16 | 52 % | 3 | 12 | 14.7 | 73.7 | 5.0 | 17.9 | 4.1 |
| 12.12. | 1.9 | 14 | 63 % | 3 | 13 | 20.5 | 97.3 | 4.8 | 24.1 | 4.0 |
| 13.12. | 4.3 | 16 | 68 % | 4 | 11 | 17.9 | 96.6 | 5.4 | 21.3 | 4.5 |
| 14.12. | 4.1 | 16 | 58 % | 3 | 11 | 16.4 | 84.9 | 5.2 | 19.0 | 4.5 |
| 15.12. | 10.0 | 14 | 54 % | 3 | 3 | 9.0 | 64.0 | 7.1 | 11.5 | 5.6 |

Starts counter = heating cycles every day. No booster heater, heating pressure 1.59–1.97 bar (no drift), tank
38.3–49.0 °C, superheat 6.3–7.5 K while running, flow rate 13.5–14.3 l/min while running, oil sump ≤ 103.4 °C, hot gas
≤ 116.6 °C, inverter ≤ 66.4 °C, no publish errors, no alerts. The WPM estimate 3.2 W × I × modulation stays within
−5 … +0 % of the counter (slightly lower since 13.12.). The counters' COP of 7.1 on 15.12. (heating alone 7.7 at
10 °C) is not plausible – another hint that the counters are calculated.

**The switch integral 0x0917 integrates the heating circuit's return temperature, not the flow.** 14.12., 15 s
samples, 2-minute slope of `stiebel_compressor_switch_integral` without hot water/defrost/reset samples, against
the deviation from `stiebel_heating_flow_setpoint_celsius` (HILFSKESSELSOLL 0x01D7):

- running (n = 2740): slope vs. return − set point r = **0.963**, ≈ **10.2 per K and minute**, intercept ≈ 0;
  vs. flow − set point only r = 0.19
- standing (n = 2264): weak against both (return 0.22, flow 0.49), falls by roughly 30 per minute – the return
  sensor is not representative without flow; the standing rule is still open
- modulation while running vs. return − set point r = −0.54 (colder return → higher modulation)

So the manager controls the return sensor (T(Puffer) on X2, used as heating return because there is no buffer tank)
to the heating-curve value: the "flow set point" 0x01D7/0x0002 acts as a **return set point** here. ±1000 at
~10 per K·min means e.g. 2 K for ~50 min. This also explains the integral falling while the compressor already runs
after a hot water charge.

**First 100 Hz run:** 12.12. 05:51–06:00 UTC (outdoor −0.9 °C), the first heating start after a hot water charge
(integral at −108 instead of −1000, as known). The cold return pushed the integral further down to −487 and the
compressor ran 98–100 % (100 Hz, 12.3 A, low pressure 4.45 bar), defrosted after 12 min and continued at 86 → 48 %.
Highest value before: 75 Hz. Hourly maxima that night 84–100 %.

**Exporter stalls on daedalus:** scrape duration > 5 s and single `up = 0` at 10.12. 01:15, 11.12. 01:04–01:09,
12.12. 13:44 (11.4 s), 15.12. 01:19 UTC, each with a load spike on the Pi (node_load1 4–7). The clock offset outlier
of −45 s at 12.12. 13:45 is the same stall (MINUTE broadcast processed late), not the manager. Cause (journal of daedalus
in Loki): **unattended-upgrades**. apt-daily-upgrade.service runs nightly ~01:00–01:17 UTC, apt-daily.service at
random times (12.12. 13:42). Stalls only on days where packages were actually installed (10.12. dbus, 11.12. libc/
firmware-brcm80211/wpa_supplicant – WLAN dropped while wpa_supplicant restarted, 15.12. network-manager – NM
restarted) or apt-daily ran together with a brcmfmac SDIO timeout (12.12. 13:43); quiet on 13./14./16.12. On 10.12.
unattended-upgrades scheduled a reboot for 01:20:11 UTC (boot units in the journal right after). Side finding:
apt's wait-online step times out after 30 s on every run – networkd is active on purpose (role socketcan: it
configures only can0, RequiredForOnline=no), so apt calls systemd-networkd-wait-online, which never sees an
"online" link. Harmless (30 s delay), not a cause of the stalls.
Manager clock: daily maximum offset −0.7 → −2.0 s from 10. to 15.12. (drift ≈ −0.25 s/day, unchanged).

### 2026-12-22: Twelve days (10.–21.12.)

| Day | Outdoor avg / min | Starts | On | Defrosts | Hot water | WPM electricity | Calibrated | Heat | COP WPM / calibrated | Max Hz |
|---|---|---|---|---|---|---|---|---|---|---|
| 10.12. | 8.1 / 4.5 °C | 16 | 56 % | 6 | 3 | 10.4 kWh | 13.4 kWh | 67.1 kWh | 6.5 / 5.0 | 56 |
| 11.12. | 2.7 / 0.2 °C | 16 | 53 % | 12 | 3 | 14.7 kWh | 17.9 kWh | 73.7 kWh | 5.0 / 4.1 | 69 |
| 12.12. | 2.0 / −1.6 °C | 14 | 63 % | 13 | 3 | 20.5 kWh | 24.1 kWh | 97.2 kWh | 4.8 / 4.0 | 100 |
| 13.12. | 4.3 / 1.9 °C | 16 | 68 % | 11 | 4 | 17.9 kWh | 21.3 kWh | 96.6 kWh | 5.4 / 4.5 | 73 |
| 14.12. | 4.1 / 1.8 °C | 16 | 58 % | 11 | 3 | 16.4 kWh | 19.0 kWh | 84.9 kWh | 5.2 / 4.5 | 68 |
| 15.12. | 10.0 / 7.5 °C | 14 | 54 % | 3 | 3 | 9.0 kWh | 11.5 kWh | 64.0 kWh | 7.1 / 5.6 | 51 |
| 16.12. | 8.7 / 5.4 °C | 12 | 71 % | 5 | 2 | 11.5 kWh | 14.9 kWh | 78.7 kWh | 6.9 / 5.3 | 52 |
| 17.12. | 6.5 / 4.2 °C | 15 | 67 % | 6 | 4 | 14.2 kWh | 17.6 kWh | 85.6 kWh | 6.0 / 4.9 | 55 |
| 18.12. | 5.7 / 3.1 °C | 15 | 63 % | 8 | 3 | 14.1 kWh | 17.0 kWh | 80.3 kWh | 5.7 / 4.7 | 61 |
| 19.12. | 5.5 / 3.0 °C | 13 | 60 % | 8 | 3 | 14.2 kWh | 16.5 kWh | 80.8 kWh | 5.7 / 4.9 | 61 |
| 20.12. | 5.9 / 4.3 °C | 15 | 65 % | 9 | 3 | 14.8 kWh | 18.1 kWh | 84.5 kWh | 5.7 / 4.7 | 58 |
| 21.12. | 4.7 / 2.5 °C | 16 | 64 % | 10 | 4 | 16.7 kWh | 19.4 kWh | 88.9 kWh | 5.3 / 4.6 | 71 |

No booster heater, no scrape gaps, no alerts; heating pressure 1.59–1.97 bar without drift. "Calibrated" =
∫ (3.44 W × I × modulation + 168 W while running): 16–30 % above the WPM counter, the most on mild days (the fixed
168 W weigh more). The compressor reached 100 Hz (full speed) only on 12.12. at −1.6 °C.

Calibration rechecked on 149 clean stops 10.–22.12.: fit 3.65 W × I × modulation + 105 W (r = 0.971); the model
3.44 W / 168 W has a mean residual of −5 W (standard deviation 150 W, household noise) – it stays.

### 2026-12-22: Bus participants and the remaining 0x700 registers

**The bus is stable:** the frame log of the last 24 h has the same 406 sender/receiver/type/index combinations as
on 15.12. – nothing new, nothing gone. (Loki keeps about two weeks.)

**Participants:**

- **0x380 does not exist:** the heat module writes the modulation to it (0x063B, ~250 times a day) and asks it
  for 0x063D, but 0x380 never answers or sends anything. The heat module addresses a component that isn't installed.
- **Heartbeat every 7 minutes:** the manager sends INITIALISIERUNG (0x00FE, system) to 0x119, 0x319, 0x383, 0x519
  and 0x603, and 0x601 sends one to 0x301. Only 0x100 (control panel) and 0x500 (heat module) answer; 0x119, 0x319,
  0x383, 0x519, 0x603 and 0x301 are group or unused addresses. 0x601 sends nothing else – probably a second address
  inside the manager (0x600–0x603 are mixer-module addresses in the Elster table).
- **0x680 BUSKONFIGURATION (0x00FD, system) every 8 minutes, sent with CAN ID 0x680** (`680#D600FD08000000`, to
  0x680 itself, value 0x0800): it keeps coming with the exporter stopped (candump 2026-12-22 10:33), and only the CAN
  HAT is connected from outside – so a component inside the heat pump/manager uses the PC/ComfortSoft address 0x680
  (probably the manager's own service interface announcing itself). The exporter shares that CAN ID; two nodes
  sending the same ID at the same moment would collide (error frame, retransmission). Rare at 1 frame per 8 min,
  but a reason to give the exporter its own ID (0x6A1/0x6A2 are other PC addresses in the Elster table) – to be
  tested whether the units answer requests from there.

**0x700 is the I/O of the hydraulic module** – 3 days of 5-minute means against the new metrics:

| Index | Relation | r | Meaning |
|---|---|---|---|
| 0xFE07 | = 1.955 × `stiebel_heating_flow_rate_liters_per_minute` + 0.05 | 1.000 | raw signal of the flow sensor (≈ 2 per l/min, probably its pulse frequency in Hz) |
| 0xFE09 | = 55.2 × `stiebel_heating_pressure_bar` + 112.0 | 1.000 | raw signal of the pressure sensor (200 = 1.59 bar); the "pressure" guess was right, the "0.01 bar" scale wrong |
| 0xFE1B | 100 with the pump off, ≈ 93 − 6 × flow rate while running (1 at 15–17 l/min) | −0.98 | PWM of the circulation pump, inverted (100 % = stop) – confirmed |
| 0xFE4C | constant 18 | – | still unknown (configuration) |
| 0xFDF3/0xFDF4/0xFDF5 | see 2026-12-07 | | flow of the heat pump, return of the heat pump, flow behind the booster heater |

**Test 2026-12-22 with sender 0x6A1** (`cansend can0 6A1#…` on daedalus): the manager (0x180, AUSSENTEMP), the heat
module (0x500, WPVORLAUFIST) and the gateway (0x514, 0x06B1) all answered, as `D2 21 …` – the receiver's low 7 bits
are in the second byte (the exporter decoded only 5 and logged 0x681; fixed together with the new flag
`-sender-id`). Frames that another process on daedalus sends (here `cansend`) show up in the exporter's frame log
(SocketCAN loopback), its own don't.

**Since 2026-12-22 11:00:53 UTC daedalus runs 3.12.0 with `-sender-id 0x6A1`.** All units (manager 0x180/0x480,
heat module 0x500, gateway 0x514, hydraulic module 0x700) answer to 0x6A1, the test registers included.

### 2026-12-27: Group addresses renamed, manager clock lost in 3.12.0, 0x680 silent

**Receiver IDs in this document:** up to 3.11 the exporter decoded only 5 of the 7 low receiver bits. The bytes on the
bus are unchanged, but the group addresses are really `0x?79`: 0x119 → **0x179**, 0x319 → **0x379**, 0x519 →
**0x579** (bytes `x0 79`, 0x79 = broadcast). 0x301, 0x383 and 0x603 were right. The sections above keep the old names.
With these names the bus is unchanged: 405 of the 406 sender/receiver/type/index combinations of 22.12., nothing new.

**Regression in 3.12.0:** the clock tracker still compared with 0x519, so `stiebel_manager_clock_offset_seconds` is
missing since 2026-12-22 11:00 UTC and `-clock-sync` does nothing (fixed: ClockGroup = 0x579, test with recorded
frames). According to the frame log the manager was 5.8 s behind on 27.12. (4.3 s on 22.12., ≈ −0.3 s/day).

**The missing combination is 0x680 BUSKONFIGURATION:** ~180 per day while the exporter sent with 0x680, last seen
2026-12-22 11:05:04 UTC, 4 minutes after the exporter changed to 0x6A1, none in the five days since. So the frame is
probably tied to traffic from 0x680 (a participant that keeps a PC at 0x680 registered for a few minutes after its
last request) rather than sent by a permanent component; the frame at 10:33 with the exporter stopped for only ~4
minutes fits that. No such frame appeared for 0x6A1.

**Days 22.–26.12.:**

| Day | Outdoor avg / min | Starts | On | Defrosts | Hot water | WPM electricity | Calibrated | Heat | COP WPM / calibrated | Max Hz |
|---|---|---|---|---|---|---|---|---|---|---|
| 22.12. (exporter down 9 min) | 4.4 / 2.5 °C | 14 | 66 % | 13 | 4 | 17.2 kWh | 20.3 kWh | 90.8 kWh | 5.3 / 4.5 | 62 |
| 23.12. | 4.2 / 0.7 °C | 14 | 69 % | 13 | 3 | 18.5 kWh | 21.9 kWh | 94.4 kWh | 5.1 / 4.3 | 82 |
| 24.12. | 8.6 / 7.2 °C | 16 | 57 % | 3 | 3 | 10.7 kWh | 13.1 kWh | 71.1 kWh | 6.6 / 5.4 | 51 |
| 25.12. | 10.0 / 8.5 °C | 15 | 52 % | 2 | 3 | 9.6 kWh | 11.6 kWh | 65.9 kWh | 6.9 / 5.7 | 51 |
| 26.12. | 10.3 / 7.5 °C | 13 | 60 % | 3 | 3 | 10.5 kWh | 13.4 kWh | 72.4 kWh | 6.9 / 5.4 | 51 |

No booster heater, heating pressure 1.57–1.94 bar. 26.12. 10:10–10:30 UTC: a large draw emptied the hot water tank
(43.7 → 13.1 °C at the sensor); recharged to 48.5 °C by 12:50 UTC with the compressor alone.
