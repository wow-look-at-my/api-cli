// checkStrayText rejects text inside an element that holds child elements only.

package main

import (
	"fmt"
	"strings"

	"github.com/wow-look-at-my/go-containers/set"
)

// elementOnly names the elements whose content is child elements and nothing else.
var elementOnly = set.Of(
	"arg", "command", "config", "download", "downloads", "else", "fields", "flag", "format",
	"formats", "input", "join", "link", "mock", "preconditions", "query", "request", "response",
	"step", "steps", "tml", "transport", "transports", "tui", "value", "vars", "with",
)

// strayTextExcerptLen caps how much stray text an error quotes.
const strayTextExcerptLen = 60

// checkStrayText fails on text inside an element that holds child elements
// only. No builder reads that text, so it would vanish with no message.
func checkStrayText(n *xnode) error {
	// The children of <entry> are the keys of a JSON object. Their names are data.
	if n.Name() == "entry" {
		return nil
	}
	if elementOnly.Contains(n.Name()) {
		for _, item := range n.Content() {
			if !item.IsText() {
				continue
			}
			text := strings.TrimSpace(item.Text)
			if text == "" {
				continue
			}
			if len(text) > strayTextExcerptLen {
				text = strings.ToValidUTF8(text[:strayTextExcerptLen], "") + "..."
			}
			return fmt.Errorf("<%s>: unexpected text %q. This element holds attributes and child elements, not text", n.Name(), text)
		}
	}
	for _, child := range n.Children() {
		if err := checkStrayText(child); err != nil {
			return err
		}
	}
	return nil
}
