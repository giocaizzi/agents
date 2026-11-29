package cli

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"testing"

	"github.com/google/go-cmp/cmp"
)

func TestWriteJSON(t *testing.T) {
	t.Parallel()
	var buf bytes.Buffer
	if err := writeJSON(&buf, map[string]any{"name": "a<b>&c", "n": []int{1}}); err != nil {
		t.Fatal(err)
	}
	want := "{\n  \"n\": [\n    1\n  ],\n  \"name\": \"a<b>&c\"\n}\n"
	if diff := cmp.Diff(want, buf.String()); diff != "" {
		t.Errorf("writeJSON mismatch (-want +got):\n%s", diff)
	}
	if err := writeJSON(&buf, make(chan int)); err == nil {
		t.Error("writeJSON(chan) = nil, want error")
	}
}

func TestNonNil(t *testing.T) {
	t.Parallel()
	var nilSlice []string
	b, err := json.Marshal(struct {
		A []string `json:"a"`
		B []string `json:"b"`
	}{nonNil(nilSlice), nonNil([]string{"x"})})
	if err != nil {
		t.Fatal(err)
	}
	if got, want := string(b), `{"a":[],"b":["x"]}`; got != want {
		t.Errorf("got %s, want %s", got, want)
	}
}

func TestFail(t *testing.T) {
	t.Parallel()
	var out, errb bytes.Buffer
	d := Deps{Stdout: &out, Stderr: &errb, Getenv: func(string) string { return "" }}
	if code := d.fail("models", errors.New("no catalog")); code != 1 {
		t.Errorf("fail code = %d, want 1", code)
	}
	if got, want := errb.String(), "✗ models: no catalog\n"; got != want {
		t.Errorf("stderr = %q, want %q", got, want)
	}
	if out.Len() != 0 {
		t.Errorf("stdout = %q, want empty (no JSON error document)", &out)
	}
}

func TestFailASCIIOnDumbTerm(t *testing.T) {
	t.Parallel()
	var errb bytes.Buffer
	d := Deps{Stdout: &bytes.Buffer{}, Stderr: &errb, Getenv: func(k string) string {
		if k == "TERM" {
			return "dumb"
		}
		return ""
	}}
	d.fail("apply", errors.New("boom"))
	if got, want := errb.String(), "x apply: boom\n"; got != want {
		t.Errorf("stderr = %q, want %q", got, want)
	}
}

func TestTTYOverride(t *testing.T) {
	t.Parallel()
	var buf bytes.Buffer
	if (Deps{}).tty(&buf) {
		t.Error("tty(buffer) = true, want false")
	}
	if !(Deps{IsTTY: func(io.Writer) bool { return true }}).tty(&buf) {
		t.Error("tty with IsTTY override = false, want true")
	}
}
