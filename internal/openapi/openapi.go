package openapi

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"net/url"
	"regexp"
	"slices"
	"strings"

	"go.yaml.in/yaml/v3"
)

// MaxSize is how large a file may be.
const MaxSize = 4 << 20

var (
	version31 = regexp.MustCompile(`^3\.1\.[0-9]+$`)
	status    = regexp.MustCompile(`^([1-5][0-9][0-9]|[1-5]XX|default)$`)
	inPath    = regexp.MustCompile(`\{([^{}/]*)\}`)
	// token is the name of a header, as RFC 9110 has it
	token     = regexp.MustCompile("^[A-Za-z0-9!#$%&'*+.^_`|~-]+$")
	yamlLine  = regexp.MustCompile(`(?s)^line ([0-9]+): (.*)$`)
	mediaType = regexp.MustCompile(`^[A-Za-z0-9!#$&^_.+*-]+/[A-Za-z0-9!#$&^_.+*-]+(;.*)?$`)
	// ownHeader are the headers that the page or the browser sets: a script
	// cannot send them, or they are not parameters for OpenAPI
	ownHeader = regexp.MustCompile(`(?i)^(accept|accept-charset|accept-encoding|access-control-.*|authorization|connection|content-length|content-type|cookie2?|date|dnt|expect|host|keep-alive|origin|permissions-policy|proxy-.*|referer|sec-.*|set-cookie|te|trailer|transfer-encoding|upgrade|via)$`)
	notShell  = regexp.MustCompile(`[^A-Z0-9_]+`)
	methods   = []string{"get", "put", "post", "delete", "patch", "head", "options"}
)

// Parse reads an OpenAPI file; name is what errors call it.
func Parse(name string, source []byte) (*Document, error) {
	if len(source) > MaxSize {
		return nil, fmt.Errorf("%s: larger than %d MiB", name, MaxSize>>20)
	}
	var file, more yaml.Node
	d := yaml.NewDecoder(bytes.NewReader(source))
	if err := d.Decode(&file); err != nil {
		if errors.Is(err, io.EOF) {
			return nil, fmt.Errorf("%s:1: the file is empty", name)
		}
		line, what := "1", strings.TrimPrefix(err.Error(), "yaml: ") // yaml leaves out the first line
		if m := yamlLine.FindStringSubmatch(what); m != nil {
			line, what = m[1], m[2]
		}
		return nil, fmt.Errorf("%s:%s: %s", name, line, what)
	}
	if len(file.Content) == 0 {
		return nil, fmt.Errorf("%s:1: the file is empty", name)
	}
	p := &parser{name: name, root: file.Content[0], schemas: map[*yaml.Node]*Schema{}, names: map[*yaml.Node]string{}, schemes: map[string]*Scheme{}}
	if err := d.Decode(&more); !errors.Is(err, io.EOF) {
		p.fail(&more, "a second document in the file")
	}
	p.check(p.root, 0)
	if p.err != nil {
		return nil, p.err
	}
	doc := p.document()
	p.circles()
	if p.err != nil {
		return nil, p.err
	}
	return doc, nil
}

func (p *parser) document() *Document {
	// the version first: a file of another one has other words
	if v := child(p.root, "swagger"); v != nil {
		p.fail(v, "OpenAPI 2.0 is not supported: 3.1 is")
	}
	if v := p.need(child(p.root, "openapi"), p.root, "openapi"); !version31.MatchString(v) {
		p.fail(child(p.root, "openapi"), "OpenAPI %q is not supported: 3.1 is", clip(v))
	}
	o := p.object(p.root, "the file", "openapi info servers paths components security tags")
	info := o["info"]
	if info == nil {
		p.fail(p.root, "info is missing")
	}
	i := p.object(info, "info", "title version summary description license contact termsOfService")
	doc := &Document{
		Title: p.need(i["title"], info, "info: title"), Version: p.need(i["version"], info, "info: version"),
		Summary: p.text(i["summary"], "summary"), Description: p.text(i["description"], "description"),
		Terms: p.text(i["termsOfService"], "termsOfService"),
	}
	license := p.object(i["license"], "license", "name identifier url")
	doc.License = words(p.text(license["name"], "name"), p.text(license["url"], "url"))
	p.text(license["identifier"], "identifier")
	contact := p.object(i["contact"], "contact", "name url email")
	doc.Contact = words(p.text(contact["name"], "name"), p.text(contact["email"], "email"), p.text(contact["url"], "url"))
	doc.Servers = p.servers(o["servers"])

	p.components(o["components"], doc)
	doc.Groups = p.paths(o, doc)
	doc.Schemas = p.named
	return doc
}

// words joins the texts that are there.
func words(texts ...string) string {
	return strings.Join(slices.DeleteFunc(texts, func(s string) bool { return s == "" }), ", ")
}

// servers reads where the API is. Another server is refused: the page sends
// the token to nobody but the server that it came from.
func (p *parser) servers(n *yaml.Node) []Server {
	var out []Server
	for _, s := range p.list(n, "servers") {
		o := p.object(s, "a server", "url description")
		address := p.need(o["url"], s, "a server: url")
		u, err := url.Parse(address)
		if err != nil || u.Scheme != "" || u.Host != "" || strings.HasPrefix(address, "//") || strings.ContainsAny(address, "\\?#{} \t\r\n") {
			p.fail(s, "the server %q is not supported: only a path on the server of the page is, such as / or /api", clip(address))
		}
		out = append(out, Server{address, p.text(o["description"], "description")})
	}
	if len(out) == 0 {
		out = []Server{{URL: "/"}}
	}
	return out
}

// components reads the parts that others refer to. All are read, used or not:
// an error in one is an error of the file.
func (p *parser) components(n *yaml.Node, doc *Document) {
	o := p.object(n, "components", "schemas parameters responses requestBodies headers securitySchemes")
	schemas := p.entries(o["schemas"], "schemas")
	for _, e := range schemas {
		p.names[e.value] = e.name
	}
	for _, e := range schemas {
		p.enlist(p.schema(e.value, "the schema "+quote(clip(e.name))), e.name)
	}
	for _, e := range p.entries(o["parameters"], "parameters") {
		p.parameter(e.value)
	}
	for _, e := range p.entries(o["headers"], "headers") {
		p.header(e)
	}
	for _, e := range p.entries(o["responses"], "responses") {
		p.response(e.name, e.value)
	}
	for _, e := range p.entries(o["requestBodies"], "requestBodies") {
		p.body(e.value)
	}
	for _, e := range p.entries(o["securitySchemes"], "securitySchemes") {
		s := p.scheme(e)
		if s == nil {
			return
		}
		doc.Schemes = append(doc.Schemes, s)
		p.schemes[e.name] = s
	}
	variables(doc.Schemes)
}

// scheme reads a way to sign in: a bearer token, or a key in a header.
func (p *parser) scheme(e entry) *Scheme {
	n, description := p.deref(e.value, "a security scheme")
	what := "the security scheme " + quote(clip(e.name))
	o := p.object(n, what, "type description scheme bearerFormat in name")
	s := &Scheme{Name: e.name, Description: description}
	if s.Description == "" {
		s.Description = p.text(o["description"], "description")
	}
	switch kind := p.need(o["type"], e.value, what+": type"); kind {
	case "http":
		if scheme := p.need(o["scheme"], e.value, what+": scheme"); !strings.EqualFold(scheme, "bearer") {
			p.fail(o["scheme"], "%s: the scheme %q is not supported: bearer is", what, clip(scheme))
		}
		p.text(o["bearerFormat"], "bearerFormat")
		s.Header, s.Prefix = "Authorization", "Bearer "
	case "apiKey":
		if in := p.need(o["in"], e.value, what+": in"); in != "header" {
			p.fail(o["in"], "%s: a key in %q is not supported: one in a header is", what, clip(in))
		}
		s.Header = p.need(o["name"], e.value, what+": name")
		if !token.MatchString(s.Header) || ownHeader.MatchString(s.Header) && !strings.EqualFold(s.Header, "authorization") {
			p.fail(o["name"], "%s: a page cannot send the header %q", what, clip(s.Header))
		}
	default:
		p.fail(o["type"], "%s: the type %q is not supported: http and apiKey are", what, clip(kind))
	}
	if p.err != nil {
		return nil
	}
	return s
}

// variables names the variable of the shell for each scheme: TOKEN if there is
// only one, and otherwise its name.
func variables(schemes []*Scheme) {
	used := map[string]bool{}
	for _, s := range schemes {
		s.Variable = "TOKEN"
		if len(schemes) > 1 {
			s.Variable = "TOKEN_" + strings.Trim(notShell.ReplaceAllString(strings.ToUpper(s.Name), "_"), "_")
		}
		for used[s.Variable] {
			s.Variable += "_"
		}
		used[s.Variable] = true
	}
}

// security gives the schemes that an operation can use, and what the file says
// for all operations when it says nothing itself.
func (p *parser) security(n *yaml.Node) []*Scheme {
	var out []*Scheme
	for _, one := range p.list(n, "security") {
		for _, e := range p.entries(one, "security") {
			s := p.schemes[e.name]
			if s == nil {
				p.fail(e.key, "security: there is no scheme %q in components", clip(e.name))
				return nil
			}
			if len(p.list(e.value, "security: "+quote(clip(e.name)))) > 0 {
				p.fail(e.value, "security: scopes are not supported")
			}
			if !slices.Contains(out, s) {
				out = append(out, s)
			}
		}
	}
	return out
}

// paths reads all operations, and puts each under its first tag.
func (p *parser) paths(o map[string]*yaml.Node, doc *Document) []*Group {
	tags := map[string]string{}
	for _, t := range p.list(o["tags"], "tags") {
		tag := p.object(t, "a tag", "name description")
		tags[p.need(tag["name"], t, "a tag: name")] = p.text(tag["description"], "description")
	}
	security := p.security(o["security"])
	var groups []*Group
	seen := map[string]bool{}
	for _, e := range p.entries(o["paths"], "paths") {
		if strings.HasPrefix(e.name, "x-") {
			continue
		}
		if !strings.HasPrefix(e.name, "/") || strings.HasPrefix(e.name, "//") || strings.ContainsAny(e.name, "\\?# \t\r\n") {
			p.fail(e.key, "the path %q is not one that begins with / and has no \\, ?, # or space", clip(e.name))
		}
		item := p.object(e.value, "the path "+clip(e.name), "summary description parameters "+strings.Join(methods, " "))
		p.text(item["summary"], "summary")
		about := p.text(item["description"], "description")
		common := p.parameters(item["parameters"])
		for _, m := range p.entries(e.value, "") {
			if !slices.Contains(methods, m.name) {
				continue
			}
			op, tag := p.operation(m, e.name, common, security)
			if op == nil {
				return nil
			}
			if op.Description == "" {
				op.Description = about
			}
			if seen[op.ID] {
				p.fail(m.key, "the operationId %q is there twice", clip(op.ID))
			}
			seen[op.ID] = true
			i := slices.IndexFunc(groups, func(g *Group) bool { return g.Name == tag })
			if i < 0 {
				i = len(groups)
				groups = append(groups, &Group{Name: tag, Description: tags[tag]})
			}
			groups[i].Operations = append(groups[i].Operations, op)
		}
	}
	return groups
}

// operation reads one method of a path, and gives its first tag. A method
// without operationId gets one from the method and the path.
func (p *parser) operation(m entry, path string, common []*Parameter, security []*Scheme) (*Operation, string) {
	what := m.name + " " + clip(path)
	o := p.object(m.value, what, "operationId summary description tags parameters requestBody responses deprecated security")
	op := &Operation{
		ID: p.text(o["operationId"], "operationId"), Method: strings.ToUpper(m.name), Path: path,
		Summary: p.text(o["summary"], "summary"), Description: p.text(o["description"], "description"),
		Deprecated: p.flag(o["deprecated"], "deprecated"), Schemes: security,
	}
	if op.ID == "" {
		op.ID = m.name + path
	}
	if strings.ContainsAny(op.ID, " \t\r\n") || strings.HasPrefix(op.ID, "schema/") {
		p.fail(m.key, "%s: the operationId %q cannot be part of an address", what, clip(op.ID))
	}
	if o["security"] != nil {
		op.Schemes = p.security(o["security"])
	}
	tag := ""
	for i, t := range p.list(o["tags"], "tags") {
		if s := p.text(t, "a tag"); i == 0 {
			tag = s
		}
	}
	op.Parameters = slices.Clone(common)
	for _, own := range p.parameters(o["parameters"]) {
		same := func(c *Parameter) bool { return c.Name == own.Name && c.In == own.In }
		if i := slices.IndexFunc(op.Parameters, same); i >= 0 {
			op.Parameters[i] = own
		} else {
			op.Parameters = append(op.Parameters, own)
		}
	}
	p.inPath(m.key, what, op)
	if body := o["requestBody"]; body != nil {
		if m.name == "get" || m.name == "head" {
			p.fail(body, "%s: a browser cannot send a body with it", what)
		}
		op.Body = p.body(body)
	}
	if len(p.entries(o["responses"], "responses")) == 0 {
		p.fail(m.key, "%s: responses are missing", what)
	}
	for _, r := range p.entries(o["responses"], "responses") {
		if strings.HasPrefix(r.name, "x-") {
			continue
		}
		if !status.MatchString(r.name) {
			p.fail(r.key, "%s: the status %q is not a number such as 200, a class such as 4XX, or default", what, clip(r.name))
		}
		op.Responses = append(op.Responses, p.response(r.name, r.value))
	}
	if p.err != nil {
		return nil, ""
	}
	return op, tag
}

// inPath holds the parameters in the path against the names in it.
func (p *parser) inPath(at *yaml.Node, what string, op *Operation) {
	names := map[string]bool{}
	for _, m := range inPath.FindAllStringSubmatch(op.Path, -1) {
		names[m[1]] = true
	}
	if strings.ContainsAny(inPath.ReplaceAllString(op.Path, ""), "{}") {
		p.fail(at, "%s: the braces in the path do not match", what)
	}
	for _, x := range op.Parameters {
		if x.In == "path" {
			if !names[x.Name] {
				p.fail(at, "%s: the parameter %q is not in the path", what, clip(x.Name))
			}
			delete(names, x.Name)
		}
	}
	for name := range names {
		p.fail(at, "%s: there is no parameter for {%s}", what, clip(name))
	}
}

func (p *parser) parameters(n *yaml.Node) []*Parameter {
	var out []*Parameter
	for _, one := range p.list(n, "parameters") {
		x := p.parameter(one)
		if x == nil {
			return nil
		}
		if slices.ContainsFunc(out, func(o *Parameter) bool { return o.Name == x.Name && o.In == x.In }) {
			p.fail(one, "the parameter %q is there twice", clip(x.Name))
		}
		out = append(out, x)
	}
	return out
}

// parameter reads a parameter: a simple value in the path, the query or a
// header.
func (p *parser) parameter(n *yaml.Node) *Parameter {
	at, description := p.deref(n, "a parameter")
	o := p.object(at, "a parameter", "name in description required deprecated schema example")
	x := &Parameter{
		Name: p.need(o["name"], at, "a parameter: name"), Description: description,
		Required: p.flag(o["required"], "required"), Deprecated: p.flag(o["deprecated"], "deprecated"), Example: p.json(o["example"]),
	}
	what := "the parameter " + quote(clip(x.Name))
	x.In = p.need(o["in"], at, what+": in")
	if x.Description == "" {
		x.Description = p.text(o["description"], "description")
	}
	switch {
	case !slices.Contains([]string{"path", "query", "header"}, x.In):
		p.fail(o["in"], "%s: in %q is not supported: path, query and header are", what, clip(x.In))
	case x.In == "path" && !x.Required:
		p.fail(at, "%s: it is in the path, and must have required: true", what)
	case x.In == "header" && !token.MatchString(x.Name):
		p.fail(o["name"], "%s is not the name of a header", what)
	case x.In == "header" && ownHeader.MatchString(x.Name):
		p.fail(o["name"], "%s: a page cannot send this header, or sets it itself", what)
	case o["schema"] == nil:
		p.fail(at, "%s: schema is missing", what)
	}
	x.Schema = p.schema(o["schema"], "the schema of "+what)
	if p.err == nil && x.Kind() == "" {
		p.fail(o["schema"], "%s: only one of the types string, integer, number and boolean is supported", what)
	}
	if p.err != nil {
		return nil
	}
	return x
}

// Kind is the type of a parameter, apart from null: string, integer, number or
// boolean, and nothing for any other.
func (x *Parameter) Kind() string {
	s := x.Schema.Target()
	if s == nil {
		return ""
	}
	kind := ""
	for _, t := range s.Types {
		switch {
		case t == "null":
		case kind != "" || t == "object" || t == "array":
			return ""
		default:
			kind = t
		}
	}
	return kind
}

// header reads a header of an answer.
func (p *parser) header(e entry) *Parameter {
	at, description := p.deref(e.value, "a header")
	what := "the header " + quote(clip(e.name))
	o := p.object(at, what, "description required deprecated schema example")
	if description == "" {
		description = p.text(o["description"], "description")
	}
	return &Parameter{
		Name: e.name, Description: description, Required: p.flag(o["required"], "required"), Deprecated: p.flag(o["deprecated"], "deprecated"),
		Schema: p.schema(o["schema"], "the schema of "+what), Example: p.json(o["example"]),
	}
}

func (p *parser) body(n *yaml.Node) *Body {
	at, description := p.deref(n, "a body")
	o := p.object(at, "a body", "description required content")
	b := &Body{Description: description, Required: p.flag(o["required"], "required")}
	if description == "" {
		b.Description = p.text(o["description"], "description")
	}
	kinds := p.entries(o["content"], "content")
	if len(kinds) != 1 || kinds[0].name != "application/json" {
		p.fail(at, "a body: only application/json is supported")
		return b
	}
	c := p.content(kinds[0])
	b.Schema, b.Example = c.Schema, c.Example
	if b.Example == "" && p.err == nil {
		b.Example = Example(c.Schema)
	}
	return b
}

func (p *parser) content(e entry) *Content {
	if !mediaType.MatchString(e.name) {
		p.fail(e.key, "%q is not a type of content", clip(e.name))
	}
	o := p.object(e.value, clip(e.name), "schema example examples")
	c := &Content{Type: e.name, Schema: p.schema(o["schema"], "the schema of "+clip(e.name)), Example: p.json(o["example"])}
	for _, x := range p.entries(o["examples"], "examples") {
		one := p.object(x.value, "an example", "summary description value")
		p.text(one["summary"], "summary")
		p.text(one["description"], "description")
		if v := p.json(one["value"]); c.Example == "" {
			c.Example = v
		}
	}
	return c
}

func (p *parser) response(name string, n *yaml.Node) *Response {
	at, description := p.deref(n, "a response")
	o := p.object(at, "the response "+quote(clip(name)), "description headers content")
	r := &Response{Status: name, Description: p.need(o["description"], at, "the response "+quote(clip(name))+": description")}
	if description != "" {
		r.Description = description
	}
	for _, e := range p.entries(o["headers"], "headers") {
		r.Headers = append(r.Headers, p.header(e))
	}
	for _, e := range p.entries(o["content"], "content") {
		r.Contents = append(r.Contents, p.content(e))
	}
	return r
}
