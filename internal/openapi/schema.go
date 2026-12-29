package openapi

import (
	"slices"
	"strings"

	"go.yaml.in/yaml/v3"
)

const (
	schemaWords = "$ref type properties required additionalProperties items enum const default examples format description title deprecated " + numberWords + " " + countWords + " pattern uniqueItems"
	numberWords = "minimum maximum exclusiveMinimum exclusiveMaximum multipleOf"
	countWords  = "minLength maxLength minItems maxItems minProperties maxProperties"
)

var types = []string{"string", "integer", "number", "boolean", "object", "array", "null"}

// schema reads a schema. One that comes back to itself gives the same pointer
// again, so that it ends.
func (p *parser) schema(n *yaml.Node, what string) *Schema {
	if n == nil || p.err != nil {
		return nil
	}
	if s := p.schemas[n]; s != nil {
		return s
	}
	s := &Schema{Name: p.names[n], line: n.Line}
	p.schemas[n] = s
	if n.Kind == yaml.ScalarNode && n.ShortTag() == "!!bool" {
		s.Never = !p.flag(n, what)
		return s
	}
	o := p.object(n, what, schemaWords)
	s.Description = p.text(o["description"], "description")
	if ref := o["$ref"]; ref != nil {
		p.object(n, what+" with a $ref", "$ref description")
		s.Ref = p.reference(ref)
		p.refs = append(p.refs, s)
		return s
	}
	s.Types = p.types(o["type"])
	s.Title = p.text(o["title"], "title")
	s.Format = p.text(o["format"], "format")
	s.Deprecated = p.flag(o["deprecated"], "deprecated")
	for _, r := range p.list(o["required"], "required") {
		s.Required = append(s.Required, p.text(r, "required"))
	}
	for _, e := range p.entries(o["properties"], "properties") {
		s.Properties = append(s.Properties, &Property{e.name, slices.Contains(s.Required, e.name), p.schema(e.value, "the property "+quote(clip(e.name)))})
	}
	for _, r := range s.Required {
		if !slices.ContainsFunc(s.Properties, func(x *Property) bool { return x.Name == r }) {
			s.Properties = append(s.Properties, &Property{r, true, &Schema{}})
		}
	}
	s.Additional = p.schema(o["additionalProperties"], "additionalProperties")
	s.Items = p.schema(o["items"], "items")
	for _, v := range p.list(o["enum"], "enum") {
		s.Enum = append(s.Enum, p.json(v))
	}
	for _, v := range p.list(o["examples"], "examples") {
		s.Examples = append(s.Examples, p.json(v))
	}
	s.Const, s.Default = p.json(o["const"]), p.json(o["default"])
	p.limits(s, o)
	return s
}

// types reads the word type: one name or a list of them.
func (p *parser) types(n *yaml.Node) []string {
	if n == nil {
		return nil
	}
	nodes := []*yaml.Node{n}
	if n.Kind == yaml.SequenceNode {
		nodes = n.Content
	}
	var out []string
	for _, t := range nodes {
		name := t.Value // null without quotes is a common way to write it
		if !slices.Contains(types, name) {
			p.fail(t, "the type %q is not one of %s", clip(name), strings.Join(types, ", "))
		}
		out = append(out, name)
	}
	return out
}

// limits reads the words that limit a value.
func (p *parser) limits(s *Schema, o map[string]*yaml.Node) {
	s.Limits = map[string]string{}
	for _, word := range strings.Fields(numberWords + " " + countWords) {
		n := o[word]
		if n == nil {
			continue
		}
		v := p.json(n)
		if !jsonNumber.MatchString(v) || strings.Contains(countWords, word) && strings.ContainsAny(v, "-.eE") {
			p.fail(n, "%s is not a number that it can have", word)
		}
		s.Limits[word] = v
	}
	if v := p.text(o["pattern"], "pattern"); v != "" {
		s.Limits["pattern"] = v
	}
	if p.flag(o["uniqueItems"], "uniqueItems") {
		s.Limits["uniqueItems"] = "true"
	}
}

// reference gives the schema that a $ref names. It gets a name, if it has none
// yet, and a place among the schemas of the page.
func (p *parser) reference(ref *yaml.Node) *Schema {
	n := p.resolve(ref)
	if n == nil {
		return nil
	}
	name := strings.TrimPrefix(strings.TrimPrefix(ref.Value, "#/components/schemas/"), "#/")
	if p.names[n] == "" {
		p.names[n] = name
	}
	s := p.schema(n, "the schema "+quote(clip(name)))
	p.enlist(s, p.names[n])
	return s
}

// enlist puts a schema among those of the page, once.
func (p *parser) enlist(s *Schema, name string) {
	if s != nil && !s.listed {
		s.Name, s.listed = name, true
		p.named = append(p.named, s)
	}
}

// circles refuses references that lead only to each other: they say nothing.
func (p *parser) circles() {
	done := map[*Schema]bool{}
	for _, s := range p.refs {
		seen := map[*Schema]bool{}
		for at := s; at != nil && at.Ref != nil && !done[at]; at = at.Ref {
			if seen[at] {
				p.failAt(s.line, "a $ref that leads back to itself, with nothing on the way")
				return
			}
			seen[at] = true
		}
		for at := range seen {
			done[at] = true
		}
	}
}

// Example makes a value that fits a schema, with the required properties only.
func Example(s *Schema) string {
	left := 64 << 10
	return example(s, 0, &left)
}

// example writes one value; left is how many more bytes it may write: required
// properties can refer to each other without end, and twice at every step.
func example(s *Schema, depth int, left *int) string {
	s = s.Target()
	*left--
	if s == nil || *left < 0 || depth > 12 {
		return "null"
	}
	for _, v := range append([]string{s.Const, s.Default}, append(slices.Clone(s.Examples), s.Enum...)...) {
		if v != "" && len(v) <= *left {
			*left -= len(v)
			return v
		}
	}
	if len(s.Types) == 0 {
		if len(s.Properties) == 0 {
			return "null"
		}
		return exampleObject(s, depth, left)
	}
	switch s.Types[0] {
	case "object":
		return exampleObject(s, depth, left)
	case "array":
		if min := s.Limits["minItems"]; min != "" && min != "0" {
			return "[" + example(s.Items, depth+1, left) + "]"
		}
		return "[]"
	case "string":
		switch s.Format {
		case "date-time":
			return `"2030-01-31T12:00:00Z"`
		case "date":
			return `"2030-01-31"`
		}
		return `""`
	case "integer", "number":
		if min := s.Limits["minimum"]; min != "" {
			return min
		}
		return "0"
	case "boolean":
		return "false"
	}
	return "null"
}

func exampleObject(s *Schema, depth int, left *int) string {
	var members []string
	for _, m := range s.Properties {
		if m.Required && *left > 0 {
			*left -= len(m.Name)
			members = append(members, quote(m.Name)+":"+example(m.Schema, depth+1, left))
		}
	}
	return "{" + strings.Join(members, ",") + "}"
}
