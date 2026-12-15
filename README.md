# hp34401a

A Go driver for the **HP 34401A digital multimeter**, built on top of [`github.com/JaimeMaertz/gpib`](https://github.com/JaimeMaertz/gpib) — so it inherits that package's properties: no cgo, Windows only.

Command mnemonics and response formats follow the *HP 34401A Multimeter User's Guide* (HP part no. 34401-90004), Chapter 4 — Remote Interface Reference.

## Requirements

- Windows
- [NI-488.2 driver](https://www.ni.com/en/support/downloads/drivers/download.ni-488-2.html) installed
- An HP 34401A on the GPIB bus

## Install

```
go get github.com/JaimeMaertz/hp34401a
```

## Usage

```go
dmm, err := hp34401a.New("multimeter", 22)
if err != nil {
    log.Fatal(err)
}
defer dmm.Close()

voltage, err := dmm.MeasureDCVoltage("10", "DEF")
if err != nil {
    log.Fatal(err)
}
fmt.Println(voltage)
```

See [`examples/basic`](examples/basic) for a complete program.

## API

`New` opens the multimeter with a 10 s timeout, sends a device clear (discarding any reply or measurement left by an earlier program), confirms `*IDN?` identifies a 34401A, and empties the error queue with `*CLS`. `NewWithTimeout` does the same with another timeout (`gpib.T30s`, `gpib.T100s`, …) for long `READ?`/`FETCh?` runs. Every `Measure*` method (`MeasureDCVoltage`, `MeasureDCVoltageRatio`, `MeasureACVoltage`, `MeasureDCCurrent`, `MeasureACCurrent`, `MeasureTwoWireResistance`, `MeasureFourWireResistance`, `MeasureFrequency`, `MeasurePeriod`) takes a range and resolution (each a numeric value, `"MIN"`, `"MAX"`, or `"DEF"`) and returns a parsed `float64` reading. `MeasureContinuity` and `MeasureDiode` take no arguments — the instrument fixes their range and resolution.

Every `Configure*` method mirrors the `Measure*` set but sets up the measurement without triggering it. It reads the meter's error queue empty before and after sending. If anything was there, it returns an `*InstrumentError`. `Reply` holds what this setting caused (e.g. `-222,"Data out of range"`). `Earlier` holds what was already queued, by a raw `Write` or by `INIT`. `SettingAccepted()` is true when only `Earlier` is set. `GetConfiguration` (`CONF?`) queries the present configuration as a string.

**`GetRead`/`InitiateStoredMeasurement`/`FetchStoredMeasurement`/`SetSampleCount`/`GetSampleCount`** cover the trigger/sample-count workflow for taking more than one reading per trigger (`SAMPle:COUNt`, up to 50,000) or storing readings in the instrument's internal memory (`INITiate`/`FETCh?`, up to 512) instead of returning them immediately. `GetRead` and `FetchStoredMeasurement` return raw strings rather than `float64`, since they can come back as a comma-separated list of multiple readings.

`GetID` sends `*IDN?` and returns the instrument's identification string. `GetError` reads one error-queue entry (`+0,"No error"` when empty). `Clear` sends a device clear: it aborts a measurement in progress and discards unread output, keeping the configuration and the error queue. Use it to stop an infinite trigger count. `Write` and `WriteRead` are raw passthroughs; errors a `Write` causes are reported by the next `Configure*`/`SetSampleCount` unless you read them with `GetError` first.

## Known limitations

- **Frequency and period take a frequency or a period, not a voltage range.** `MeasureFrequency`/`ConfigureFrequency` want the expected frequency and resolution in Hz, `MeasurePeriod`/`ConfigurePeriod` the expected period and resolution in seconds (or `"DEF"`); the input voltage autoranges. A period range above 0.33 s draws −222 "Data out of range" and no reading. Checked against a 33120A on 2026-12-14, along with `MeasureACVoltage` (true RMS of sine, square, triangle and ramp within 0.3 % of theory) and `GetConfiguration`.
- **Not safe for concurrent use** — same as the underlying `gpib.Device`.
- **Tested on hardware.** v0.1.1 was run on a real 34401A (firmware 9-5-2) on 2026-12-12: whole multi-reading replies, the error-queue reporting and the clear after a timeout all behaved as documented (results below). Earlier versions were used lightly with a real meter, and every command was cross-checked against the User's Guide. The tests also run against a simulated meter that follows the real one's behaviour.
- **`MeasureContinuity`/`MeasureDiode`/`ConfigureContinuity`/`ConfigureDiode` previously took range/resolution arguments** they shouldn't have — the manual's command tables show these four with no parameters (their range and resolution are fixed by the instrument). Sending the old form (`MEAS:CONT? <range>,<resolution>`) would very likely have raised a "too many parameters" error rather than doing anything. Fixed by dropping the arguments.
- **`GetSampleCount` parses the response as a float, not an integer**, because the manual doesn't pin down whether `SAMPle:COUNt?` (a "non-reading query") returns a plain integer or the scientific-notation format used for actual readings. Parsing as `float64` first and rounding handles either.
- **Errors the meter reports:**
  - `Configure*` and `SetSampleCount` read the error queue before and after sending. A rejected setting is an `*InstrumentError` instead of an old setting silently kept, and an older entry is reported as `Earlier`, never blamed on the setting. This costs two `SYST:ERR?` round trips per setting.
  - Raw `Write`, `InitiateStoredMeasurement` and the queries don't read it; the next setting reports what they queued. After `INIT` the meter accepts nothing until the measurement completes, so don't call a setting before `FetchStoredMeasurement`.
- **Timeouts:**
  - A query that times out, or fails on the bus, is followed by a device clear, so a late or partial reply can't become the next query's answer.
  - After a timeout the error queue is read, so a rejected query reports why. The error wraps an `*InstrumentError` (`errors.As` finds it) holding everything queued at that moment, which can include entries from earlier commands.
  - For long `READ?`/`FETCh?` runs use `NewWithTimeout`.
  - `READ?` can't be used with trigger source BUS (error -214) or an infinite trigger count.
- **Bench results (34401A, firmware 9-5-2, 2026-12-12):**
  - Multi-reading replies come back whole at every size tried, from 1 to 4096 readings, including 4095 (65,520 bytes). INIT + FETC? of 512 readings works too.
  - A rejected setting is reported as its own error. An error left by a raw `Write` is reported as `Earlier`, with the setting accepted.
  - A query the meter rejects sends no reply. `FETC?` on empty memory gives −230, and `MEAS?` with autorange and a fixed resolution gives −221. The driver times out, clears the meter, reports the entry, and the next query gets its own answer.
  - `READ?` under `TRIG:SOUR BUS` deadlocks (−214) the same way.
  - Under `TRIG:SOUR BUS`, `SYST:ERR?` is answered at once even while an INIT waits for its trigger.
  
  Use `NewWithTimeout` with a short timeout if rejected queries are likely, since each one costs a full timeout.
- **Fixed in v0.1.1:** multi-reading replies over 15 readings were cut short with no error (in `gpib` v0.1.0), and the leftover became the next query's answer. Rejected settings went unreported. `New` didn't clear the meter or check that it was a 34401A.

## License

MIT — see [LICENSE](LICENSE).
