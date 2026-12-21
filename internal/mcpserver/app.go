package mcpserver

import (
	"context"
	_ "embed"
	"encoding/base64"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/nbtca/saturday/plugins"
)

const appURI = "ui://nbtca/repairs-v1.html"

//go:embed widget.css
var widgetCSS string

//go:embed repairs.html
var appTemplate string

var iconURI = "data:image/png;base64," + base64.StdEncoding.EncodeToString(plugins.NBTCAIcon)
var appHTML = widgetHTML(appTemplate)

func widgetHTML(template string) string {
	return strings.NewReplacer(
		"/* widget.css */", widgetCSS,
		"/* i18n.js */", widgetScript(),
		"{{iconURI}}", iconURI,
	).Replace(template)
}

func registerApp(s *mcp.Server, origin string) {
	s.AddReceivingMiddleware(localizeToolList)
	const mime = "text/html;profile=mcp-app"
	meta := mcp.Meta{
		"ui": map[string]any{"domain": origin, "prefersBorder": true,
			"csp": map[string]any{"connectDomains": []string{}, "resourceDomains": []string{}}},
		"openai/widgetDescription": "A searchable list of the returned repair requests with status and assignment.",
	}
	s.AddResource(&mcp.Resource{URI: appURI, Name: "NBTCA repairs", MIMEType: mime, Meta: meta},
		func(context.Context, *mcp.ReadResourceRequest) (*mcp.ReadResourceResult, error) {
			return &mcp.ReadResourceResult{Contents: []*mcp.ResourceContents{{URI: appURI, MIMEType: mime, Meta: meta, Text: appHTML}}}, nil
		})
}
