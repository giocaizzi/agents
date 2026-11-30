package cli

import (
	"context"
	"slices"
	"strings"
)

const commandEdit = "edit"

// editorArgv builds the argv that opens file with the editor command named by
// value (an environment variable such as $EDITOR): the value is split on
// whitespace and the file is appended. It returns nil when value names no
// editor.
func editorArgv(value, file string) []string {
	fields := strings.Fields(value)
	if len(fields) == 0 {
		return nil
	}
	return append(slices.Clone(fields), file)
}

// resolveEditor builds the argv that opens file in $VISUAL, else $EDITOR. It
// returns nil when neither names an editor.
func (d Deps) resolveEditor(file string) []string {
	editor := d.Getenv("VISUAL")
	if strings.TrimSpace(editor) == "" {
		editor = d.Getenv("EDITOR")
	}
	return editorArgv(editor, file)
}

// launchEditor runs the editor argv with the terminal wired through, via
// Deps.RunCommand (default os/exec). The caller adds the command name to the
// error.
func (d Deps) launchEditor(ctx context.Context, argv []string) error {
	run := d.RunCommand
	if run == nil {
		run = runCommand
	}
	return run(ctx, argv, d.Stdin, d.Stdout, d.Stderr)
}
