package router

import (
	"bytes"
	"encoding/json"
	"html/template"
	"net/http"
	"regexp"
	"strings"

	"github.com/danielgtaylor/huma/v2"
	"github.com/go-chi/chi/v5"
)

// Relative spec links also work when a reverse proxy strips the version.
var referencePage = template.Must(template.New("reference").Parse(`<!doctype html>
<html lang="en">
<head>
  <meta charset="utf-8">
  <meta name="viewport" content="width=device-width,initial-scale=1">
  <meta name="referrer" content="same-origin">
  <link rel="icon" href="data:,">
  <title>Saturday API {{.}} reference</title>
  <link rel="stylesheet" href="https://unpkg.com/@stoplight/elements@9.0.0/styles.min.css">
  <script defer src="https://unpkg.com/@stoplight/elements@9.0.0/web-components.min.js"
    integrity="sha256-Tqvw1qE2abI+G6dPQBc5zbeHqfVwGoamETU3/TSpUw4=" crossorigin="anonymous"></script>
  <style>
    body {margin:0; height:100vh; display:flex; flex-direction:column}
    nav {display:flex; gap:1rem; flex-wrap:wrap; align-items:center; padding:1rem; font:14px system-ui; background:#152334; color:white}
    nav a {color:#c6e2ff} nav a[aria-current] {color:white; font-weight:bold}
    elements-api {flex:1; min-height:0; overflow:auto}
  </style>
</head>
<body>
  <nav aria-label="API reference">
    <strong>Saturday API</strong>
    <a href="/v2/docs" {{if eq . "v2"}}aria-current="page"{{end}}>V2 stable</a>
    <a href="/v3/docs" {{if eq . "v3"}}aria-current="page"{{end}}>V3 preview</a>
    <a href="openapi.json">OpenAPI JSON</a>
    <a href="openapi.yaml">YAML</a>
  </nav>
  <elements-api apiDescriptionUrl="openapi.json" router="hash" layout="sidebar" tryItCredentialsPolicy="same-origin"></elements-api>
</body>
</html>`))

func reference(version string) http.HandlerFunc {
	var page bytes.Buffer
	if err := referencePage.Execute(&page, version); err != nil {
		panic(err)
	}
	return func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write(page.Bytes())
	}
}

// Resolve sibling schema files relative to the document, including when
// Traefik rewrites /v2/schemas/... to /schemas/... upstream.
var componentRef = regexp.MustCompile(`"\$ref":"#/components/schemas/([^"]+)"`)

func schemaHandler(api huma.API) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		name := strings.TrimSuffix(chi.URLParam(r, "schema"), ".json")
		schema, ok := api.OpenAPI().Components.Schemas.Map()[name]
		if !ok {
			http.NotFound(w, r)
			return
		}
		data, err := json.Marshal(schema)
		if err != nil {
			http.Error(w, "schema unavailable", http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(componentRef.ReplaceAll(data, []byte(`"$$ref":"${1}.json"`)))
	}
}
