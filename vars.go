// vars.go resolves the vars of a run.

package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"maps"
)

// varPassHook runs at the start of each var pass. A test sets it to count them.
var varPassHook func()

// mayRead reports whether a template in raw can read the context key. It errs
// toward true. A lone dot or dollar sign hands over the whole context, so it counts as a
// read of every key.
func mayRead(raw []byte, key string) bool {
	if !bytes.Contains(raw, []byte("{{")) {
		return false
	}
	return bytes.Contains(raw, []byte(key)) || hasBareContext(raw)
}

// hasBareContext reports a lone dot or dollar sign, one that no name follows. The dot of $.arg
// starts a name of its own.
func hasBareContext(raw []byte) bool {
	for i, c := range raw {
		if c != '.' && c != '$' {
			continue
		}
		if i+1 == len(raw) {
			return true
		}
		next := raw[i+1]
		if !isWordByte(next) && !(c == '$' && next == '.') {
			return true
		}
	}
	return false
}

func isWordByte(c byte) bool {
	return c == '_' || '0' <= c && c <= '9' || 'a' <= c && c <= 'z' || 'A' <= c && c <= 'Z'
}

// varsMayReadFlags reports whether the vars can change with the flags of a run.
func varsMayReadFlags(vars map[string]any) bool {
	raw, err := json.Marshal(vars)
	return err != nil || mayRead(raw, "flag")
}

// resolveContext assembles a leaf's data context from its non-flag half (base: .arg, .env, and .rest in passthrough mode), the flags this invocation supplies, and the merged vars.
//
// Vars resolve again, because both halves depend on each other: a templated flag default reads .var, and a var reads .flag. Pass a single runs without flags purely to feed those defaults. Pass runs again over the original templates a single time gather has produced the whole flag map, cobra's declared defaults included. Everything downstream — a URL, an entry, a jq program kept in a <var> — therefore sees this run's flags.
//
// Only .flag and .var differ between the contexts, so vars that read no flag keep the values of the first pass.
func resolveContext(vars, base map[string]any, gather func(preFlag map[string]any) (map[string]any, error)) (map[string]any, error) {
	preFlag := maps.Clone(base)
	preFlag["flag"] = map[string]any{}
	firstPass, err := renderVars(vars, preFlag)
	if err != nil {
		return nil, fmt.Errorf("render vars: %w", err)
	}
	preFlag["var"] = firstPass

	flagMap, err := gather(preFlag)
	if err != nil {
		return nil, err
	}

	data := maps.Clone(base)
	data["flag"] = flagMap
	if !varsMayReadFlags(vars) {
		data["var"] = firstPass
		return data, nil
	}
	renderedVars, err := renderVars(vars, data)
	if err != nil {
		return nil, fmt.Errorf("render vars: %w", err)
	}
	data["var"] = renderedVars
	return data, nil
}

// maxVarPasses caps the fixpoint iteration that resolves inter-var references.
const maxVarPasses = 10

// renderVars runs each string leaf of the merged vars map through the
// template engine with the given context. Vars may reference other vars: each
// pass makes the pass's resolved values available at `.var`, iterating to a
// fixpoint (capped at maxVarPasses). The original templates are re-rendered
// each pass, so already-resolved text is never double-processed. Non-string
// values pass through.
func renderVars(vars map[string]any, data map[string]any) (map[string]any, error) {
	if len(vars) == 0 {
		return map[string]any{}, nil
	}
	// Round-trip via JSON so we can reuse the entry walker.
	raw, err := json.Marshal(vars)
	if err != nil {
		return nil, err
	}
	chained := mayRead(raw, "var")
	cur := map[string]any{}
	for pass := 0; pass < maxVarPasses; pass++ {
		if varPassHook != nil {
			varPassHook()
		}
		ctx := make(map[string]any, len(data)+1)
		for k, v := range data {
			ctx[k] = v
		}
		ctx["var"] = cur
		v, err := renderEntry(raw, ctx)
		if err != nil {
			return nil, err
		}
		next, ok := v.(map[string]any)
		if !ok {
			if v == nil {
				return map[string]any{}, nil
			}
			return nil, fmt.Errorf("vars did not render to a map: got %T", v)
		}
		// Vars that read no var hold their final values after the first pass.
		if !chained {
			return next, nil
		}
		if pass > 0 && varsEqual(cur, next) {
			return next, nil
		}
		cur = next
	}
	return cur, nil
}

// varsEqual reports whether rendered var maps are equal by JSON identity.
func varsEqual(a, b map[string]any) bool {
	ba, err1 := json.Marshal(a)
	bb, err2 := json.Marshal(b)
	if err1 != nil || err2 != nil {
		return false
	}
	return bytes.Equal(ba, bb)
}
