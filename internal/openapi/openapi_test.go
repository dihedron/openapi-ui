package openapi

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"
)

//go:embed testdata/everything.yaml
var everything string

func parse(t *testing.T, source string) *Document {
	t.Helper()
	doc, err := Parse("api.yaml", []byte(source))
	if err != nil {
		t.Fatal(err)
	}
	return doc
}

func operation(t *testing.T, doc *Document, id string) *Operation {
	t.Helper()
	for _, g := range doc.Groups {
		for _, o := range g.Operations {
			if o.ID == id {
				return o
			}
		}
	}
	t.Fatalf("there is no operation %s", id)
	return nil
}

func TestEverything(t *testing.T) {
	doc := parse(t, everything)
	if len(doc.Groups) != 2 || doc.Groups[0].Name != "books" || doc.Groups[0].Description != "What can be read" || doc.Groups[1].Name != "" || len(doc.Groups[1].Operations) != 5 {
		t.Errorf("groups: %+v", doc.Groups)
	}
	if doc.License != "MIT, https://example.org/license" || len(doc.Servers) != 2 {
		t.Errorf("%q, %v", doc.License, doc.Servers)
	}

	// the parameter of the operation takes the place of that of the path
	list := operation(t, doc, "listBooks")
	if len(list.Parameters) != 5 || list.Parameters[0].Name != "limit" || list.Parameters[0].Schema.Limits["maximum"] != "500" {
		t.Errorf("parameters: %+v", list.Parameters)
	}
	if list.Description != "For both methods" || len(list.Schemes) != 2 || list.Schemes[0].Variable != "TOKEN_BEARER" {
		t.Errorf("%+v", list)
	}
	if e := list.Responses[0].Contents[0].Example; !strings.Contains(e, "12345678901234567890") {
		t.Errorf("a large number changed: %s", e)
	}
	if list.Responses[1].Description != "A mistake in the request" || list.Responses[2].Description != "What went wrong" {
		t.Error("the description next to a $ref is not the one that counts")
	}

	// the body is made from the required properties
	add := operation(t, doc, "addBook")
	want := `{"title":"Emma","kind":"novel","weight":0.1,"printed":"2030-01-31","pages":[""],"on_loan":false,"missing":null}`
	if add.Body.Example != want {
		t.Errorf("example %s, want %s", add.Body.Example, want)
	}
	if len(add.Schemes) != 1 || add.Schemes[0].Header != "X-Library-Card" || !add.Deprecated {
		t.Errorf("%+v", add)
	}
	if put := operation(t, doc, "put/books/{id}/pages/{page}"); len(put.Schemes) != 0 || put.Body.Required || put.Body.Example != `{"text":"It is a truth"}` {
		t.Errorf("%+v", put)
	}

	// a schema that comes back to itself is the same one; one without a name
	// of its own gets it from the reference
	var names []string
	for _, s := range doc.Schemas {
		names = append(names, s.Name)
	}
	if !slices.Contains(names, "Book") || !slices.Contains(names, "Book/properties/note") {
		t.Errorf("schemas: %v", names)
	}
	book := doc.Schemas[slices.Index(names, "Book")]
	for _, p := range book.Properties {
		if p.Name == "sequel" && p.Schema.Target() != book {
			t.Error("the schema does not come back to itself")
		}
	}
}

// the same file in JSON gives the same document
func TestJSON(t *testing.T) {
	doc := parse(t, `{"openapi":"3.1.1","info":{"title":"t","version":"1"},"paths":{"/a":{"get":{"responses":{"200":{"description":"d"}}}}}}`)
	if operation(t, doc, "get/a").Responses[0].Description != "d" || doc.Servers[0].URL != "/" {
		t.Errorf("%+v", doc)
	}
}

// what the reader does not know is an error, on the line where it is
func TestRefused(t *testing.T) {
	parse(t, everything)
	for _, c := range []struct{ old, new, want string }{
		{"openapi: 3.1.0", "openapi: 3.0.3", `OpenAPI "3.0.3" is not supported`},
		{"openapi: 3.1.0", "openapi: 3.1", "openapi is not text: put it in quotes"},
		{"openapi: 3.1.0", `swagger: "2.0"`, "OpenAPI 2.0 is not supported"},
		{"x-left-out: {anything: [goes, here]}", "webhooks: {}", `the file: "webhooks" is not supported`},
		{"x-left-out: {anything: [goes, here]}", "info: {}", `"info" is there twice`},
		{"x-left-out: {anything: [goes, here]}", "x-a: &a {}\nx-b: *a", "an alias (*a) is not supported"},
		{"x-left-out: {anything: [goes, here]}", `x-a: "a\u0001"`, "a control character"},
		{"x-left-out: {anything: [goes, here]}", "? [a]\n: b", "a name that is not text"},
		{"x-left-out: {anything: [goes, here]}", "x-a: " + strings.Repeat("[", 70) + strings.Repeat("]", 70), "more than 64 levels"},
		{`version: "1.4"`, "version: 1.4", "info: version is not text: put it in quotes"},
		{`version: "1.4"`, `version: ""`, "info: version is empty"},
		{"{url: /, description: This one}", "{url: https://example.org}", "only a path on the server of the page is"},
		{"{url: /, description: This one}", "{url: //example.org}", "only a path on the server of the page is"},
		{"{url: /, description: This one}", `{url: "/\\example.org"}`, "only a path on the server of the page is"},
		{"{url: /, description: This one}", `{url: "/{v}"}`, "only a path on the server of the page is"},
		{"{url: /, description: This one}", "{url: /, variables: {}}", `a server: "variables" is not supported`},
		{"  - bearer: []\n", "  - nobody: []\n", `security: there is no scheme "nobody"`},
		{"  - bearer: []\n", "  - bearer: [read]\n", "scopes are not supported"},
		{"  /books:\n", "  books:\n", `the path "books" is not one that begins with /`},
		{"    summary: All books", "    servers: []", `the path /books: "servers" is not supported`},
		{"      operationId: listBooks", "      operationId: addBook", `the operationId "addBook" is there twice`},
		{"      operationId: listBooks", "      operationId: list books", "cannot be part of an address"},
		{"      operationId: listBooks", "      callbacks: {}", `get /books: "callbacks" is not supported`},
		{"      operationId: listBooks", "      requestBody: {}", "a browser cannot send a body with it"},
		{"{name: lent, in: query,", "{name: lent, in: cookie,", `the parameter "lent": in "cookie" is not supported`},
		{"{name: lent, in: query,", "{name: kind, in: query,", `the parameter "kind" is there twice`},
		{"{name: lent, in: query,", "{name: lent, in: query, style: form,", `a parameter: "style" is not supported`},
		{"schema: {type: [boolean, \"null\"]}", "schema: {type: array}", "only one of the types string, integer, number and boolean"},
		{"schema: {type: [boolean, \"null\"]}", "schema: {type: [boolean, integer]}", "only one of the types string, integer, number and boolean"},
		{", schema: {type: [boolean, \"null\"]}", "", `the parameter "lent": schema is missing`},
		{"name: X-Trace,", "name: Cookie,", "a page cannot send this header"},
		{"name: X-Trace,", "name: X Trace,", "is not the name of a header"},
		{"minimum: 1, maximum: 500", "minimum: x", "minimum is not a number"},
		{"minLength: 2", "minLength: 2.5", "minLength is not a number"},
		{"        4XX: {$ref", "        6XX: {$ref", `the status "6XX" is not`},
		{"            text/event-stream: {}", "            text: {}", `"text" is not a type of content`},
		{`          description: Some books`, `          links: {}`, `"links" is not supported`},
		{"{name: page, in: path, required: true,", "{name: page, in: path,", "must have required: true"},
		{"{name: page, in: path, required: true,", "{name: leaf, in: path, required: true,", `the parameter "leaf" is not in the path`},
		{"      - {name: page, in: path, required: true, schema: {type: integer}}\n", "", "there is no parameter for {page}"},
		{"  /books/{id}/pages/{page}:", "  /books/{id}/pages/{page}}:", "the braces in the path do not match"},
		{`      responses: {"204": {description: Gone}}`, "      responses: {}", "responses are missing"},
		{`{"204": {description: Gone}}`, `{"204": {}}`, `the response "204": description is missing`},
		{"          application/json:\n            examples: {one", "          text/plain:\n            examples: {one", "only application/json is supported"},
		{"scheme: bearer, bearerFormat", "scheme: basic, bearerFormat", `the scheme "basic" is not supported`},
		{"bearer: {type: http,", "bearer: {type: oauth2,", `the type "oauth2" is not supported`},
		{"{type: apiKey, in: header,", "{type: apiKey, in: cookie,", `a key in "cookie" is not supported`},
		{"name: X-Library-Card", "name: Host", `a page cannot send the header "Host"`},
		{"      title: Book\n", "      allOf: []\n", `the schema "Book": "allOf" is not supported`},
		{"      title: Book\n", "      nullable: true\n", `the schema "Book": "nullable" is not supported`},
		{"      minProperties: 1", "      minProperties: -1", "minProperties is not a number"},
		{"      additionalProperties: false", "      additionalProperties: no thanks", "additionalProperties is not an object"},
		{"      type: object\n      title", "      type: file\n      title", `the type "file" is not one of`},
		{"number: {type: integer, minimum: 1,", "number: {type: integer, minimum: 0x1F,", `"0x1F" is not a number of JSON`},
		{"anything: true", "anything: {$ref: other.yaml}", "only references inside the file"},
		{"anything: true", `anything: {$ref: "#/components/schemas/Nobody"}`, "there is no such thing in the file"},
		{"anything: true", `anything: {$ref: "#/components/schemas/Kind", type: string}`, `with a $ref: "type" is not supported`},
		{"anything: true", `anything: {$ref: "#/components/schemas/Book/properties/anything"}`, "a $ref that leads back to itself"},
		{"anything: true", `anything: {const: !!binary aGk=}`, "is not supported"},
		{"    limit: {name: limit, in: query, schema: {type: integer}}", `    limit: {$ref: "#/components/parameters/limit"}`, "a $ref that leads to more than 32 others"},
	} {
		at := strings.Index(everything, c.old)
		if at < 0 {
			t.Errorf("the file has no %q", c.old)
			continue
		}
		doc, err := Parse("api.yaml", []byte(strings.Replace(everything, c.old, c.new, 1)))
		if err == nil || doc != nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%q for %q: %v, want %s", c.new, c.old, err, c.want)
			continue
		}
		// the line is that of the change, or near it for what is missing
		var line int
		if _, scan := fmt.Sscanf(err.Error(), "api.yaml:%d:", &line); scan != nil {
			t.Errorf("no line in %q", err)
		}
		if is := 1 + strings.Count(everything[:at], "\n"); line < is-10 || line > is+5 {
			if !strings.Contains(c.want, "leads") && !strings.Contains(c.want, "is there twice") { // found at the other one
				t.Errorf("%q: line %d, and the change is on %d", c.want, line, is)
			}
		}
	}
	for source, want := range map[string]string{
		"":                               "the file is empty",
		"# nothing":                      "the file is empty",
		"[]":                             "openapi is missing",
		"a: [":                           "api.yaml:1: ",
		"a: b\nc: d: e":                  "api.yaml:2: ",
		`{"a": "\ud83d\ude00"}`:          "api.yaml:1: found invalid Unicode",
		everything + "\n---\na: b\n":     "a second document",
		strings.Repeat(" ", MaxSize+1):   "larger than 4 MiB",
		"openapi: 3.1.0\npaths: {}\n":    "info is missing",
		"openapi: 3.1.0\ninfo: {a: b}\n": `info: "a" is not supported`,
	} {
		if _, err := Parse("api.yaml", []byte(source)); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%.40q: %v, want %s", source, err, want)
		}
	}
}

// a small file that refers to its parts again and again does not keep the tool
// busy: neither the reading nor the example grows without end
func TestExplosion(t *testing.T) {
	var b strings.Builder
	b.WriteString("openapi: 3.1.0\ninfo: {title: t, version: v}\npaths:\n  /a:\n    post:\n      requestBody: {content: {application/json: {schema: {$ref: '#/components/schemas/s0'}}}}\n      responses: {default: {description: d}}\ncomponents:\n  schemas:\n")
	for i := range 40 {
		fmt.Fprintf(&b, "    s%d: {type: object, required: [a, b], properties: {a: {$ref: '#/components/schemas/s%d'}, b: {$ref: '#/components/schemas/s%d'}}}\n", i, (i+1)%40, (i+1)%40)
	}
	e := operation(t, parse(t, b.String()), "post/a").Body.Example
	if len(e) > 1<<20 || !json.Valid([]byte(e)) {
		t.Errorf("an example of %d bytes, valid: %v", len(e), json.Valid([]byte(e)))
	}

	b.Reset()
	b.WriteString("openapi: 3.1.0\ninfo: {title: t, version: v}\ncomponents:\n  responses:\n    r:\n      description: d\n      headers:\n")
	for i := range 5000 {
		fmt.Fprintf(&b, "        h%d: {schema: {type: string}}\n", i)
	}
	b.WriteString("paths:\n")
	for i := range 5000 {
		fmt.Fprintf(&b, "  /p%d: {get: {responses: {default: {$ref: '#/components/responses/r'}}}}\n", i)
	}
	if _, err := Parse("api.yaml", []byte(b.String())); err == nil || !strings.Contains(err.Error(), "refers to the same parts too often") {
		t.Error(err)
	}
}
