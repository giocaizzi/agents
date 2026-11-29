package term_test

import (
	"bytes"
	"os"
	"testing"

	"github.com/giocaizzi/agents/internal/term"
)

func TestCols(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		env  map[string]string
		want int
	}{
		{"columns", map[string]string{"COLUMNS": "40"}, 40},
		{"default", nil, 80},
		{"invalid", map[string]string{"COLUMNS": "abc"}, 80},
		{"non positive", map[string]string{"COLUMNS": "0"}, 80},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got := term.Cols(&bytes.Buffer{}, env(tt.env)); got != tt.want {
				t.Errorf("Cols = %d, want %d", got, tt.want)
			}
		})
	}
}

func TestIsTTY(t *testing.T) {
	t.Parallel()
	if term.IsTTY(&bytes.Buffer{}) {
		t.Error("IsTTY(buffer) = true")
	}
	f, err := os.CreateTemp(t.TempDir(), "x")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if term.IsTTY(f) {
		t.Error("IsTTY(regular file) = true")
	}
}
