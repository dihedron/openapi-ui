// Package openapi reads an OpenAPI 3.1 file strictly: what it does not know is
// an error with its line, never something left out in silence
// (.specs/openapi-ui.md §4).
package openapi

// Document is what the page shows of an OpenAPI file.
type Document struct {
	Title, Version, Summary, Description string
	Terms, License, Contact              string // text, never links
	Servers                              []Server
	Schemes                              []*Scheme
	Groups                               []*Group
	Schemas                              []*Schema // those with a name, which others refer to
}

// Server is where the API is: a relative address.
type Server struct{ URL, Description string }

// Scheme is a way to show who asks: a header with a secret.
type Scheme struct {
	Name, Description string
	Header, Prefix    string // as "Authorization" and "Bearer "
	Variable          string // the variable of the shell in the curl command
}

// Group is the operations under one tag; the name is empty for those without.
type Group struct {
	Name, Description string
	Operations        []*Operation
}

// Operation is one method of one path.
type Operation struct {
	ID, Method, Path     string
	Summary, Description string
	Deprecated           bool
	Schemes              []*Scheme // empty: none is needed
	Parameters           []*Parameter
	Body                 *Body
	Responses            []*Response
}

// Parameter is a value in the path, the query or a header; as the header of an
// answer, In is empty.
type Parameter struct {
	Name, In, Description string
	Required, Deprecated  bool
	Schema                *Schema
	Example               string // JSON
}

// Body is what a request sends, as application/json.
type Body struct {
	Description string
	Required    bool
	Schema      *Schema
	Example     string // JSON: that of the file, or one made from the schema
}

// Response is an answer: Status is a number, a class as 4XX, or default.
type Response struct {
	Status, Description string
	Headers             []*Parameter
	Contents            []*Content
}

// Content is one form that an answer can have. Schema may be nil.
type Content struct {
	Type    string
	Schema  *Schema
	Example string // JSON
}

// Schema describes a JSON value. Values and numbers are JSON text, as the file
// has them, so that none loses digits.
type Schema struct {
	Name string  // of a schema that others refer to
	Ref  *Schema // when it is only a reference, perhaps with a description

	Types                      []string // none: any
	Title, Description, Format string
	Deprecated                 bool
	Properties                 []*Property
	Required                   []string
	Additional                 *Schema // nil: nothing is said
	Never                      bool    // the schema false: no value fits
	Items                      *Schema
	Enum, Examples             []string
	Const, Default             string
	Limits                     map[string]string // by the word of the file, as "minimum"
	line                       int
	listed                     bool // it is in Document.Schemas
}

// Property is a member of an object.
type Property struct {
	Name     string
	Required bool
	Schema   *Schema
}

// Target follows references to the schema that says something.
func (s *Schema) Target() *Schema {
	for s != nil && s.Ref != nil {
		s = s.Ref
	}
	return s
}
