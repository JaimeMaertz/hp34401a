//go:build windows

// Package hp34401a drives an HP 34401A digital multimeter over GPIB,
// using github.com/JaimeMaertz/gpib to talk to the instrument. Command
// mnemonics and response formats follow the HP 34401A Multimeter User's
// Guide (HP part no. 34401-90004), Chapter 4 — Remote Interface Reference.
//
// A Device is not safe for concurrent use — see gpib.Device.
//
// Errors the multimeter finds in a command go to its error queue, not back
// over GPIB. Configure* and SetSampleCount read the queue (SYST:ERR?) after
// sending and return what it holds. A query that times out is followed by
// a device clear, so its late reply can't become the answer to the next
// query (the 34401A keeps unread output and hands it to the next query,
// error -410), and then by a read of the error queue for the reason.
package hp34401a

import (
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"

	"github.com/JaimeMaertz/gpib"
)

// Device controls one HP 34401A digital multimeter over GPIB. The zero
// value is not usable; call New to obtain a ready Device.
type Device struct {
	name string
	gpib bus
}

// bus is the part of *gpib.Device this driver uses; tests substitute a
// simulated multimeter.
type bus interface {
	Write(command string) error
	Read() (string, error)
	Clear() error
	Close() error
}

// InstrumentError holds entries from the multimeter's error queue, e.g.
// `-222,"Data out of range"`, several joined with "; ".
//
// For Configure* and SetSampleCount the queue is read before and after the
// command, so the entries are split: Reply holds what this command caused,
// Earlier what was already queued (by a raw Write, by INIT, or by any
// query that answered and also queued an error). Reply empty means the
// setting itself was accepted. (A query the meter rejects outright, such
// as FETC? on empty memory, -230, or MEAS? with autorange and a fixed
// resolution, -221, sends no reply at all on a 34401A, bench 2026-12-12;
// that error comes back from the query itself, after its timeout.)
//
// After a query times out, the queue is read for the reason and every
// entry is in Reply; the split doesn't apply there (it would need a queue
// read before every query), so Reply can include earlier commands' errors.
type InstrumentError struct {
	Reply   string
	Earlier string
}

func (e *InstrumentError) Error() string {
	switch {
	case e.Reply != "" && e.Earlier != "":
		return "hp34401a: instrument error: " + e.Reply + " (also queued before this command: " + e.Earlier + ")"
	case e.Reply != "":
		return "hp34401a: instrument error: " + e.Reply
	default:
		return "hp34401a: setting accepted, but errors were queued before it: " + e.Earlier
	}
}

// SettingAccepted reports whether the command itself caused no error, so
// the entries are all from earlier commands.
func (e *InstrumentError) SettingAccepted() bool { return e.Reply == "" }

// New opens the named GPIB device at address with a 10 s I/O timeout,
// clears it, confirms it identifies as a 34401A, and returns a Device ready
// for use.
func New(name string, address uint16) (*Device, error) {
	return NewWithTimeout(name, address, gpib.T10s)
}

// NewWithTimeout is New with another I/O timeout, for READ? or FETCh? runs
// that can take longer than 10 s (many samples at high resolution).
func NewWithTimeout(name string, address uint16, timeout gpib.Timeout) (*Device, error) {
	g := &gpib.Device{}
	if err := g.OpenWithTimeout(name, address, timeout); err != nil {
		return nil, fmt.Errorf("hp34401a: opening %q: %w", name, err)
	}
	return newOnBus(name, address, g)
}

// newOnBus finishes New on an opened bus: device clear, identify, *CLS.
func newOnBus(name string, address uint16, b bus) (*Device, error) {
	d := &Device{name: name, gpib: b}

	// A previous program may have left a reply unread, or a measurement
	// running; a device clear discards both (page 160).
	if err := d.gpib.Clear(); err != nil {
		d.gpib.Close()
		return nil, fmt.Errorf("hp34401a: device clear: %w", err)
	}

	id, err := d.GetID()
	if err != nil {
		d.gpib.Close()
		return nil, fmt.Errorf("hp34401a: querying ID: %w", err)
	}
	// "HEWLETT-PACKARD,34401A,0,XX-XX-XX" (page 133).
	if !strings.Contains(id, "34401A") {
		d.gpib.Close()
		return nil, fmt.Errorf("hp34401a: device at address %d identifies as %q, not a 34401A", address, id)
	}

	// Empty the error queue (*CLS; neither device clear nor *RST does,
	// page 85), so errors left by an earlier program aren't reported as
	// the failure of this Device's first setting.
	if err := d.gpib.Write("*CLS"); err != nil {
		d.gpib.Close()
		return nil, fmt.Errorf("hp34401a: *CLS: %w", err)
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
// measurementRange is the expected frequency in Hz, not a voltage (the
// input voltage autoranges), and measurementResolution is in Hz; "DEF"
// works for both. Passing "10" meaning 10 V asks for a 10 Hz signal: the
// meter accepts it and stores a 3 Hz range (seen on the bench, 2026-12-14).
func (d *Device) MeasureFrequency(measurementRange, measurementResolution string) (float64, error) {
	return d.measure(fmt.Sprintf("MEAS:FREQ? %s,%s", measurementRange, measurementResolution))
}

// MeasurePeriod sends MEASure:PERiod? and returns a period reading, in
// seconds. There's one "range" for all inputs from 0.33s to 3.3µs; with
// no signal applied this returns 0 (page 118). measurementRange is the
// expected period in seconds, not a voltage, and measurementResolution is
// in seconds; "DEF" works for both. A range above 0.33 s (e.g. "10")
// draws -222 "Data out of range" and no reading (seen on the bench,
// 2026-12-14).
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
	return d.configure(fmt.Sprintf("CONF:VOLT:DC %s,%s", measurementRange, measurementResolution))
}

// ConfigureDCVoltageRatio sends CONFigure:VOLTage:DC:RATio to set up a
// dc:dc ratio measurement without triggering it (page 119).
func (d *Device) ConfigureDCVoltageRatio(measurementRange, measurementResolution string) error {
	return d.configure(fmt.Sprintf("CONF:VOLT:DC:RAT %s,%s", measurementRange, measurementResolution))
}

// ConfigureACVoltage sends CONFigure:VOLTage:AC to set up an ac voltage
// measurement without triggering it (page 119).
func (d *Device) ConfigureACVoltage(measurementRange, measurementResolution string) error {
	return d.configure(fmt.Sprintf("CONF:VOLT:AC %s,%s", measurementRange, measurementResolution))
}

// ConfigureDCCurrent sends CONFigure:CURRent:DC to set up a dc current
// measurement without triggering it (page 119).
func (d *Device) ConfigureDCCurrent(measurementRange, measurementResolution string) error {
	return d.configure(fmt.Sprintf("CONF:CURR:DC %s,%s", measurementRange, measurementResolution))
}

// ConfigureACCurrent sends CONFigure:CURRent:AC to set up an ac current
// measurement without triggering it (page 119).
func (d *Device) ConfigureACCurrent(measurementRange, measurementResolution string) error {
	return d.configure(fmt.Sprintf("CONF:CURR:AC %s,%s", measurementRange, measurementResolution))
}

// ConfigureTwoWireResistance sends CONFigure:RESistance to set up a
// 2-wire ohms measurement without triggering it (page 119).
func (d *Device) ConfigureTwoWireResistance(measurementRange, measurementResolution string) error {
	return d.configure(fmt.Sprintf("CONF:RES %s,%s", measurementRange, measurementResolution))
}

// ConfigureFourWireResistance sends CONFigure:FRESistance to set up a
// 4-wire ohms measurement without triggering it (page 119).
func (d *Device) ConfigureFourWireResistance(measurementRange, measurementResolution string) error {
	return d.configure(fmt.Sprintf("CONF:FRES %s,%s", measurementRange, measurementResolution))
}

// ConfigureFrequency sends CONFigure:FREQuency to set up a frequency
// measurement without triggering it (page 120). The arguments are a
// frequency and a resolution in Hz, as for MeasureFrequency.
func (d *Device) ConfigureFrequency(measurementRange, measurementResolution string) error {
	return d.configure(fmt.Sprintf("CONF:FREQ %s,%s", measurementRange, measurementResolution))
}

// ConfigurePeriod sends CONFigure:PERiod to set up a period measurement
// without triggering it (page 120). The arguments are a period and a
// resolution in seconds, as for MeasurePeriod.
func (d *Device) ConfigurePeriod(measurementRange, measurementResolution string) error {
	return d.configure(fmt.Sprintf("CONF:PER %s,%s", measurementRange, measurementResolution))
}

// ConfigureContinuity sends CONFigure:CONTinuity to set up a continuity
// measurement without triggering it. Unlike the other Configure* methods,
// this command takes no range/resolution arguments — they're fixed
// (page 120).
func (d *Device) ConfigureContinuity() error {
	return d.configure("CONF:CONT")
}

// ConfigureDiode sends CONFigure:DIODe to set up a diode-test measurement
// without triggering it. Unlike the other Configure* methods, this
// command takes no range/resolution arguments — they're fixed (page 120).
func (d *Device) ConfigureDiode() error {
	return d.configure("CONF:DIOD")
}

// GetConfiguration sends CONFigure? and returns the multimeter's present
// configuration as a quoted string (page 120).
func (d *Device) GetConfiguration() (string, error) {
	return d.WriteRead("CONF?")
}

// GetRead sends READ?, which places the multimeter in the wait-for-trigger
// state and returns the resulting reading(s) once triggered — a single
// value, or a comma-separated list of sample count × trigger count
// readings (page 130). The whole list is returned, however long; a long
// run may need NewWithTimeout. Two set-ups can't work with READ?: trigger
// source BUS deadlocks (error -214; use InitiateStoredMeasurement, then
// Write("*TRG"), then FetchStoredMeasurement), and an infinite trigger
// count never ends: it times out at slow reading rates or runs to
// gpib.MaxReply at fast ones (either way the meter is then cleared).
func (d *Device) GetRead() (string, error) {
	return d.WriteRead("READ?")
}

// InitiateStoredMeasurement sends INITiate, which places the multimeter in
// the wait-for-trigger state and stores the resulting reading(s) in
// internal memory (up to 512) instead of returning them immediately. Use
// FetchStoredMeasurement to retrieve them (page 130). The error queue is
// not read afterwards: after INIT the multimeter accepts no further
// commands until the measurement completes (page 116). For the same
// reason, don't call Configure* or SetSampleCount before
// FetchStoredMeasurement.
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
// "MAX" (page 131). A value the multimeter rejects (e.g. above 50,000)
// returns an *InstrumentError, and the old count stays in force.
func (d *Device) SetSampleCount(count string) error {
	return d.configure(fmt.Sprintf("SAMP:COUN %s", count))
}

// GetSampleCount sends SAMPle:COUNt? and returns the present sample
// count. The manual doesn't pin down whether this non-reading query
// returns a plain integer or the scientific-notation format used for
// readings (page 159), so this parses as a float and rounds.
func (d *Device) GetSampleCount() (int, error) {
	response, err := d.WriteRead("SAMP:COUN?")
	if err != nil {
		return 0, err
	}
	value, err := strconv.ParseFloat(response, 64)
	if err != nil {
		return 0, fmt.Errorf("hp34401a: parsing sample count %q: %w", response, err)
	}
	return int(math.Round(value)), nil
}

// GetError reads one entry from the multimeter's error queue
// (SYSTem:ERRor?): `+0,"No error"` when it is empty (page 85).
func (d *Device) GetError() (string, error) {
	return d.WriteRead("SYST:ERR?")
}

// Write sends an arbitrary command string to the multimeter. It does not
// read the error queue: an error it causes stays queued until something
// reads it, either GetError, or the next Configure*/SetSampleCount (which
// reports it as InstrumentError.Earlier), or the queue read after a query
// that times out.
func (d *Device) Write(command string) error {
	return d.recover(d.gpib.Write(command))
}

// Clear sends the multimeter a GPIB device clear: any measurement in
// progress is aborted and unread output is discarded; the configuration
// and the error queue are kept (page 160). Use it to stop an infinite
// trigger count or a long run.
func (d *Device) Clear() error {
	return d.gpib.Clear()
}

// WriteRead sends command and returns the multimeter's whole response.
// After a timeout (writing or reading), any other failed read, or an
// over-long reply, the multimeter is sent a device clear, so a late or
// partial reply can't answer the next query. After a read timeout the
// error queue is also read, since a rejected query produces no reply, only
// queue entries; the returned error wraps both, so errors.As finds the
// *InstrumentError. Those entries are everything queued at that moment,
// which can include errors from earlier commands.
func (d *Device) WriteRead(command string) (string, error) {
	if err := d.gpib.Write(command); err != nil {
		return "", d.recover(err)
	}
	resp, err := d.gpib.Read()
	if err == nil {
		return resp, nil
	}
	if !isTimeout(err) {
		var se *gpib.StatusError
		if errors.As(err, &se) || errors.Is(err, gpib.ErrReplyTooLong) {
			return "", d.clearAfter(err) // a bus error can leave part of a reply behind
		}
		return "", err
	}
	if cerr := d.gpib.Clear(); cerr != nil {
		return "", fmt.Errorf("%w (device clear afterwards also failed: %v)", err, cerr)
	}
	entries, qerr := d.readQueue()
	if qerr != nil {
		return "", errors.Join(err, qerr, queued(entries, nil))
	}
	if len(entries) > 0 {
		return "", fmt.Errorf("%w: %w", err, queued(entries, nil))
	}
	return "", err
}

// configure sends a setting command between two reads of the error queue,
// so a rejected setting is an error rather than a silently kept old
// setting, and anything already queued is reported as Earlier rather than
// blamed on this command. Don't call it between InitiateStoredMeasurement
// and FetchStoredMeasurement: the multimeter accepts no commands until the
// measurement completes, so the queue read waits, and on a timeout the
// device clear aborts the stored run.
func (d *Device) configure(command string) error {
	earlier, err := d.readQueue()
	if err != nil {
		// The command was never sent; whatever was read is all earlier.
		return errors.Join(err, queued(nil, earlier))
	}
	if err := d.gpib.Write(command); err != nil {
		return errors.Join(d.recover(err), queued(nil, earlier))
	}
	own, err := d.readQueue()
	if err != nil {
		return errors.Join(err, queued(own, earlier))
	}
	return queued(own, earlier)
}

// queued builds the *InstrumentError for a configure, or nil if both sets
// are empty.
func queued(own, earlier []string) error {
	if len(own) == 0 && len(earlier) == 0 {
		return nil
	}
	return &InstrumentError{Reply: strings.Join(own, "; "), Earlier: strings.Join(earlier, "; ")}
}

// maxQueueReads bounds readQueue: the queue holds 20 entries, the last
// replaced by -350 "Too many errors" on overflow (page 85), plus the final
// "+0" read.
const maxQueueReads = 21

// readQueue reads the error queue until it reports `+0,"No error"` and
// returns the entries it held, unlabelled: the caller knows whether they
// were read before or after its command. It talks to the gpib layer
// directly, not through WriteRead, so it can't recurse. If a read fails
// partway, the entries already read are still returned, with the error,
// and the meter is cleared after a timeout or any bus error, so a half-read
// reply can't answer the next query. A reply that isn't in the queue's
// `<code>,"<message>"` shape (a stale answer to a query sent with Write,
// say "0") is recorded as an entry and the read goes on.
func (d *Device) readQueue() ([]string, error) {
	var entries []string
	for i := 0; i < maxQueueReads; i++ {
		resp, err := d.queueRead()
		if err != nil {
			var se *gpib.StatusError
			if errors.As(err, &se) || errors.Is(err, gpib.ErrReplyTooLong) {
				err = d.clearAfter(err)
			}
			return entries, err
		}
		if queueEmpty(resp) {
			break
		}
		entries = append(entries, strings.TrimSpace(resp))
	}
	return entries, nil
}

// queueEmpty reports whether resp is the error queue's "no error" reply:
// code 0 followed by a quoted message, `+0,"No error"` (page 85).
func queueEmpty(resp string) bool {
	code, msg, ok := strings.Cut(strings.TrimSpace(resp), ",")
	if !ok || !strings.HasPrefix(strings.TrimSpace(msg), `"`) {
		return false
	}
	n, err := strconv.Atoi(strings.TrimSpace(code))
	return err == nil && n == 0
}

func (d *Device) queueRead() (string, error) {
	if err := d.gpib.Write("SYST:ERR?"); err != nil {
		return "", err
	}
	return d.gpib.Read()
}

// recover sends a device clear after a timeout or an over-long reply, so
// output the multimeter still holds can't become the next query's answer
// (it keeps unread output and hands it to the next query, error -410).
// Other errors pass through unchanged.
func (d *Device) recover(err error) error {
	if err == nil || (!isTimeout(err) && !errors.Is(err, gpib.ErrReplyTooLong)) {
		return err
	}
	return d.clearAfter(err)
}

// clearAfter sends a device clear after a failed read or write and returns
// err, noting a failed clear.
func (d *Device) clearAfter(err error) error {
	if cerr := d.gpib.Clear(); cerr != nil {
		return fmt.Errorf("%w (device clear afterwards also failed: %v)", err, cerr)
	}
	return err
}

func isTimeout(err error) bool {
	var se *gpib.StatusError
	return errors.As(err, &se) && se.Timedout()
}

// parseErrorReply turns a SYST:ERR? reply into an error: nil for the
// queue's "no error" reply, an *InstrumentError otherwise.
func parseErrorReply(resp string) error {
	if queueEmpty(resp) {
		return nil
	}
	return &InstrumentError{Reply: strings.TrimSpace(resp)}
}

// Close takes the underlying GPIB device offline. Safe to call even if
// New never succeeded.
func (d *Device) Close() error {
	if d.gpib == nil {
		return nil
	}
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
