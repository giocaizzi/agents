package cli

import (
	"bytes"
	"context"
	"errors"
	"io"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
)

func TestEditorArgv(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name, value string
		want        []string
	}{
		{"plain", "vim", []string{"vim", "f.md"}},
		{"with args", "  code  -w ", []string{"code", "-w", "f.md"}},
		{"empty", "", nil},
		{"blank", "   ", nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if diff := cmp.Diff(tt.want, editorArgv(tt.value, "f.md")); diff != "" {
				t.Errorf("argv (-want +got):\n%s", diff)
			}
		})
	}
}

func TestLaunchEditor(t *testing.T) {
	t.Parallel()
	var got []string
	var in io.Reader
	var out, errb bytes.Buffer
	stdin := strings.NewReader("")
	d := Deps{Stdin: stdin, Stdout: &out, Stderr: &errb, RunCommand: func(_ context.Context, argv []string, si io.Reader, so, se io.Writer) error {
		got, in = argv, si
		if so != &out || se != &errb {
			t.Error("streams are not wired through")
		}
		return errors.New("boom")
	}}
	if err := d.launchEditor(t.Context(), []string{"ed", "f"}); err == nil || err.Error() != "boom" {
		t.Errorf("err = %v", err)
	}
	if diff := cmp.Diff([]string{"ed", "f"}, got); diff != "" || in != io.Reader(stdin) {
		t.Errorf("argv diff %q, stdin %v", diff, in)
	}
}
