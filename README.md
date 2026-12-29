# openapi-ui

A page to read and try an HTTP API, made from its OpenAPI file when you build your program. Three static files, no service, no framework: embed them and serve them from your own router.

```go
//go:generate go tool openapi-ui page generate --output ui openapi.yaml

//go:embed ui
var ui embed.FS
```

The [guide](docs/guide.adoc) takes you through it step by step, in a Go project and in any other. Each release has it as a PDF.

Every operation opens to its parameters, a form, and its answers with their schemas. *Send* calls the API and shows the status, the time, the headers and the body, or the events of a stream as they come, with the same request as a `curl` command.

## Status

Version 0.3.0. Before 1.0 a minor version can change the commands, the package `page` and the page itself.

New in 0.3.0:

- A [guide](docs/guide.adoc), also as a PDF in the release: openapi-ui in a Go project, and for an API in any other language.
- Fixed: an API with one server and no token had an empty box under its description.

Before upgrading: run `go generate` again after the update, because the style sheet is another one. A style sheet of your own in place of `openapi-ui.css` goes on working.

Known limits: `allOf`, `oneOf`, `anyOf`, forms and uploads, OAuth 2.0 and OpenID Connect are not supported yet, and descriptions are shown as plain text, without their markup.

## Install

In a Go project, pin the tool in `go.mod`, so that everybody makes the page with the same version:

```bash
go get -tool github.com/dihedron/openapi-ui/cmd/openapi-ui
```

The [releases](https://github.com/dihedron/openapi-ui/releases) have binaries for Linux, macOS and Windows. Their `checksums.txt` is signed with the key in [packaging/signing-key.asc](packaging/signing-key.asc), whose fingerprint is `FA71 0C42 967D 8FD0 ADBE CF00 4742 B2C5 760F F5D6`:

```bash
gpg --import packaging/signing-key.asc
gpg --verify checksums.txt.asc checksums.txt
sha256sum --check --ignore-missing checksums.txt
```

## Use

| Command | What it does |
| --- | --- |
| `openapi-ui page generate [--output DIR] FILE` | Writes `index.html`, `openapi-ui.js` and `openapi-ui.css` to `DIR` (default: `openapi-ui`). It replaces files that it made, and refuses to replace others |
| `openapi-ui page check [--output DIR] FILE` | Writes nothing, and fails if the files are not what `generate` would write: for CI |
| `openapi-ui version [-v] [-u]` | The version; `-v` shows the build, `-u` asks GitHub for a newer release |

The same file gives the same bytes, so commit the page and review it like code.

A Go test can do what `page check` does, with the package `page`:

```go
files, err := page.Make("openapi.yaml", source) // the three files, by name
```

### Serve it

The page has relative links, so any path that ends with `/` will do:

```go
files, err := fs.Sub(ui, "ui")
if err != nil {
	return err
}
pages := http.StripPrefix("/api-ui/", http.FileServerFS(files))
mux.HandleFunc("GET /api-ui/", func(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Security-Policy", policy)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	pages.ServeHTTP(w, r)
})
```

Send this policy with it. The page needs no more, and `frame-ancestors` keeps other sites from putting it in a frame to have somebody click:

```go
const policy = "default-src 'none'; script-src 'self'; style-src 'self'; connect-src 'self'; " +
	"form-action 'none'; base-uri 'none'; frame-ancestors 'none'; require-trusted-types-for 'script'"
```

Who may see the page is up to your program. To change the colours, serve a style sheet of your own in place of `openapi-ui.css`; they are variables at its top.

### What the page does with a token

It keeps it in its field, and forgets it when you leave the page or load it again. It sends it only to the server that the page came from. It sends no cookies, does not follow redirects, and asks before every request but `GET`, `HEAD` and `OPTIONS`.

## What it reads

One OpenAPI 3.1 file, in YAML or JSON. What is not in this table is an error with its file and line, because a page that leaves something out in silence is wrong documentation. Names that begin with `x-` are left out.

| Part | What is supported |
| --- | --- |
| Paths | `get`, `put`, `post`, `delete`, `patch`, `head` and `options`, with `operationId`, `summary`, `description`, `tags`, `deprecated` and `security`. An operation is shown under its first tag |
| Parameters | In the path, the query and headers, of type string, integer, number or boolean |
| Request body | `application/json` |
| Answers | Any type of content, with headers and examples |
| Schemas | `type`, `properties`, `required`, `additionalProperties`, `items`, `enum`, `const`, `default`, `examples`, `format`, `title`, `description`, `deprecated`, `pattern`, `uniqueItems`, and the limits of numbers, lengths, items and properties |
| `$ref` | Inside the file, also when it comes back to itself; next to it only `description` |
| Security | `http` with `bearer`, and `apiKey` in a header |
| Servers | Paths on the server of the page, such as `/` or `/api` |

Aliases of YAML (`*name`) are refused, and so are files larger than 4 MiB and pages larger than 32 MiB. A file in JSON has to have characters outside the basic plane, such as emoji, as they are and not as a pair of `\u` escapes.

## Develop

`make` checks and builds, `make test` runs the tests, `make browser` tries the page in a headless Chrome, and `make help` lists the rest. The design is in [.specs/openapi-ui.md](.specs/openapi-ui.md), and the rules of the project in [AGENTS.md](AGENTS.md).

## License

[MIT](LICENSE). It puts no condition on the files that the tool makes.
