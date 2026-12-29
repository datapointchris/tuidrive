package main

import (
	"bytes"
	"errors"
	"image/png"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/datapointchris/goclikit"
	"github.com/datapointchris/goselfupdate/autoupdate"

	"github.com/datapointchris/tuidrive"
	"github.com/datapointchris/tuidrive/keyscript"
	"github.com/datapointchris/tuidrive/ptyscreen"
)

// runTool runs the shipped path with the update check suppressed. goclikit resolves
// the command from os.Args, so that is where the words go.
func runTool(t *testing.T, stdin string, args ...string) (string, error) {
	t.Helper()
	original := os.Args
	os.Args = append([]string{"tuidrive"}, args...)
	t.Cleanup(func() { os.Args = original })
	var stdout bytes.Buffer
	root := rootCommand()
	root.SetOut(&stdout)
	root.SetErr(io.Discard)
	root.SetIn(strings.NewReader(stdin))
	err := execute(root, autoupdate.Config{Suppress: true})
	return stdout.String(), err
}

func TestRunPrintsAndSavesFrames(t *testing.T) {
	binary := tuidrive.Build(t, "../../internal/sampletui")
	out := filepath.Join(t.TempDir(), "frames")

	stdout, err := runTool(t, "wait sort newest\npress enter\nwait kind:\nframe opened\npress q\nexits\n",
		"run", "-", "--out", out, "--size", "80x24", "--", binary)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"--- frame opened (80x24)", "kind: note"} {
		if !strings.Contains(stdout, want) {
			t.Errorf("stdout lacks %q:\n%s", want, stdout)
		}
	}
	saved, err := os.ReadFile(filepath.Join(out, "opened.txt"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(saved), "kind: note") {
		t.Errorf("opened.txt lacks the screen:\n%s", saved)
	}
	style, err := os.ReadFile(filepath.Join(out, "opened.style"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(style), "1: 1-9 bold") {
		t.Errorf("opened.style lacks the bold title: %s", style)
	}
	picture, err := os.Open(filepath.Join(out, "opened.png"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = picture.Close() }()
	if _, err := png.Decode(picture); err != nil {
		t.Errorf("opened.png: %v", err)
	}
}

func TestRunWithoutAFramePrintsTheEndScreen(t *testing.T) {
	stdout, err := runTool(t, "wait hello\n", "run", "-", "--", "sh", "-c", "printf hello; sleep 30")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(stdout, "--- frame end") || !strings.Contains(stdout, "hello") {
		t.Errorf("stdout lacks the end screen:\n%s", stdout)
	}
}

func TestRunNamesTheFailedLineAndShowsTheScreen(t *testing.T) {
	_, err := runTool(t, "wait hello\nwait never drawn\n", "run", "-", "--timeout", "200ms", "--", "sh", "-c", "printf hello; sleep 30")
	if err == nil {
		t.Fatal("a wait that cannot pass passed")
	}
	var failed *keyscript.LineError
	if !errors.As(err, &failed) || failed.Script != "stdin" || failed.Line != 2 || failed.Text != "wait never drawn" {
		t.Errorf("error does not name stdin line 2, wait never drawn: %#v", err)
	}
	var waited *ptyscreen.WaitError
	if !errors.As(err, &waited) {
		t.Fatalf("error carries no wait failure: %v", err)
	}
	if waited.Want != `text "never drawn"` || !strings.Contains(waited.Frame.Text(), "hello") {
		t.Errorf("wait failure wants %q on a screen of %q, want text \"never drawn\" on the screen holding hello", waited.Want, waited.Frame.Text())
	}
	if errors.Is(err, goclikit.ErrUsage) {
		t.Errorf("a failed wait reads as a bad command line, which exits 2: %v", err)
	}
}

// A program that panics on a key is what a replay exists to catch, whichever line of
// the script meets the crash.
func TestRunReportsACrashWithTheScreen(t *testing.T) {
	const crash = `printf ready; read -r _; printf 'panic: nil pointer'; exit 2`
	failing := map[string]string{
		"exits expects another code": "wait ready\npress enter\nexits\n",
		"key after the crash":        "wait ready\npress enter\nwait panic\npress y\n",
		"no exits line":              "wait ready\npress enter\nwait panic\nframe after\n",
	}
	for name, script := range failing {
		t.Run(name, func(t *testing.T) {
			_, err := runTool(t, script, "run", "-", "--", "sh", "-c", crash)
			if err == nil {
				t.Fatal("a crash passed")
			}
			if !strings.Contains(err.Error(), "panic: nil pointer") {
				t.Errorf("failure lacks the crash text:\n%v", err)
			}
		})
	}
	if _, err := runTool(t, "wait ready\npress enter\nexits 2\n", "run", "-", "--", "sh", "-c", crash); err != nil {
		t.Errorf("an exits line naming the code failed: %v", err)
	}
}

func TestRunRefusesACommandLineThatCouldNeverRun(t *testing.T) {
	notADirectory := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(notADirectory, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	cases := map[string][]string{
		"unknown command":  {"bogus"},
		"no program":       {"run", "-"},
		"bad size":         {"run", "-", "--size", "wide", "--", "sh"},
		"oversized":        {"run", "-", "--size", "10000x10000", "--", "sh"},
		"bad env":          {"run", "-", "--env", "NOEQUALS", "--", "sh"},
		"missing binary":   {"run", "-", "--", "/nonexistent/program"},
		"unknown flag":     {"run", "-", "--nope", "--", "sh"},
		"zero timeout":     {"run", "-", "--timeout", "0", "--", "sh"},
		"negative timeout": {"run", "-", "--timeout", "-1s", "--", "sh"},
		"missing dir":      {"run", "-", "--dir", "/nonexistent/dir", "--", "sh"},
		"out is a file":    {"run", "-", "--out", notADirectory, "--", "sh"},
	}
	for name, args := range cases {
		t.Run(name, func(t *testing.T) {
			stdout, err := runTool(t, "wait x\n", args...)
			if !errors.Is(err, goclikit.ErrUsage) {
				t.Errorf("err = %v, want a usage error, which exits 2", err)
			}
			if stdout != "" {
				t.Errorf("a refused command line wrote to stdout:\n%s", stdout)
			}
		})
	}
}
