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

`New` opens the multimeter and confirms it responds to `*IDN?`. Every `Measure*` method (`MeasureDCVoltage`, `MeasureDCVoltageRatio`, `MeasureACVoltage`, `MeasureDCCurrent`, `MeasureACCurrent`, `MeasureTwoWireResistance`, `MeasureFourWireResistance`, `MeasureFrequency`, `MeasurePeriod`) takes a range and resolution (each a numeric value, `"MIN"`, `"MAX"`, or `"DEF"`) and returns a parsed `float64` reading. `MeasureContinuity` and `MeasureDiode` take no arguments — the instrument fixes their range and resolution.

Every `Configure*` method mirrors the `Measure*` set but sets up the measurement without triggering it, returning only an `error`. `GetConfiguration` (`CONF?`) queries the present configuration as a string.

**`GetRead`/`InitiateStoredMeasurement`/`FetchStoredMeasurement`/`SetSampleCount`/`GetSampleCount`** cover the trigger/sample-count workflow for taking more than one reading per trigger (`SAMPle:COUNt`, up to 50,000) or storing readings in the instrument's internal memory (`INITiate`/`FETCh?`, up to 512) instead of returning them immediately. `GetRead` and `FetchStoredMeasurement` return raw strings rather than `float64`, since they can come back as a comma-separated list of multiple readings.

`GetID` sends `*IDN?` and returns the instrument's identification string.

## Known limitations

- **Not safe for concurrent use** — same as the underlying `gpib.Device`.
- **Not hardware-verified.** Every command was cross-checked against the User's Guide's command tables and reading-format description, but this driver hasn't itself been exercised against a real 34401A.
- **`MeasureContinuity`/`MeasureDiode`/`ConfigureContinuity`/`ConfigureDiode` previously took range/resolution arguments** they shouldn't have — the manual's command tables show these four with no parameters (their range and resolution are fixed by the instrument). Sending the old form (`MEAS:CONT? <range>,<resolution>`) would very likely have raised a "too many parameters" error rather than doing anything. Fixed by dropping the arguments.
- **`GetSampleCount` parses the response as a float, not an integer**, because the manual doesn't pin down whether `SAMPle:COUNt?` (a "non-reading query") returns a plain integer or the scientific-notation format used for actual readings. Parsing as `float64` first and rounding handles either.

## License

MIT — see [LICENSE](LICENSE).
