package openapi

import (
	"encoding/json"
	"fmt"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"

	"go.yaml.in/yaml/v3"
)

const (
	maxDepth = 64 // of the file; a schema of an API has some ten levels
	maxHops  = 32 // references that lead to references
	// maxWork is how many names and values are read in all: a part that many
	// others refer to is read for each of them
	maxWork = 2_000_000
)

// jsonNumber is a number as JSON writes it: YAML has other ways, such as 0x1F
// and .inf, which would not be the same in a request.
var jsonNumber = regexp.MustCompile(`^-?(0|[1-9][0-9]*)(\.[0-9]+)?([eE][+-]?[0-9]+)?$`)

// parser reads the nodes of one file. The first error stays, and what is read
// after it does not count: the callers look at err once, at the end.
type parser struct {
	name    string
	root    *yaml.Node
	schemas map[*yaml.Node]*Schema
	names   map[*yaml.Node]string // the schemas that have a name
	named   []*Schema
	refs    []*Schema
	schemes map[string]*Scheme
	work    int
	err     error
}

// fail keeps the first error, with the place of n.
func (p *parser) fail(n *yaml.Node, format string, args ...any) {
	line := 1
	if n != nil {
		line = n.Line
	}
	p.failAt(line, format, args...)
}

func (p *parser) failAt(line int, format string, args ...any) {
	if p.err == nil {
		p.err = fmt.Errorf("%s:%d: %s", p.name, line, fmt.Sprintf(format, args...))
	}
}

// spend counts what is read, and says whether to go on.
func (p *parser) spend(n *yaml.Node) bool {
	p.work += 1 + len(n.Content)
	if p.work > maxWork {
		p.fail(n, "the file refers to the same parts too often")
	}
	return p.err == nil
}

// check walks the whole tree once and refuses what no part of it may have:
// aliases (few lines of them can stand for millions), names given twice, more
// than maxDepth levels, and characters that HTML cannot hold.
func (p *parser) check(n *yaml.Node, depth int) {
	if p.err != nil {
		return
	}
	if depth > maxDepth {
		p.fail(n, "more than %d levels", maxDepth)
		return
	}
	switch n.Kind {
	case yaml.AliasNode:
		p.fail(n, "an alias (*%s) is not supported: use $ref", n.Value)
	case yaml.ScalarNode:
		if strings.ContainsFunc(n.Value, unprintable) {
			p.fail(n, "a control character in %q", clip(n.Value))
		}
	case yaml.MappingNode:
		seen := map[string]bool{}
		for i := 0; i < len(n.Content); i += 2 {
			key := n.Content[i]
			if key.Kind != yaml.ScalarNode {
				p.fail(key, "a name that is not text")
				return
			}
			if seen[key.Value] {
				p.fail(key, "%q is there twice", clip(key.Value))
			}
			seen[key.Value] = true
		}
	}
	for _, c := range n.Content {
		p.check(c, depth+1)
	}
}

// unprintable are the characters that are an error in HTML.
func unprintable(r rune) bool {
	return r < ' ' && r != '\n' && r != '\t' && r != '\r' || r >= 0x7f && r < 0xa0 || r&0xfffe == 0xfffe || r >= 0xfdd0 && r <= 0xfdef
}

// clip shortens a text of the file for an error.
func clip(s string) string {
	if utf8.RuneCountInString(s) <= 60 {
		return s
	}
	return string([]rune(s)[:60]) + "..."
}

// entry is a name with its value.
type entry struct {
	name       string
	key, value *yaml.Node
}

// entries gives what a mapping holds, in the order of the file.
func (p *parser) entries(n *yaml.Node, what string) []entry {
	if n == nil {
		return nil
	}
	if n.Kind != yaml.MappingNode {
		p.fail(n, "%s is not an object", what)
	}
	if !p.spend(n) {
		return nil
	}
	out := make([]entry, 0, len(n.Content)/2)
	for i := 0; i < len(n.Content); i += 2 {
		out = append(out, entry{n.Content[i].Value, n.Content[i], n.Content[i+1]})
	}
	return out
}

// object gives the values of a mapping that knows only the words of known, a
// list with spaces; names that begin with x- are left out.
func (p *parser) object(n *yaml.Node, what, known string) map[string]*yaml.Node {
	out := map[string]*yaml.Node{}
	for _, e := range p.entries(n, what) {
		if strings.HasPrefix(e.name, "x-") {
			continue
		}
		if !strings.Contains(" "+known+" ", " "+e.name+" ") || strings.Contains(e.name, " ") {
			p.fail(e.key, "%s: %q is not supported", what, clip(e.name))
		}
		out[e.name] = e.value
	}
	return out
}

// list gives the elements of a sequence.
func (p *parser) list(n *yaml.Node, what string) []*yaml.Node {
	if n == nil {
		return nil
	}
	if n.Kind != yaml.SequenceNode {
		p.fail(n, "%s is not a list", what)
		return nil
	}
	return n.Content
}

// text gives a string; a date without quotes is one as well.
func (p *parser) text(n *yaml.Node, what string) string {
	if n == nil {
		return ""
	}
	if n.Kind != yaml.ScalarNode || n.ShortTag() != "!!str" && n.ShortTag() != "!!timestamp" {
		p.fail(n, "%s is not text: put it in quotes", what)
		return ""
	}
	return n.Value
}

// need is text that has to be there; at is the object that should have it.
func (p *parser) need(n, at *yaml.Node, what string) string {
	if n == nil {
		p.fail(at, "%s is missing", what)
		return ""
	}
	s := p.text(n, what)
	if strings.TrimSpace(s) == "" {
		p.fail(n, "%s is empty", what)
	}
	return s
}

// flag gives true or false, and false when it is not there.
func (p *parser) flag(n *yaml.Node, what string) bool {
	if n == nil {
		return false
	}
	v := p.json(n)
	if v != "true" && v != "false" {
		p.fail(n, "%s is not true or false", what)
	}
	return v == "true"
}

// json gives a value as JSON text; numbers stay as they are written.
func (p *parser) json(n *yaml.Node) string {
	if n == nil {
		return ""
	}
	var b strings.Builder
	p.writeJSON(&b, n)
	return b.String()
}

func (p *parser) writeJSON(b *strings.Builder, n *yaml.Node) {
	if !p.spend(n) {
		return
	}
	switch n.Kind {
	case yaml.MappingNode:
		b.WriteByte('{')
		for i := 0; i < len(n.Content); i += 2 {
			if i > 0 {
				b.WriteByte(',')
			}
			b.WriteString(quote(n.Content[i].Value))
			b.WriteByte(':')
			p.writeJSON(b, n.Content[i+1])
		}
		b.WriteByte('}')
	case yaml.SequenceNode:
		b.WriteByte('[')
		for i, c := range n.Content {
			if i > 0 {
				b.WriteByte(',')
			}
			p.writeJSON(b, c)
		}
		b.WriteByte(']')
	case yaml.ScalarNode:
		switch n.ShortTag() {
		case "!!str", "!!timestamp":
			b.WriteString(quote(n.Value))
		case "!!null":
			b.WriteString("null")
		case "!!bool":
			b.WriteString(strings.ToLower(n.Value))
		case "!!int", "!!float":
			if !jsonNumber.MatchString(n.Value) {
				p.fail(n, "%q is not a number of JSON", clip(n.Value))
			}
			b.WriteString(n.Value)
		default:
			p.fail(n, "a value of the type %q is not supported", clip(n.Tag))
		}
	}
}

// quote gives a string of JSON, without the escapes that Go adds for HTML: the
// template has its own.
func quote(s string) string {
	var b strings.Builder
	e := json.NewEncoder(&b)
	e.SetEscapeHTML(false)
	_ = e.Encode(s) // a string always has a JSON form
	return strings.TrimSuffix(b.String(), "\n")
}

// resolve finds what a $ref names inside the file.
func (p *parser) resolve(n *yaml.Node) *yaml.Node {
	ref := p.text(n, "$ref")
	pointer, inside := strings.CutPrefix(ref, "#/")
	if p.err != nil {
		return nil
	}
	if !inside {
		p.fail(n, "$ref %q: only references inside the file (#/...) are supported", clip(ref))
		return nil
	}
	at := p.root
	for _, part := range strings.Split(pointer, "/") {
		name, err := url.PathUnescape(part)
		if err != nil {
			p.fail(n, "$ref %q is not a reference", clip(ref))
			return nil
		}
		name = strings.NewReplacer("~1", "/", "~0", "~").Replace(name)
		at = child(at, name)
		if at == nil {
			p.fail(n, "$ref %q: there is no such thing in the file", clip(ref))
			return nil
		}
	}
	return at
}

// child is the member or the element of n with that name, or nil.
func child(n *yaml.Node, name string) *yaml.Node {
	switch n.Kind {
	case yaml.MappingNode:
		for i := 0; i < len(n.Content); i += 2 {
			if n.Content[i].Value == name {
				return n.Content[i+1]
			}
		}
	case yaml.SequenceNode:
		if i, err := strconv.Atoi(name); err == nil && i >= 0 && i < len(n.Content) {
			return n.Content[i]
		}
	}
	return nil
}

// deref follows the references of anything but a schema; a description next
// to a $ref takes the place of the one that it leads to.
func (p *parser) deref(n *yaml.Node, what string) (*yaml.Node, string) {
	description := ""
	for range maxHops {
		if n == nil || n.Kind != yaml.MappingNode || child(n, "$ref") == nil {
			return n, description
		}
		o := p.object(n, what, "$ref description")
		if description == "" {
			description = p.text(o["description"], "description")
		}
		n = p.resolve(o["$ref"])
	}
	p.fail(n, "%s: a $ref that leads to more than %d others", what, maxHops)
	return nil, ""
}
