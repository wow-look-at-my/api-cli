package main

import (
	"sort"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	spec "github.com/wow-look-at-my/api-cli-spec"
)

// grammarTypes reads the grammar's declarations: the named types, and every
// type each element name can take.
type grammarTypes struct {
	named    map[string]*xnode
	elements map[string][]*xnode
}

func localName(n *xnode) string {
	name := n.Name()
	if i := strings.IndexByte(name, ':'); i >= 0 {
		return name[i+1:]
	}
	return name
}

func (g *grammarTypes) collect(n *xnode) {
	switch localName(n) {
	case "complexType", "simpleType":
		if name := n.Attr("name"); name != "" {
			g.named[name] = n
		}
	case "element":
		if name := n.Attr("name"); name != "" {
			g.elements[name] = append(g.elements[name], n)
		}
	}
	for _, child := range n.Children() {
		g.collect(child)
	}
}

// typeTakesText reports whether a type lets its element hold text.
func (g *grammarTypes) typeTakesText(name string) bool {
	if strings.Contains(name, ":") {
		return true
	}
	decl, ok := g.named[name]
	if !ok {
		return true
	}
	return g.declTakesText(decl)
}

func (g *grammarTypes) declTakesText(decl *xnode) bool {
	if localName(decl) == "simpleType" || decl.Attr("mixed") == "true" {
		return true
	}
	for _, child := range decl.Children() {
		switch localName(child) {
		case "simpleContent":
			return true
		case "complexContent":
			for _, ext := range child.Children() {
				if base := ext.Attr("base"); base != "" && g.typeTakesText(base) {
					return true
				}
			}
		}
	}
	return false
}

// elementTakesText reports whether one declaration of an element lets it hold
// text. A declaration with no type takes anything.
func (g *grammarTypes) elementTakesText(el *xnode) bool {
	typed := false
	if name := el.Attr("type"); name != "" {
		typed = true
		if g.typeTakesText(name) {
			return true
		}
	}
	for _, child := range el.Children() {
		switch localName(child) {
		case "complexType", "simpleType":
			typed = true
			if g.declTakesText(child) {
				return true
			}
		case "alternative":
			typed = true
			if g.typeTakesText(child.Attr("type")) {
				return true
			}
		}
	}
	return !typed
}

// The loader's list of elements that hold no text restates the grammar. This
// test derives the list from the grammar, so a new element cannot miss it.
func TestElementOnlyMatchesTheGrammar(t *testing.T) {
	root, err := parseDOM([]byte(spec.Schema))
	require.NoError(t, err)
	g := &grammarTypes{named: map[string]*xnode{}, elements: map[string][]*xnode{}}
	g.collect(root)
	require.NotEmpty(t, g.elements)

	var want []string
	for name, decls := range g.elements {
		only := true
		for _, decl := range decls {
			if g.elementTakesText(decl) {
				only = false
			}
		}
		if only {
			want = append(want, name)
		}
	}
	sort.Strings(want)

	got := elementOnly.Values()
	sort.Strings(got)
	assert.Equal(t, want, got)
}

func TestStrayTextIsALoadError(t *testing.T) {
	tests := []struct {
		name string
		xml  string
		want string
	}{
		{
			name: "a jq program as the text of response",
			xml:  `<config name="t"><command name="a"><run><request><url>http://x/</url><response><![CDATA[map(.id)]]></response></request></run></command></config>`,
			want: `<response>: unexpected text "map(.id)"`,
		},
		{
			name: "text beside the children of a command",
			xml:  `<config name="t"><command name="a"><run>true</run> lost words </command></config>`,
			want: `<command>: unexpected text "lost words"`,
		},
		{
			name: "text in a steps list",
			xml:  `<config name="t"><command name="a"><steps>echo hi</steps><run>true</run></command></config>`,
			want: `<steps>: unexpected text "echo hi"`,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := parseConfigXML([]byte(tt.xml))
			require.Error(t, err)
			assert.Contains(t, err.Error(), tt.want)
		})
	}
}

func TestStrayTextLeavesValidConfigsAlone(t *testing.T) {
	tests := []struct {
		name string
		xml  string
	}{
		{
			name: "the element form of jq",
			xml:  `<config name="t"><command name="a"><run><request><url>http://x/</url><response><jq><![CDATA[map(.id)]]></jq></response></request></run></command></config>`,
		},
		{
			name: "an entry key that shares a name with a structural element",
			xml:  `<config name="t"><command name="a"><entry><response>kept</response><steps>3</steps></entry><run>true</run></command></config>`,
		},
		{
			name: "whitespace between children",
			xml:  `<config name="t"> <command name="a"> <run>true</run> </command> </config>`,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := parseConfigXML([]byte(tt.xml))
			assert.NoError(t, err)
		})
	}
}

func TestStrayTextExcerptIsBounded(t *testing.T) {
	long := strings.Repeat("x", 200)
	_, err := parseConfigXML([]byte(`<config name="t"><command name="a"><steps>` + long + `</steps><run>true</run></command></config>`))
	require.Error(t, err)
	assert.Less(t, len(err.Error()), 200)
	assert.Contains(t, err.Error(), "...")
}
