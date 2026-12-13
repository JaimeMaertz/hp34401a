//go:build windows

package hp34401a

import (
	"errors"
	"testing"
)

// The error-queue reply format is `<code>,"<message>"` (page 85), with
// `+0,"No error"` for an empty queue.
func TestParseErrorReply(t *testing.T) {
	for _, ok := range []string{`+0,"No error"`, `0,"No error"`, " +0,\"No error\"\n"} {
		if err := parseErrorReply(ok); err != nil {
			t.Errorf("%q: got %v, want nil", ok, err)
		}
	}
	for _, bad := range []string{`-222,"Data out of range"`, `-113,"Undefined header"`, `-410,"Query INTERRUPTED"`, ``, `garbage`} {
		err := parseErrorReply(bad)
		var ie *InstrumentError
		if !errors.As(err, &ie) {
			t.Errorf("%q: got %v, want *InstrumentError", bad, err)
		}
	}
}
