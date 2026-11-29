package apply

import (
	"errors"
	"testing"

	"github.com/google/go-cmp/cmp"
)

func TestSetKey(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name string
		f    Format
		src  string
		path []string
		want string
	}{
		{
			"toml", TOML,
			"# top\n[a]\nb = \"x\" # keep\nc = 1\n",
			[]string{"a", "b"},
			"# top\n[a]\nb = \"y\" # keep\nc = 1\n",
		},
		{
			"yaml", YAML,
			"# top\na:\n  b: x # keep\n  c: 1\n",
			[]string{"a", "b"},
			"# top\na:\n  b: y # keep\n  c: 1\n",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got, err := SetKey(tc.src, tc.f, tc.path, "y")
			if err != nil {
				t.Fatal(err)
			}
			if diff := cmp.Diff(tc.want, got); diff != "" {
				t.Errorf("SetKey (-want +got):\n%s", diff)
			}
		})
	}
}

func TestSetKeyErrors(t *testing.T) {
	t.Parallel()
	if _, err := SetKey("[a]\nb = 1\n", TOML, []string{"a", "z"}, "y"); !errors.Is(err, ErrNoKey) {
		t.Errorf("missing key: err = %v, want ErrNoKey", err)
	}
	if _, err := SetKey("{}", JSON, []string{"a"}, "y"); err == nil {
		t.Error("JSON: want an error")
	}
}
