//go:build windows

// Package hp34401a drives an HP 34401A digital multimeter over GPIB,
// using github.com/JaimeMaertz/gpib to talk to the instrument. Command
// mnemonics and response formats follow the HP 34401A Multimeter User's
// Guide (HP part no. 34401-90004), Chapter 4 — Remote Interface Reference.
//
// A Device is not safe for concurrent use — see gpib.Device.
package hp34401a

import (
	"fmt"
	"strconv"

	"github.com/JaimeMaertz/gpib"
)

// Device controls one HP 34401A digital multimeter over GPIB. The zero
// value is not usable; call New to obtain a ready Device.
type Device struct {
	name string
	gpib gpib.Device
}

// New opens the named GPIB device at address, confirms it responds to
// *IDN?, and returns a Device ready for use.
func New(name string, address uint16) (*Device, error) {
	d := &Device{name: name}

	if err := d.gpib.Open(name, address); err != nil {
		return nil, fmt.Errorf("hp34401a: opening %q: %w", name, err)
	}

	if _, err := d.GetID(); err != nil {
		d.gpib.Close()
		return nil, fmt.Errorf("hp34401a: querying ID: %w", err)
	}

	return d, nil
}

// GetID sends *IDN? and returns the multimeter's identification string
// (page 133).
func (d *Device) GetID() (string, error) {
	return d.WriteRead("*IDN?")
}

// MeasureDCVoltage sends MEASure:VOLTage:DC? and returns a dc voltage
// reading, in volts, with the given range and resolution — each may be a
// numeric value, "MIN", "MAX", or "DEF" (page 117).
func (d *Device) MeasureDCVoltage(measurementRange, measurementResolution string) (float64, error) {
	return d.measure(fmt.Sprintf("MEAS:VOLT:DC? %s,%s", measurementRange, measurementResolution))
}

// MeasureDCVoltageRatio sends MEASure:VOLTage:DC:RATio? and returns a
// dc:dc ratio reading. range applies to the Input terminals; the Sense
// terminals autorange regardless (page 117).
func (d *Device) MeasureDCVoltageRatio(measurementRange, measurementResolution string) (float64, error) {
	return d.measure(fmt.Sprintf("MEAS:VOLT:DC:RAT? %s,%s", measurementRange, measurementResolution))
}

// MeasureACVoltage sends MEASure:VOLTage:AC? and returns an ac voltage
// reading, in volts. Resolution is fixed at 6½ digits regardless of the
// resolution argument, which only affects the front-panel display
// (page 117).
func (d *Device) MeasureACVoltage(measurementRange, measurementResolution string) (float64, error) {
	return d.measure(fmt.Sprintf("MEAS:VOLT:AC? %s,%s", measurementRange, measurementResolution))
}

// MeasureDCCurrent sends MEASure:CURRent:DC? and returns a dc current
// reading, in amps (page 117).
func (d *Device) MeasureDCCurrent(measurementRange, measurementResolution string) (float64, error) {
	return d.measure(fmt.Sprintf("MEAS:CURR:DC? %s,%s", measurementRange, measurementResolution))
}

// MeasureACCurrent sends MEASure:CURRent:AC? and returns an ac current
// reading, in amps. Resolution is fixed at 6½ digits regardless of the
// resolution argument, which only affects the front-panel display
// (page 118).
func (d *Device) MeasureACCurrent(measurementRange, measurementResolution string) (float64, error) {
	return d.measure(fmt.Sprintf("MEAS:CURR:AC? %s,%s", measurementRange, measurementResolution))
}

// MeasureTwoWireResistance sends MEASure:RESistance? and returns a 2-wire
// ohms reading (page 118).
func (d *Device) MeasureTwoWireResistance(measurementRange, measurementResolution string) (float64, error) {
	return d.measure(fmt.Sprintf("MEAS:RES? %s,%s", measurementRange, measurementResolution))
}

// MeasureFourWireResistance sends MEASure:FRESistance? and returns a
// 4-wire ohms reading (page 118).
func (d *Device) MeasureFourWireResistance(measurementRange, measurementResolution string) (float64, error) {
	return d.measure(fmt.Sprintf("MEAS:FRES? %s,%s", measurementRange, measurementResolution))
}

// MeasureFrequency sends MEASure:FREQuency? and returns a frequency
// reading, in Hz. There's one "range" for all inputs from 3 Hz to
// 300 kHz; with no signal applied this returns 0 (page 118).
func (d *Device) MeasureFrequency(measurementRange, measurementResolution string) (float64, error) {
	return d.measure(fmt.Sprintf("MEAS:FREQ? %s,%s", measurementRange, measurementResolution))
}

// MeasurePeriod sends MEASure:PERiod? and returns a period reading, in
// seconds. There's one "range" for all inputs from 0.33s to 3.3µs; with
// no signal applied this returns 0 (page 118).
func (d *Device) MeasurePeriod(measurementRange, measurementResolution string) (float64, error) {
	return d.measure(fmt.Sprintf("MEAS:PER? %s,%s", measurementRange, measurementResolution))
}

// MeasureContinuity sends MEASure:CONTinuity? and returns a continuity
// reading, in ohms. Unlike the other Measure* methods, this command takes
// no range/resolution arguments — they're fixed at 1 kΩ range, 5½ digits
// (page 118).
func (d *Device) MeasureContinuity() (float64, error) {
	return d.measure("MEAS:CONT?")
}

// MeasureDiode sends MEASure:DIODe? and returns a diode-test reading, in
// volts. Unlike the other Measure* methods, this command takes no
// range/resolution arguments — they're fixed at a 1 Vdc range with a
// 1 mA current source, 5½ digits (page 118).
func (d *Device) MeasureDiode() (float64, error) {
	return d.measure("MEAS:DIOD?")
}

// ConfigureDCVoltage sends CONFigure:VOLTage:DC to set up a dc voltage
// measurement without triggering it (page 119).
func (d *Device) ConfigureDCVoltage(measurementRange, measurementResolution string) error {
	return d.Write(fmt.Sprintf("CONF:VOLT:DC %s,%s", measurementRange, measurementResolution))
}

// ConfigureDCVoltageRatio sends CONFigure:VOLTage:DC:RATio to set up a
// dc:dc ratio measurement without triggering it (page 119).
func (d *Device) ConfigureDCVoltageRatio(measurementRange, measurementResolution string) error {
	return d.Write(fmt.Sprintf("CONF:VOLT:DC:RAT %s,%s", measurementRange, measurementResolution))
}

// ConfigureACVoltage sends CONFigure:VOLTage:AC to set up an ac voltage
// measurement without triggering it (page 119).
func (d *Device) ConfigureACVoltage(measurementRange, measurementResolution string) error {
	return d.Write(fmt.Sprintf("CONF:VOLT:AC %s,%s", measurementRange, measurementResolution))
}

// ConfigureDCCurrent sends CONFigure:CURRent:DC to set up a dc current
// measurement without triggering it (page 119).
func (d *Device) ConfigureDCCurrent(measurementRange, measurementResolution string) error {
	return d.Write(fmt.Sprintf("CONF:CURR:DC %s,%s", measurementRange, measurementResolution))
}

// ConfigureACCurrent sends CONFigure:CURRent:AC to set up an ac current
// measurement without triggering it (page 119).
func (d *Device) ConfigureACCurrent(measurementRange, measurementResolution string) error {
	return d.Write(fmt.Sprintf("CONF:CURR:AC %s,%s", measurementRange, measurementResolution))
}

// ConfigureTwoWireResistance sends CONFigure:RESistance to set up a
// 2-wire ohms measurement without triggering it (page 119).
func (d *Device) ConfigureTwoWireResistance(measurementRange, measurementResolution string) error {
	return d.Write(fmt.Sprintf("CONF:RES %s,%s", measurementRange, measurementResolution))
}

// ConfigureFourWireResistance sends CONFigure:FRESistance to set up a
// 4-wire ohms measurement without triggering it (page 119).
func (d *Device) ConfigureFourWireResistance(measurementRange, measurementResolution string) error {
	return d.Write(fmt.Sprintf("CONF:FRES %s,%s", measurementRange, measurementResolution))
}

// ConfigureFrequency sends CONFigure:FREQuency to set up a frequency
// measurement without triggering it (page 120).
func (d *Device) ConfigureFrequency(measurementRange, measurementResolution string) error {
	return d.Write(fmt.Sprintf("CONF:FREQ %s,%s", measurementRange, measurementResolution))
}

// ConfigurePeriod sends CONFigure:PERiod to set up a period measurement
// without triggering it (page 120).
func (d *Device) ConfigurePeriod(measurementRange, measurementResolution string) error {
	return d.Write(fmt.Sprintf("CONF:PER %s,%s", measurementRange, measurementResolution))
}

// ConfigureContinuity sends CONFigure:CONTinuity to set up a continuity
// measurement without triggering it. Unlike the other Configure* methods,
// this command takes no range/resolution arguments — they're fixed
// (page 120).
func (d *Device) ConfigureContinuity() error {
	return d.Write("CONF:CONT")
}

// ConfigureDiode sends CONFigure:DIODe to set up a diode-test measurement
// without triggering it. Unlike the other Configure* methods, this
// command takes no range/resolution arguments — they're fixed (page 120).
func (d *Device) ConfigureDiode() error {
	return d.Write("CONF:DIOD")
}

// GetConfiguration sends CONFigure? and returns the multimeter's present
// configuration as a quoted string (page 120).
func (d *Device) GetConfiguration() (string, error) {
	return d.WriteRead("CONF?")
}

// GetRead sends READ?, which places the multimeter in the wait-for-trigger
// state and returns the resulting reading(s) once triggered — a single
// value, or a comma-separated list if SetSampleCount was set above 1
// (page 130).
func (d *Device) GetRead() (string, error) {
	return d.WriteRead("READ?")
}

// InitiateStoredMeasurement sends INITiate, which places the multimeter in
// the wait-for-trigger state and stores the resulting reading(s) in
// internal memory (up to 512) instead of returning them immediately. Use
// FetchStoredMeasurement to retrieve them (page 130).
func (d *Device) InitiateStoredMeasurement() error {
	return d.Write("INIT")
}

// FetchStoredMeasurement sends FETCh? and returns the reading(s) stored in
// internal memory by InitiateStoredMeasurement — a single value, or a
// comma-separated list for multiple stored readings (page 132).
func (d *Device) FetchStoredMeasurement() (string, error) {
	return d.WriteRead("FETC?")
}

// SetSampleCount sends SAMPle:COUNt to set the number of readings taken
// per trigger, from 1 to 50,000. count may be a numeric value, "MIN", or
// "MAX" (page 131).
func (d *Device) SetSampleCount(count string) error {
	return d.Write(fmt.Sprintf("SAMP:COUN %s", count))
}

// GetSampleCount sends SAMPle:COUNt? and returns the present sample
// count. The manual doesn't pin down whether this non-reading query
// returns a plain integer or the scientific-notation format used for
// readings (page 159), so this parses as a float first and rounds.
func (d *Device) GetSampleCount() (int, error) {
	response, err := d.WriteRead("SAMP:COUN?")
	if err != nil {
		return 0, err
	}
	value, err := strconv.ParseFloat(response, 64)
	if err != nil {
		return 0, fmt.Errorf("hp34401a: parsing sample count %q: %w", response, err)
	}
	return int(value), nil
}

// Write sends an arbitrary command string to the multimeter.
func (d *Device) Write(command string) error {
	return d.gpib.Write(command)
}

// WriteRead sends command and returns the multimeter's response.
func (d *Device) WriteRead(command string) (string, error) {
	if err := d.gpib.Write(command); err != nil {
		return "", err
	}
	return d.gpib.Read()
}

// Close takes the underlying GPIB device offline. Safe to call even if
// New never succeeded.
func (d *Device) Close() error {
	return d.gpib.Close()
}

// measure sends command and parses the response as a reading in the
// SD.DDDDDDDDESDD scientific-notation format the manual specifies for
// single readings (page 159). An overload reading comes back as
// 9.90000000E+37 (page 118) — this parses fine as a float64; check for it
// explicitly if you need to detect overload.
func (d *Device) measure(command string) (float64, error) {
	response, err := d.WriteRead(command)
	if err != nil {
		return 0, err
	}
	value, err := strconv.ParseFloat(response, 64)
	if err != nil {
		return 0, fmt.Errorf("hp34401a: parsing reading %q: %w", response, err)
	}
	return value, nil
}
