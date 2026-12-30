package main

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// countVarPasses counts the passes over the vars for the rest of the test.
func countVarPasses(t *testing.T) *int {
	t.Helper()
	t.Serial()
	passes := 0
	prev := varPassHook
	varPassHook = func() { passes++ }
	t.Cleanup(func() { varPassHook = prev })
	return &passes
}

func TestResolveContext_PassesPerVarShape(t *testing.T) {
	tests := []struct {
		name   string
		vars   map[string]any
		want   map[string]any
		passes int
	}{
		{"no vars", nil, map[string]any{}, 0},
		{"plain text", map[string]any{"a": "https://x.test/v1."}, map[string]any{"a": "https://x.test/v1."}, 1},
		{"reads an arg", map[string]any{"a": "id-{{ .arg.id }}"}, map[string]any{"a": "id-7"}, 1},
		{"reads the root by name", map[string]any{"a": "id-{{ $.arg.id }}"}, map[string]any{"a": "id-7"}, 1},
		{"reads a flag", map[string]any{"a": "{{ .flag.f }}"}, map[string]any{"a": "on"}, 2},
		{
			"chains through vars",
			map[string]any{"a": "{{ .var.b }}!", "b": "{{ .var.c }}?", "c": "{{ .arg.id }}"},
			map[string]any{"a": "7?!", "b": "7?", "c": "7"},
			4,
		},
		{
			"chains to a flag",
			map[string]any{"a": "{{ .var.b }}!", "b": "{{ .flag.f }}"},
			map[string]any{"a": "on!", "b": "on"},
			5,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			passes := countVarPasses(t)
			base := map[string]any{"arg": map[string]any{"id": "7"}}
			var seen any
			data, err := resolveContext(tt.vars, base, func(preFlag map[string]any) (map[string]any, error) {
				seen = preFlag["var"]
				return map[string]any{"f": "on"}, nil
			})
			require.NoError(t, err)
			assert.Equal(t, tt.want, data["var"])
			assert.Equal(t, map[string]any{"f": "on"}, data["flag"])
			assert.NotNil(t, seen, "a flag default must see the vars")
			assert.Equal(t, tt.passes, *passes)
		})
	}
}

// A template that takes the whole context reads the vars and the flags without a name for either.
func TestResolveContext_WholeContextSeesFlags(t *testing.T) {
	vars := map[string]any{"a": "{{ len (index . (printf \"%s%s\" \"fl\" \"ag\")) }}"}
	data, err := resolveContext(vars, map[string]any{}, func(map[string]any) (map[string]any, error) {
		return map[string]any{"f": "on"}, nil
	})
	require.NoError(t, err)
	assert.Equal(t, map[string]any{"a": "1"}, data["var"])
}

func TestMayRead(t *testing.T) {
	tests := []struct {
		raw  string
		want bool
	}{
		{`plain var. text`, false},
		{`{{ .arg.x }}`, false},
		{`{{ $.arg.x }}`, false},
		{`{{ $x := .arg.x }}{{ $x }}`, false},
		{`{{ .var.x }}`, true},
		{`{{ toJson . }}`, true},
		{`{{.}}`, true},
		{`{{ toJson $ }}`, true},
		{`{{ template "t" $}}`, true},
		{`{{ .arg.x }}.`, true},
	}
	for _, tt := range tests {
		t.Run(tt.raw, func(t *testing.T) {
			assert.Equal(t, tt.want, mayRead([]byte(tt.raw), "var"))
		})
	}
}
