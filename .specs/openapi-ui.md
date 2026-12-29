# openapi-ui: a page to read and try an API, from its OpenAPI file

Status: **approved** on 2026-12-29, with the four points of section 12.

## 1. Purpose

A Go program that has an HTTP API and an OpenAPI file gets a page on which people read the API and call it. `go generate` makes the page from the file, the program embeds it, and its own router serves it. There is no service to run and no framework to load.

Swagger UI does this in the browser: it loads the file, and builds everything with a large script when the page opens. Here the page is finished when it is built. The script only sends requests and shows the answers.

The first user is `sidera serve` (section 9). Nothing in this project knows about sidera.

Not here: a mock server, clients in other languages, checking answers against the file, editing the file.

## 2. Decisions

| Decision | Choice | Why |
| --- | --- | --- |
| When the page is made | At `go generate`; the files are committed | The page can be reviewed in a diff, and the program has nothing to do at run time |
| HTMX | No | It puts HTML from a server into a page. Here the answers are JSON, and the path, the body and the header with the token need a script anyway |
| Expand and collapse | `<details>` of HTML | No script. It works with the keyboard and screen readers |
| Script | One file, no library, no build step | It can be read in one sitting by whoever has to approve it |
| Content security policy | The page works with `default-src 'none'; script-src 'self'; style-src 'self'; connect-src 'self'; form-action 'none'; base-uri 'none'; frame-ancestors 'none'; require-trusted-types-for 'script'` | No inline script or style, no `eval`, and no HTML made from text |
| What the tool does not know | An error with file and line | A page that leaves something out in silence is wrong documentation |
| Where requests go | Only to the server that the page came from | The token must not go elsewhere, whatever the file says |
| License | MIT, and no condition on the files that it makes | They end up inside programs of others |
| Dependencies | `go.yaml.in/yaml/v3` and `github.com/jessevdk/go-flags` | Those who use it as a tool get them in their `go.mod`. What only tests need is in a module of its own |

## 3. The command

```go
//go:generate go tool openapi-ui page generate --output ui openapi.yaml
```

| Command | What it does |
| --- | --- |
| `openapi-ui page generate [--output DIR] FILE` | Writes `index.html`, `openapi-ui.js` and `openapi-ui.css` to `DIR`, which is `openapi-ui` if not set |
| `openapi-ui page check [--output DIR] FILE` | Writes nothing, and fails if one of the three is not what `generate` would write: for CI |
| `openapi-ui version` | As in the other programs of this family |

- It is pinned with `go get -tool github.com/dihedron/openapi-ui/cmd/openapi-ui`, so that everybody makes the page with the same version.
- `generate` replaces only files that it made, which it knows by their first line. Another file of the same name is an error.
- The same input gives the same bytes: no time and no path in them.
- The page has relative links to its files, so that it works under any path that ends with `/`.

The three files are also there for a Go program to make and compare: a package `page` with one function, `Make(name string, source []byte) (map[string][]byte, error)`. A test of the program can then do what `page check` does.

## 4. What it reads

OpenAPI 3.1 in YAML or JSON, one file.

| Part | In the first version |
| --- | --- |
| Paths | `get`, `put`, `post`, `delete`, `patch`, `head`, `options`; parameters of the path and of the operation |
| Parameters | In the path, the query and headers, of a simple type |
| Request body | `application/json` |
| Answers | Any content type; schemas of JSON are shown |
| Schemas | The words `type`, `properties`, `required`, `additionalProperties`, `items`, `enum`, `const`, `default`, `examples`, `format`, `description`, `title`, `deprecated`, and the limits of numbers, lengths and patterns; `$ref` inside the file, also when it comes back to itself |
| Security | `http` with `bearer`; an API key in a header; none |
| Servers | Relative ones |

Errors, for now: `allOf`, `oneOf`, `anyOf`, `not`, parameters in cookies, forms and uploads, OAuth 2.0 and OpenID Connect, `$ref` to other files, callbacks, webhooks, absolute servers, and OpenAPI 2.0 and 3.0. Names that begin with `x-` are left out.

Descriptions are CommonMark in OpenAPI. The first version shows them as text, with their paragraphs. Markup would bring a library and a way for HTML into the page.

## 5. The page

- At the top the title, the version, the description and a field for the token.
- The operations, in the order of the file, under their first tag if they have one. Each is a `<details>` with the method, the path and the summary; its address ends with `#` and the `operationId`, and opens it.
- Inside: the description, a form with a field for each parameter and for the body, a button *Send*, and the answers with their schemas, each in a `<details>` of its own.
- A field has the type of its parameter: a list for `enum` and `boolean`, a number field with its limits for numbers. A parameter that is not required and is left empty is not sent.
- The field for the body begins with an example: the one in the file, or one made from the schema, with the required properties only.
- Every request but `GET`, `HEAD` and `OPTIONS` asks first, with the method and the full address.

The answer shows the status, the time it took, the headers that a script may read, and the body:

- JSON is indented without being read as numbers, so that a large number stays what it was. Everything else is text.
- Characters that change the direction of text, and control characters, are shown as their code.
- Up to 1 MiB is shown, and the page says when there was more.
- `text/event-stream` is shown as it comes, the last 1,000 events, until it ends or *Stop* is pressed. *Stop* also ends any other request that takes long.
- The same request as a `curl` command, which has `$TOKEN` and never the token.

Colours are variables of CSS, light and dark as the system has it. The program that embeds the page may serve a file of its own in place of `openapi-ui.css`.

Without JavaScript the page is documentation: everything can be read, and *Send* is not there.

## 6. How it is built

| Part | Content |
| --- | --- |
| `cmd/openapi-ui` | The command |
| `internal/openapi` | Reads the file strictly, with the line of each error |
| `page` | Makes the three files, with `html/template` |
| `page/static` | The template, the script and the style sheet, embedded |
| `test/browser` | A module of its own: the page in a headless Chrome, against a server that answers in all the ways of section 5 |

## 7. Threat model

What is worth protecting is the token, and what can be done with it.

| Threat | Mitigation | What remains |
| --- | --- | --- |
| The token stays behind in the browser | A variable of the page only: no storage, no cookie, no address. The field is a password field, and is not saved. Loading the page again forgets it | An extension of the browser can read it |
| It is sent to another server | Same origin only: the tool refuses absolute servers, the script checks the address, and `connect-src 'self'` holds. A redirect is not followed, but shown as an error | |
| An answer brings HTML or a script | Text goes in with `textContent` only, and Trusted Types refuse anything else | |
| The OpenAPI file brings HTML | `html/template` escapes everything, and descriptions stay text | |
| Somebody sends what they did not mean to | Changing requests ask first | Who confirms without reading |
| Another site opens the page to have somebody click | `frame-ancestors 'none'`, which the program that serves the page must send; the documentation has the whole policy. A link never fills in a field and never sends | A program that does not send the policy |
| Somebody learns of an API that is not public | The program decides who gets the page | |
| The generated file is not what the tool makes | `page check` in CI | |
| The file is made to stop the tool | Limits for size and depth; a `$ref` that comes back is shown once | |

## 8. Tests

- Golden files: one OpenAPI file with everything of section 4, and the page made from it.
- Each thing that is refused, with the line in the error.
- A fuzz target for the reader: it gives a page or an error, and the page is well-formed HTML without a script of its own.
- In the browser, with the policy of section 2: open and close with the keyboard; send each kind of parameter; the confirmation; a large number, a large body, hostile text; a stream, and *Stop*; a redirect; that the token is nowhere after loading the page again; a check of accessibility by hand of the list and the forms.
- Coverage of 80% of the statements.

## 9. In sidera

A change in the sidera repository, after the API (its PRs 200, 201 and 202) and the first release of this tool:

- `internal/serve/api` gets the `go:generate` line, the page, and a test that it is up to date.
- `GET /api-ui/` serves it to people who have signed in, with the policy of sidera, and *API* is in the menu.
- The API reads no cookie: to send a request, a person pastes a token of a program, and has the rights of that program. The audit log names the program and the token, and not the person. For trying things out, make a program with the role of viewer.
- The manual and the specification of the API say so.

## 10. Steps

| Step | Content |
| --- | --- |
| 1 | The project: build, CI, `AGENTS.md`, README. The reader with its errors |
| 2 | The page, its script and the tests in the browser |
| 3 | Release 0.1.0 |
| 4 | Its use in sidera |

## 11. Later

`allOf` and `oneOf`; markup in descriptions; forms and uploads; more than one kind of sign-in; a search field, once an API is long enough to need one.

A GitHub Action, in this repository: it takes the program from a release, checks its checksum, and runs `page check` or `page generate`, for projects that are not in Go. On a site such as GitHub Pages the page is documentation only, because it sends requests to nobody but the server that it came from.

## 12. Decided with the approval

1. No HTMX: `<details>` and one small script.
2. MIT, and no condition on the files that it makes.
3. What section 4 does not list is an error, also when that keeps some OpenAPI files out for now.
4. In sidera a token of a program is pasted; the session of a person does not count.
