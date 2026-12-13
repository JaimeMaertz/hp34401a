//go:build windows

package hp34401a

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/JaimeMaertz/gpib"
)

// fakeMeter simulates the parts of an HP 34401A's remote behaviour that
// the driver's error handling depends on, as the User's Guide states them:
//   - the error queue is FIFO, holds 20, and on overflow the last entry
//     becomes -350 (page 85); *CLS empties it; device clear does not
//     (page 160);
//   - unread output is kept: a new query is answered with the old data
//     and -410 is queued (-410 text);
//   - being read with nothing to send queues -420 and the read times out;
//   - device clear empties the output buffer (page 160).
//
// Command responses (which commands queue which errors) follow the error
// list. Whether a rejected query still replies was settled on a real
// 34401A (firmware 9-5-2) on 2026-12-12: FETC? on empty memory (-230) and
// MEAS? with autorange and a fixed resolution (-221) both queue the error
// and send NO reply, so the driver takes its timeout path.
type fakeMeter struct {
	id      string
	queue   []string
	output  []string // replies waiting to be read
	late    string   // a reply that arrives after the next read times out
	clears  int
	written []string
	reads   int
	// busErrOnRead > 0 makes that read (counted from 1) fail with a bus
	// error (not a timeout), leaving the reply in the output buffer, as a
	// half-transferred reply would.
	busErrOnRead int
}

var errBus = &gpib.StatusError{Op: "ibrd", Ibsta: gpib.StatusErr | gpib.StatusCmpl, Iberr: 14} // EBUS

var errTimeout = &gpib.StatusError{Op: "ibrd", Ibsta: gpib.StatusErr | gpib.StatusTimo | gpib.StatusCmpl, Iberr: 6}

func (m *fakeMeter) push(code int, msg string) {
	e := fmt.Sprintf("%+d,%q", code, msg)
	if len(m.queue) >= 20 {
		m.queue[19] = `-350,"Too many errors"`
		return
	}
	m.queue = append(m.queue, e)
}

func (m *fakeMeter) reply(s string) {
	if len(m.output) > 0 {
		m.push(-410, "Query INTERRUPTED") // old data is not overwritten
		return
	}
	m.output = append(m.output, s)
}

func (m *fakeMeter) Write(cmd string) error {
	m.written = append(m.written, cmd)
	head, args, _ := strings.Cut(cmd, " ")
	switch head {
	case "*IDN?":
		m.reply(m.id)
	case "*CLS":
		m.queue = nil
	case "SYST:ERR?":
		if len(m.queue) == 0 {
			m.reply(`+0,"No error"`)
		} else {
			m.reply(m.queue[0])
			m.queue = m.queue[1:]
		}
	case "CONF:VOLT:DC", "MEAS:VOLT:DC?":
		r, res, _ := strings.Cut(args, ",")
		if r == "2000" {
			m.push(-222, "Data out of range")
			return nil // rejected: no reply
		}
		if r == "DEF" && res != "DEF" {
			m.push(-221, "Settings conflict")
			return nil // the real meter doesn't reply (bench, 2026-12-12)
		}
		if head == "MEAS:VOLT:DC?" {
			m.reply("+1.00000000E+00")
		}
	case "FETC?":
		m.push(-230, "Data stale") // empty memory: no reply (bench, 2026-12-12)
	case "SAMP:COUN":
		if args == "60000" {
			m.push(-222, "Data out of range")
		}
	case "SLOW?":
		m.late = "+5.00000000E+00"
	case "ZERO:AUTO?":
		m.reply("0") // boolean queries answer 0 or 1
	default:
		m.push(-113, "Undefined header")
	}
	return nil
}

func (m *fakeMeter) Read() (string, error) {
	m.reads++
	if m.busErrOnRead > 0 && m.reads == m.busErrOnRead {
		return "", errBus
	}
	if len(m.output) == 0 {
		if m.late != "" {
			m.output = append(m.output, m.late) // arrives just after the timeout
			m.late = ""
		} else {
			m.push(-420, "Query UNTERMINATED")
		}
		return "", errTimeout
	}
	r := m.output[0]
	m.output = m.output[1:]
	return r, nil
}

func (m *fakeMeter) Clear() error {
	m.clears++
	m.output = nil
	m.late = ""
	return nil
}

func (m *fakeMeter) Close() error { return nil }

func openFake(t *testing.T, m *fakeMeter) *Device {
	t.Helper()
	if m.id == "" {
		m.id = "HEWLETT-PACKARD,34401A,0,11-5-2"
	}
	d, err := newOnBus("dmm", 22, m)
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func instrumentError(t *testing.T, err error) *InstrumentError {
	t.Helper()
	var ie *InstrumentError
	if !errors.As(err, &ie) {
		t.Fatalf("got %v, want an *InstrumentError", err)
	}
	return ie
}

// A query the meter rejects without replying (as the real 34401A does for
// these two, bench 2026-12-12): a timeout carrying the queue entry, the
// meter cleared, and nothing left for the next setting.
func TestQueryRejectedWithoutReply(t *testing.T) {
	for _, c := range []struct {
		name, code string
		query      func(d *Device) error
	}{
		{"MEAS? DEF,0.001", "-221", func(d *Device) error { _, err := d.MeasureDCVoltage("DEF", "0.001"); return err }},
		{"FETC? on empty memory", "-230", func(d *Device) error { _, err := d.FetchStoredMeasurement(); return err }},
	} {
		d := openFake(t, &fakeMeter{})
		err := c.query(d)
		if !isTimeout(err) {
			t.Fatalf("%s: got %v, want a timeout", c.name, err)
		}
		if ie := instrumentError(t, err); !strings.Contains(ie.Reply, c.code) {
			t.Fatalf("%s: queue entries %q, want %s", c.name, ie.Reply, c.code)
		}
		if err := d.ConfigureDCVoltage("10", "DEF"); err != nil {
			t.Fatalf("%s: next setting: %v", c.name, err)
		}
	}
}

func TestRejectedSettingIsReply(t *testing.T) {
	d := openFake(t, &fakeMeter{})
	ie := instrumentError(t, d.SetSampleCount("60000"))
	if ie.SettingAccepted() || !strings.Contains(ie.Reply, "-222") || ie.Earlier != "" {
		t.Fatalf("got Reply %q Earlier %q", ie.Reply, ie.Earlier)
	}
}

func TestRawWriteErrorIsEarlier(t *testing.T) {
	d := openFake(t, &fakeMeter{})
	if err := d.Write("BOGUS"); err != nil {
		t.Fatal(err)
	}
	ie := instrumentError(t, d.ConfigureDCVoltage("10", "DEF"))
	if !ie.SettingAccepted() || !strings.Contains(ie.Earlier, "-113") {
		t.Fatalf("got Reply %q Earlier %q", ie.Reply, ie.Earlier)
	}
}

// A rejected query: the timeout's error carries the queue entries (round 3
// H2: extractable with errors.As), the meter is cleared, and nothing is
// left for the next setting.
func TestRejectedQuery(t *testing.T) {
	m := &fakeMeter{}
	d := openFake(t, m)
	clears := m.clears
	_, err := d.MeasureDCVoltage("2000", "DEF")
	if !isTimeout(err) {
		t.Fatalf("got %v, want a timeout", err)
	}
	if ie := instrumentError(t, err); !strings.Contains(ie.Reply, "-222") {
		t.Fatalf("queue entries %q, want -222", ie.Reply)
	}
	if m.clears != clears+1 {
		t.Fatalf("device clears %d, want one after the timeout", m.clears-clears)
	}
	if err := d.ConfigureDCVoltage("10", "DEF"); err != nil {
		t.Fatalf("next setting: %v", err)
	}
}

// A late reply after a timeout must not answer the next query.
func TestLateReplyIsDiscarded(t *testing.T) {
	d := openFake(t, &fakeMeter{})
	if _, err := d.WriteRead("SLOW?"); !isTimeout(err) {
		t.Fatalf("got %v, want a timeout", err)
	}
	if id, err := d.GetID(); err != nil || !strings.Contains(id, "34401A") {
		t.Fatalf("next query got %q, %v (the late reply?)", id, err)
	}
}

// New on a meter an earlier program left with queued errors and an unread
// reply: it clears, identifies correctly, and the first setting succeeds.
func TestNewStartsClean(t *testing.T) {
	m := &fakeMeter{queue: []string{`-113,"Undefined header"`}, output: []string{"+9.99000000E+00"}}
	d := openFake(t, m)
	if err := d.ConfigureDCVoltage("10", "DEF"); err != nil {
		t.Fatalf("first setting after New: %v", err)
	}
}

func TestNewRejectsOtherInstrument(t *testing.T) {
	_, err := newOnBus("x", 5, &fakeMeter{id: "HEWLETT-PACKARD,33120A,0,7.0-5.0-1.0"})
	if err == nil {
		t.Fatal("a 33120A was accepted as a 34401A")
	}
}

// More than 20 queued errors: all 20 entries come back (the last -350) and
// the queue is left empty.
func TestQueueOverflowDrained(t *testing.T) {
	d := openFake(t, &fakeMeter{})
	for i := 0; i < 25; i++ {
		d.Write("BOGUS")
	}
	ie := instrumentError(t, d.ConfigureDCVoltage("10", "DEF"))
	entries := strings.Split(ie.Earlier, "; ")
	if len(entries) != 20 || !strings.Contains(entries[19], "-350") || !ie.SettingAccepted() {
		t.Fatalf("%d entries, last %q", len(entries), entries[len(entries)-1])
	}
	if err := d.ConfigureDCVoltage("10", "DEF"); err != nil {
		t.Fatalf("queue not empty afterwards: %v", err)
	}
}

// Round 4 F1: a bus error partway through the queue read before a setting.
// The setting is never sent, so everything read is Earlier, none of it the
// setting's own; and the meter is cleared (F3).
func TestBusErrorBeforeSettingIsEarlier(t *testing.T) {
	m := &fakeMeter{}
	d := openFake(t, m)
	d.Write("BOGUS")
	d.Write("BOGUS")
	m.reads, m.busErrOnRead = 0, 2 // the second SYST:ERR? read fails
	clears := m.clears
	err := d.ConfigureDCVoltage("10", "DEF")
	ie := instrumentError(t, err)
	if !ie.SettingAccepted() || !strings.Contains(ie.Earlier, "-113") {
		t.Fatalf("got Reply %q Earlier %q; want the -113 as Earlier", ie.Reply, ie.Earlier)
	}
	for _, w := range m.written {
		if w == "CONF:VOLT:DC 10,DEF" {
			t.Fatal("setting sent after the queue read failed")
		}
	}
	if m.clears != clears+1 {
		t.Fatalf("device clears %d, want one after the bus error", m.clears-clears)
	}
}

// Round 4 F2: a stale "0" from a query sent with Write is not the queue's
// empty reply; it and the -410 it causes are Earlier, not this setting's.
func TestStaleZeroIsNotQueueEmpty(t *testing.T) {
	d := openFake(t, &fakeMeter{})
	d.Write("ZERO:AUTO?")
	ie := instrumentError(t, d.ConfigureDCVoltage("10", "DEF"))
	if !ie.SettingAccepted() || !strings.Contains(ie.Earlier, "-410") {
		t.Fatalf("got Reply %q Earlier %q", ie.Reply, ie.Earlier)
	}
	if err := d.ConfigureDCVoltage("1", "DEF"); err != nil {
		t.Fatalf("next setting: %v", err)
	}
}

func TestQueueEmptyShape(t *testing.T) {
	for _, s := range []string{`+0,"No error"`, `0,"No error"`, " +0,\"No error\"\n"} {
		if !queueEmpty(s) {
			t.Errorf("%q not recognised as empty", s)
		}
	}
	for _, s := range []string{"0", "+0", "1", `-113,"Undefined header"`, "", "+0.00000000E+00"} {
		if queueEmpty(s) {
			t.Errorf("%q taken as the empty-queue reply", s)
		}
	}
}
