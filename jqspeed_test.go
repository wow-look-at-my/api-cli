package main

import (
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// A gsub must cost time in proportion to its input. A response body can hold thousands of matches.
func TestRunJQ_GsubOverManyMatchesIsLinear(t *testing.T) {
	const runs = 30000
	input := strings.Repeat("ab\"cde \n\t ", runs)
	program := `gsub("\""; "") | gsub("[\\n\\t ]+"; "_") | .[0:64]`

	start := time.Now()
	out, err := runJQ(program, input)
	elapsed := time.Since(start)

	require.NoError(t, err)
	assert.Equal(t, strings.Repeat("abcde_", 11)[:64], strings.Trim(out, "\""))
	assert.Less(t, elapsed, 5*time.Second, "gsub over %d matches took %s", runs, elapsed)
}
