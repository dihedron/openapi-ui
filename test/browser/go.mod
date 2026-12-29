module github.com/dihedron/openapi-ui/test/browser

go 1.27.5

replace github.com/dihedron/openapi-ui => ../..

require (
	github.com/chromedp/cdproto v0.162.7
	github.com/chromedp/chromedp v0.25.0
	github.com/dihedron/openapi-ui v0.0.0-00010101000000-000000000000
)

require (
	github.com/go-json-experiment/json v0.0.0-20260213210345-44df1a37e875 // indirect
	go.yaml.in/yaml/v3 v3.0.6 // indirect
)
