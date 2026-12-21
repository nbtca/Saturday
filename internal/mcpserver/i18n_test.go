package mcpserver

import (
	"context"
	"regexp"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/require"
)

func TestWidgetCatalogs(t *testing.T) {
	params := regexp.MustCompile(`\{\w+\}`)
	for lang, messages := range locales {
		require.Len(t, messages, len(locales["en"]), lang)
		for key, english := range locales["en"] {
			require.NotEmpty(t, messages[key], "%s: %s", lang, key)
			require.ElementsMatch(t, params.FindAllString(english, -1), params.FindAllString(messages[key], -1), "%s: %s", lang, key)
		}
	}
	for _, html := range []string{appHTML, formHTML} {
		require.NotContains(t, html, "/* i18n.js */")
		require.NotContains(t, html, "/* locales */")
		require.Contains(t, html, "zh-CN")
		for _, match := range regexp.MustCompile(`data-(?:i18n|aria|placeholder)="([^"]+)"`).FindAllStringSubmatch(html, -1) {
			require.Contains(t, locales["en"], match[1])
		}
	}
}

func TestToolLocaleIsRequestScoped(t *testing.T) {
	shared := tool("list_events", "")
	handler := localizeToolList(func(context.Context, string, mcp.Request) (mcp.Result, error) {
		return &mcp.ListToolsResult{Tools: []*mcp.Tool{shared}}, nil
	})
	for _, tag := range []string{"zh-Hans", "en-US", "fr"} {
		req := &mcp.ListToolsRequest{Params: &mcp.ListToolsParams{Meta: mcp.Meta{"openai/locale": tag}}}
		result, err := handler(t.Context(), "tools/list", req)
		require.NoError(t, err)
		lang := "en"
		if tag == "zh-Hans" {
			lang = "zh-CN"
		}
		require.Equal(t, locales[lang]["invoking"], result.(*mcp.ListToolsResult).Tools[0].Meta["openai/toolInvocation/invoking"])
	}
}
