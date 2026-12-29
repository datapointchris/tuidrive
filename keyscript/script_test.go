package keyscript

import (
	"errors"
	"slices"
	"strings"
	"testing"
)

func TestParseRefusesWhatCouldNeverRun(t *testing.T) {
	cases := map[string]string{
		"unknown verb":    "sleep 1s",
		"unknown key":     "press j nope",
		"key with no way": "press ctrl+up",
		"wait on nothing": "wait",
		"bad pattern":     "wait /(/",
		"open pattern":    "gone /abc",
		"frame path":      "frame ../escape",
		"mask needs one":  "mask abc def",
		"zero timeout":    "timeout 0s",
		"exit word":       "exits soon",
	}
	for name, line := range cases {
		t.Run(name, func(t *testing.T) {
			_, err := Parse("flow.keys", strings.NewReader("# a comment\n\n"+line+"\n"))
			if err == nil {
				t.Fatalf("%q parsed", line)
			}
			var bad *LineError
			if !errors.As(err, &bad) || bad.Script != "flow.keys" || bad.Line != 3 || bad.Text != line {
				t.Errorf("error does not name flow.keys line 3, %q: %#v", line, err)
			}
		})
	}
}

func TestParseReportsEveryBadLineAtOnce(t *testing.T) {
	_, err := Parse("flow.keys", strings.NewReader("press nope\nwait ok\nframe ../x\n"))
	joined, ok := err.(interface{ Unwrap() []error })
	if !ok {
		t.Fatalf("a script with two bad lines returned %#v, want each bad line's error", err)
	}
	var lines []int
	for _, problem := range joined.Unwrap() {
		var bad *LineError
		if !errors.As(problem, &bad) {
			t.Fatalf("problem is not a LineError: %#v", problem)
		}
		lines = append(lines, bad.Line)
	}
	if !slices.Equal(lines, []int{1, 3}) {
		t.Errorf("bad lines = %v, want [1 3]", lines)
	}
}
