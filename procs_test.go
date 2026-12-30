package main

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestProcsFor(t *testing.T) {
	tests := []struct {
		name string
		argv []string
		env  string
		ncpu int
		want int
	}{
		{"no arguments", nil, "", 96, 2},
		{"short call", []string{"--config", "x.xml", "users", "get"}, "", 96, 2},
		{"one CPU", []string{"--version"}, "", 1, 1},
		{"environment wins", []string{"--version"}, "8", 96, 0},
		{"environment wins on a server", []string{"--mcp", "http://127.0.0.1:1"}, "8", 96, 0},
		{"mcp stdio", []string{"--mcp", "stdio"}, "", 96, 2},
		{"mcp stdio with equals", []string{"--mcp=stdio"}, "", 96, 2},
		{"mcp http", []string{"--config", "x.xml", "--mcp", "http://127.0.0.1:1"}, "", 96, 0},
		{"mcp http with equals", []string{"--mcp=http://127.0.0.1:1"}, "", 96, 0},
		{"mcp sse", []string{"--mcp", "sse://127.0.0.1:1"}, "", 96, 0},
		{"mcp sse with equals", []string{"--mcp=sse://127.0.0.1:1"}, "", 96, 0},
		{"server", []string{"--config", "x.xml", "--server", "/s"}, "", 96, 0},
		{"server with equals", []string{"--server=/s"}, "", 96, 0},
		{"client", []string{"--client", "/s", "users"}, "", 96, 2},
		{"client passes the flags on", []string{"--client=/s", "--mcp", "http://127.0.0.1:1"}, "", 96, 2},
		{"flags after the terminator", []string{"run", "--", "--server", "/s"}, "", 96, 2},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.want, procsFor(tt.argv, tt.env, tt.ncpu))
		})
	}
}
