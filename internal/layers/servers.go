package layers

import (
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"time"

	"github.com/giocaizzi/agents/internal/apply"
)

// Keys of opencode's legacy layout, where servers sit directly under "mcp".
const (
	legacyTable = "mcp"
	serversKey  = "servers"
)

// readServers collects the servers of doc from the given table paths, first
// table winning on a repeated name, sorted by name.
func readServers(doc *apply.Object, tables, managed [][]string) []Server {
	var out []Server
	seen := map[string]bool{}
	for _, table := range tables {
		obj := lookupObject(doc, table)
		if obj == nil {
			continue
		}
		legacy := slices.Equal(table, []string{legacyTable})
		for _, name := range obj.Keys {
			entry, ok := obj.Values[name].(*apply.Object)
			if !ok || seen[name] {
				continue
			}
			if legacy && (name == serversKey || !looksLikeServer(entry)) {
				continue
			}
			seen[name] = true
			s := normalize(name, entry)
			s.KeyPath = append(slices.Clone(table), name)
			s.Managed = slices.ContainsFunc(managed, func(p []string) bool {
				return len(p) >= len(s.KeyPath) && slices.Equal(p[:len(s.KeyPath)], s.KeyPath)
			})
			out = append(out, s)
		}
	}
	slices.SortFunc(out, func(a, b Server) int {
		switch {
		case a.Name < b.Name:
			return -1
		case a.Name > b.Name:
			return 1
		}
		return 0
	})
	return out
}

// looksLikeServer tells a server entry of opencode's legacy layout from other
// keys of the mcp table.
func looksLikeServer(o *apply.Object) bool {
	for _, k := range []string{"command", "url", "type", "environment"} {
		if _, ok := o.Get(k); ok {
			return true
		}
	}
	return false
}

// normalize maps one entry, whatever the harness's own spelling, to a Server.
func normalize(name string, e *apply.Object) Server {
	s := Server{Name: name}
	s.URL = firstString(e, "url", "serverUrl", "httpUrl")
	if t, ok := e.Get("type"); ok {
		if str, isStr := t.(string); isStr && str != "" {
			s.Transport = str
		}
	}
	_, hasCommand := e.Get("command")
	switch {
	case s.Transport != "":
	case s.URL != "":
		s.Transport = "http"
	case hasCommand:
		s.Transport = "stdio"
	}
	s.Command, s.Args = commandAndArgs(e)
	s.Env = stringMap(e, "env", "environment")
	s.Headers = stringMap(e, "headers", "http_headers")
	s.ClientID = clientID(e)
	return s
}

func firstString(e *apply.Object, keys ...string) string {
	for _, k := range keys {
		if v, ok := e.Get(k); ok {
			if str := scalar(v); str != "" {
				return str
			}
		}
	}
	return ""
}

// stringMap is the first present object among keys, its scalar values
// stringified; nil when there is none or it is empty.
func stringMap(e *apply.Object, keys ...string) map[string]string {
	for _, k := range keys {
		v, ok := e.Get(k)
		if !ok {
			continue
		}
		obj, isObj := v.(*apply.Object)
		if !isObj {
			continue
		}
		out := map[string]string{}
		for _, name := range obj.Keys {
			switch obj.Values[name].(type) {
			case *apply.Object, []any:
				continue
			}
			out[name] = scalar(obj.Values[name])
		}
		if len(out) > 0 {
			return out
		}
		return nil
	}
	return nil
}

func clientID(e *apply.Object) string {
	if v, ok := e.Get("oauth"); ok {
		if o, isObj := v.(*apply.Object); isObj {
			if id := firstString(o, "clientId", "client_id"); id != "" {
				return id
			}
		}
	}
	return firstString(e, "oauthClientId")
}

// scalar prints a scalar value plainly; composites and null give "".
func scalar(v any) string {
	switch t := v.(type) {
	case string:
		return t
	case json.Number:
		return t.String()
	case bool:
		return strconv.FormatBool(t)
	case time.Time:
		return t.Format(time.RFC3339Nano)
	case nil, *apply.Object, []any:
		return ""
	}
	return fmt.Sprint(v)
}

// argText is the text of one args element: strings, numbers and booleans as
// written, any other element (object, array, null, date) as the redacted mark,
// so the positions of the other elements never shift.
func argText(el any) string {
	switch t := el.(type) {
	case string:
		return t
	case json.Number, bool, int, int64, uint64, float64:
		return scalar(t)
	}
	return apply.RedactedMark
}

// commandAndArgs reads the command, a string or (opencode) an array whose tail
// leads the arguments, then the elements of args.
func commandAndArgs(e *apply.Object) (string, []string) {
	var command string
	var args []string
	cmd, _ := e.Get("command")
	switch c := cmd.(type) {
	case string:
		command = c
	case []any:
		for i, el := range c {
			if i == 0 {
				command = scalar(el)
			} else {
				args = append(args, scalar(el))
			}
		}
	}
	if a, ok := e.Get("args"); ok {
		list, _ := a.([]any)
		for _, el := range list {
			args = append(args, argText(el))
		}
	}
	return command, args
}
