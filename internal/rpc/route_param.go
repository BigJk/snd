package rpc

import (
	"encoding/base64"
	"net/url"
)

// externPrintBase is the base URL of the extern-print views, which render a template or generator
// and mark the result with #render-done.
const externPrintBase = "http://127.0.0.1:7123/#!/extern-print/"

// routeParam encodes data (UTF-8 JSON) for a parameter of the frontend's hash routes, such as
// #!/extern-print/template/:id/:json/:config.
//
// Standard base64 can't be used there: its alphabet contains "/", and a "/" inside a route parameter
// makes the route stop matching, so the page never renders. Unpadded base64url only uses
// [A-Za-z0-9_-]. The frontend decodes it as UTF-8 (js/core/route-param.ts).
func routeParam(data []byte) string {
	return base64.RawURLEncoding.EncodeToString(data)
}

// externTemplateURL returns the frontend URL that renders a template with an entry and a config.
// The id is path-escaped so that a "/" or "%" in the author or slug can't break the route either.
func externTemplateURL(id string, entryJSON []byte, configJSON []byte) string {
	return externPrintBase + "template/" + url.PathEscape(id) + "/" + routeParam(entryJSON) + "/" + routeParam(configJSON)
}

// externGeneratorURL returns the frontend URL that renders a generator with a config.
func externGeneratorURL(id string, configJSON []byte) string {
	return externPrintBase + "generator/" + url.PathEscape(id) + "/" + routeParam(configJSON)
}
