package browser

import (
	"context"
	_ "embed"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/chromedp/cdproto/log"
	cdppage "github.com/chromedp/cdproto/page"
	"github.com/chromedp/cdproto/runtime"
	"github.com/chromedp/chromedp"
	"github.com/chromedp/chromedp/kb"

	"github.com/dihedron/openapi-ui/page"
)

//go:embed testdata/api.yaml
var api []byte

// policy is the one that the README asks for.
const policy = "default-src 'none'; script-src 'self'; style-src 'self'; connect-src 'self'; form-action 'none'; base-uri 'none'; frame-ancestors 'none'; require-trusted-types-for 'script'"

// secret is what the tests type as the token.
const secret = "the-word-of-the-day"

// server serves the page under /docs/ and answers in the ways that an API can.
func server(t *testing.T) *httptest.Server {
	t.Helper()
	files, err := page.Make("api.yaml", api)
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /docs/{file...}", func(w http.ResponseWriter, r *http.Request) {
		name := r.PathValue("file")
		if name == "" {
			name = "index.html"
		}
		for end, kind := range map[string]string{".html": "text/html; charset=utf-8", ".js": "text/javascript", ".css": "text/css"} {
			if strings.HasSuffix(name, end) {
				w.Header().Set("Content-Type", kind)
			}
		}
		w.Header().Set("Content-Security-Policy", policy)
		w.Header().Set("X-Content-Type-Options", "nosniff")
		_, _ = w.Write(files[name])
	})
	mux.HandleFunc("POST /echo/{id}", func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		w.Header().Set("Content-Type", "application/json")
		out, _ := json.Marshal(map[string]string{
			"id": r.PathValue("id"), "query": r.URL.RawQuery, "note": r.Header.Get("X-Note"), "auth": r.Header.Get("Authorization"),
			"cookie": r.Header.Get("Cookie"), "type": r.Header.Get("Content-Type"), "accept": r.Header.Get("Accept"), "body": string(body),
		})
		_, _ = fmt.Fprintf(w, `{"number":12345678901234567890.10,"none":[],"got":%s}`, out)
	})
	mux.HandleFunc("GET /large", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, strings.Repeat("x", 2<<20))
	})
	mux.HandleFunc("GET /hostile", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = io.WriteString(w, "<img src=x onerror=\"document.title='taken'\"><script>document.title='taken'</script>\u202eabc\x1b[0m")
	})
	mux.HandleFunc("GET /redirect", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/large", http.StatusFound)
	})
	mux.HandleFunc("GET /cut", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Length", "100")
		_, _ = io.WriteString(w, "short")
	})
	mux.HandleFunc("DELETE /empty", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) })
	mux.HandleFunc("GET /events", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Accept") != "text/event-stream" {
			w.Header().Set("Content-Type", "application/json")
			_, _ = io.WriteString(w, "[1,2]")
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		for i := 1; i <= 1200; i++ {
			_, _ = fmt.Fprintf(w, "id: %d\ndata: <b>%d</b>\n\n", i, i)
		}
		w.(http.Flusher).Flush()
		<-r.Context().Done()
	})
	s := httptest.NewServer(mux)
	t.Cleanup(s.Close)
	return s
}

// open starts Chrome with the page at the address. Whatever Chrome reports as
// an error, such as a breach of the policy, fails the test, unless the test
// expects it.
func open(t *testing.T, address string, expected ...string) context.Context {
	t.Helper()
	options := chromedp.DefaultExecAllocatorOptions[:]
	if os.Getenv("CI") != "" { // the runner's kernel does not give Chrome its sandbox
		options = append(options, chromedp.NoSandbox)
	}
	ctx, end := chromedp.NewExecAllocator(t.Context(), options...)
	t.Cleanup(end)
	ctx, end = chromedp.NewContext(ctx)
	t.Cleanup(end)
	var mu sync.Mutex
	report := func(text string) {
		for _, e := range expected {
			if strings.Contains(text, e) {
				return
			}
		}
		mu.Lock()
		defer mu.Unlock()
		t.Errorf("Chrome reports: %s", text)
	}
	run(t, ctx) // starts Chrome, without the limit of time that follows
	ctx, end = context.WithTimeout(ctx, time.Minute)
	t.Cleanup(end)
	listen(t, ctx, func(event any) {
		switch e := event.(type) {
		case *runtime.EventExceptionThrown:
			report(fmt.Sprintf("%s %+v", e.ExceptionDetails.Text, e.ExceptionDetails.Exception))
		case *log.EventEntryAdded:
			if e.Entry.Level == log.EntryLevelError && !strings.Contains(e.Entry.URL, "favicon.ico") {
				report(e.Entry.Text + " " + e.Entry.URL)
			}
		}
	})
	run(t, ctx, chromedp.Navigate(address), chromedp.WaitVisible(chromedp.CSS("header h1")))
	return ctx
}

func run(t *testing.T, ctx context.Context, actions ...chromedp.Action[chromedp.Void]) {
	t.Helper()
	if err := chromedp.Do(ctx, actions...); err != nil {
		t.Fatal(err)
	}
}

func listen(t *testing.T, ctx context.Context, f func(any)) {
	t.Helper()
	if err := chromedp.Listen(ctx, f); err != nil {
		t.Fatal(err)
	}
}

// value gives what an expression of JavaScript is, as text.
func value(t *testing.T, ctx context.Context, expression string) string {
	t.Helper()
	out, err := chromedp.Run(ctx, chromedp.Evaluate[string]("String("+expression+")"))
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// until waits for an expression to become true.
func until(t *testing.T, ctx context.Context, expression string) {
	t.Helper()
	if _, err := chromedp.Run(ctx, chromedp.Poll[bool](expression, chromedp.WithPollingTimeout(15*time.Second))); err != nil {
		t.Fatalf("%s: %v", expression, err)
	}
}

// result is the text of the answer to an operation.
func result(t *testing.T, ctx context.Context, id string) string {
	t.Helper()
	return value(t, ctx, `document.querySelector("#`+id+` .result").textContent`)
}

// answers says yes or no to the questions of the page, and keeps them.
func answers(t *testing.T, ctx context.Context, yes bool) func() string {
	var mu sync.Mutex
	var asked string
	listen(t, ctx, func(event any) {
		if e, ok := event.(*cdppage.EventJavascriptDialogOpening); ok {
			mu.Lock()
			asked = e.Message
			mu.Unlock()
			go func() {
				_, _ = chromedp.Call(ctx, cdppage.HandleJavaScriptDialog, cdppage.HandleJavaScriptDialogParams{Accept: yes})
			}()
		}
	})
	return func() string {
		mu.Lock()
		defer mu.Unlock()
		return asked
	}
}

// each kind of parameter arrives as it was typed; the question before it has
// the address, the curl command does not have the token, and a large number
// stays what it is
func TestSend(t *testing.T) {
	s := server(t)
	ctx := open(t, s.URL+"/docs/#echo")
	asked := answers(t, ctx, true)
	if v := value(t, ctx, `document.querySelector("#echo").open + " " + document.querySelector("#large").open`); v != "true false" {
		t.Errorf("the address opens its operation only: %s", v)
	}
	if v := value(t, ctx, `document.querySelector("#echo [data-in=body]").value`); v != "{\n  \"name\": \"it's\"\n}" {
		t.Errorf("the body begins with %s", v)
	}
	run(t, ctx,
		chromedp.SendKeys(chromedp.CSS(`[data-variable=TOKEN]`), secret),
		chromedp.SendKeys(chromedp.CSS(`#echo [data-name=id]`), "a/b ?é"),
		chromedp.SendKeys(chromedp.CSS(`#echo [data-name=count]`), "3"),
		chromedp.SetValue(chromedp.CSS(`#echo [data-name=kind]`), "a & b"),
		chromedp.SetValue(chromedp.CSS(`#echo [data-name=sure]`), "false"),
		chromedp.SendKeys(chromedp.CSS(`#echo [data-name=X-Note]`), "hello"+kb.Enter), // Enter sends, as in any form
	)
	until(t, ctx, `/^200 OK, \d+ ms$/.test(document.querySelector("#echo .result .status")?.textContent)`)
	if q := asked(); !strings.HasSuffix(q, "POST "+s.URL+"/echo/a%2Fb%20%3F%C3%A9?count=3&kind=a%20%26%20b&sure=false") {
		t.Errorf("the question: %q", q)
	}
	text := value(t, ctx, `document.querySelector("#echo .result > pre").textContent`)
	if !strings.Contains(text, "\"number\": 12345678901234567890.10,\n  \"none\": [],\n") {
		t.Errorf("the body: %s", text)
	}
	var answer struct{ Got map[string]string }
	if err := json.Unmarshal([]byte(text), &answer); err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]string{
		"id": "a/b ?é", "query": "count=3&kind=a%20%26%20b&sure=false", "note": "hello", "auth": "Bearer " + secret, "cookie": "",
		"type": "application/json", "accept": "application/json", "body": "{\n  \"name\": \"it's\"\n}",
	} {
		if answer.Got[name] != want {
			t.Errorf("%s: %q, want %q", name, answer.Got[name], want)
		}
	}
	curl := value(t, ctx, `document.querySelector("#echo .curl").textContent`)
	if strings.Contains(curl, secret) || !strings.Contains(curl, `-H "Authorization: Bearer $TOKEN"`) || !strings.Contains(curl, `"name": "it'\''s"`) {
		t.Errorf("curl: %s", curl)
	}

	// nowhere but in its field, and not even there after loading again
	if v := value(t, ctx, `document.documentElement.outerHTML.replace(document.querySelector("#echo .result > pre").innerHTML, "").includes("`+secret+`") + " " + localStorage.length + sessionStorage.length + document.cookie + " " + location.href.includes("`+secret+`")`); v != "false 00 false" {
		t.Errorf("the token is in the page: %s", v)
	}
	run(t, ctx, chromedp.Reload(), chromedp.WaitVisible(chromedp.CSS("#echo form")))
	if v := value(t, ctx, `document.querySelector("[data-variable]").value.length`); v != "0" {
		t.Errorf("the token is still there: %s characters", v)
	}
}

// what must not be sent is not
func TestNotSent(t *testing.T) {
	ctx := open(t, server(t).URL+"/docs/#echo")
	asked := answers(t, ctx, false)
	run(t, ctx, chromedp.Click(chromedp.CSS("#echo button[type=submit]")))
	if q := asked(); q != "" || value(t, ctx, `document.querySelector("#echo [data-name=id]").validity.valueMissing`) != "true" {
		t.Errorf("a required parameter is missing, and the page asks %q", q)
	}
	run(t, ctx, chromedp.SendKeys(chromedp.CSS(`#echo [data-name=id]`), ".."), chromedp.Click(chromedp.CSS("#echo button[type=submit]")))
	until(t, ctx, `document.querySelector("#echo .status")?.textContent.includes("to another path")`)
	run(t, ctx, chromedp.SendKeys(chromedp.CSS(`#echo [data-name=id]`), "x"), chromedp.Click(chromedp.CSS("#echo button[type=submit]")))
	if q := asked(); !strings.Contains(q, "/echo/..x") || !strings.Contains(result(t, ctx, "echo"), "to another path") {
		t.Errorf("asked %q, and the answer was no: %s", q, result(t, ctx, "echo"))
	}
}

// answers of all kinds, each as text
func TestAnswers(t *testing.T) {
	ctx := open(t, server(t).URL+"/docs/", "ERR_CONTENT_LENGTH_MISMATCH")
	answers(t, ctx, true)
	for _, c := range []struct{ id, status, want string }{
		{"large", "200 OK, ", "this is its first MiB"},
		{"hostile", "200 OK, ", "<script>document.title='taken'</script>⟨U+202E⟩abc⟨U+001B⟩[0m"},
		{"redirect", "The server sends the request to another address", ""},
		{"cut", "There is no complete answer", ""},
		{"empty", "204 No Content, ", "No content"},
	} {
		run(t, ctx, chromedp.Click(chromedp.CSS("#"+c.id+" > summary")), chromedp.Click(chromedp.CSS("#"+c.id+" button[type=submit]")))
		until(t, ctx, `document.querySelector("#`+c.id+` .stop").hidden && document.querySelector("#`+c.id+` .status") !== null`)
		if text := result(t, ctx, c.id); !strings.HasPrefix(text, c.status) || !strings.Contains(text, c.want) {
			t.Errorf("%s: %.300s", c.id, text)
		}
	}
	if n := value(t, ctx, `document.querySelector("#large .result > pre").textContent.length`); n != "1048576" {
		t.Errorf("%s characters of the large answer", n)
	}
	if v := value(t, ctx, `document.title + document.querySelectorAll(".result img, .result script").length`); v != "Test 10" {
		t.Errorf("the answer got into the page: %s", v)
	}
}

// a stream is there while it comes, with its last events, until Stop
func TestEvents(t *testing.T) {
	ctx := open(t, server(t).URL+"/docs/#events")
	run(t, ctx, chromedp.Click(chromedp.CSS("#events button[type=submit]")))
	until(t, ctx, `document.querySelector("#events .result > pre")?.textContent === "[\n  1,\n  2\n]"`)
	run(t, ctx, chromedp.SetValue(chromedp.CSS("#events [data-in=accept]"), "text/event-stream"), chromedp.Click(chromedp.CSS("#events button[type=submit]")))
	until(t, ctx, `document.querySelector("#events .events")?.childElementCount === 1000`)
	if v := value(t, ctx, `document.querySelector("#events .events").firstElementChild.textContent + "|" + document.querySelector("#events .events").start`); v != "id: 201\ndata: <b>201</b>|201" {
		t.Errorf("the first event is %s", v)
	}
	if text := result(t, ctx, "events"); !strings.HasPrefix(text, "200 OK, events are coming") || !strings.Contains(text, "1200 events, the last 1000 are here") {
		t.Errorf("%.200s", text)
	}
	run(t, ctx, chromedp.Click(chromedp.CSS("#events .stop")))
	until(t, ctx, `document.querySelector("#events .status").textContent.startsWith("Stopped after")`)
	if v := value(t, ctx, `document.querySelector("#events .stop").hidden + " " + document.querySelector("#events .events").childElementCount`); v != "true 1000" {
		t.Errorf("after Stop: %s", v)
	}
}

// the keyboard opens and closes, and the address follows
func TestKeyboard(t *testing.T) {
	ctx := open(t, server(t).URL+"/docs/")
	run(t, ctx, chromedp.Focus(chromedp.CSS("#large > summary")), chromedp.KeyEvent(kb.Enter))
	if v := value(t, ctx, `document.querySelector("#large").open + location.hash`); v != "true#large" {
		t.Errorf("after Enter: %s", v)
	}
	run(t, ctx, chromedp.KeyEvent(kb.Enter))
	if v := value(t, ctx, `document.querySelector("#large").open`); v != "false" {
		t.Errorf("after Enter again: %s", v)
	}
	// every field and every button says what it is
	if v := value(t, ctx, `[...document.querySelectorAll("input:not([type=hidden]), select, textarea")].filter((e) => e.labels.length === 0).length`); v != "0" {
		t.Errorf("%s fields have no label", v)
	}
}

// without JavaScript the page can be read, and nothing can be sent
func TestWithoutScript(t *testing.T) {
	files, err := page.Make("api.yaml", api)
	if err != nil {
		t.Fatal(err)
	}
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Content-Security-Policy", "default-src 'none'")
		_, _ = w.Write(files["index.html"])
	}))
	t.Cleanup(s.Close)
	ctx := open(t, s.URL, "Content Security Policy")
	run(t, ctx, chromedp.Click(chromedp.CSS("#echo > summary")))
	if v := value(t, ctx, `document.querySelector("#echo").open + " " + document.querySelector("#echo button").checkVisibility() + " " + document.querySelector("#echo fieldset").disabled`); v != "true false true" {
		t.Errorf("%s", v)
	}
}
