package mcpserver

import (
	"context"
	_ "embed"
	"encoding/json"
	"maps"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

//go:embed i18n.js
var i18nJS string

//go:embed locales/en.json
var english string

//go:embed locales/zh-CN.json
var chinese string

func catalog(data string) map[string]string {
	var messages map[string]string
	if err := json.Unmarshal([]byte(data), &messages); err != nil {
		panic(err)
	}
	return messages
}

var locales = map[string]map[string]string{"en": catalog(english), "zh-CN": catalog(chinese)}

func widgetScript() string {
	// Marshal to escape HTML-sensitive characters inside the inline script.
	data, err := json.Marshal(locales)
	if err != nil {
		panic(err)
	}
	return strings.Replace(i18nJS, "/* locales */", string(data), 1)
}

// Tools are shared across requests. Only localize copies returned to this caller.
func localizeToolList(next mcp.MethodHandler) mcp.MethodHandler {
	return func(ctx context.Context, method string, req mcp.Request) (mcp.Result, error) {
		result, err := next(ctx, method, req)
		list, ok := result.(*mcp.ListToolsResult)
		if err != nil || !ok || list == nil {
			return result, err
		}
		params, ok := req.GetParams().(*mcp.ListToolsParams)
		if !ok || params == nil {
			return result, nil
		}
		tag, _ := params.Meta["openai/locale"].(string)
		lang, _, _ := strings.Cut(tag, "-")
		if !strings.EqualFold(lang, "zh") {
			return result, nil
		}
		for i, tool := range list.Tools {
			if tool.Meta["openai/outputTemplate"] != appURI {
				continue
			}
			localized := *tool
			localized.Meta = maps.Clone(tool.Meta)
			localized.Meta["openai/toolInvocation/invoking"] = locales["zh-CN"]["invoking"]
			localized.Meta["openai/toolInvocation/invoked"] = locales["zh-CN"]["invoked"]
			list.Tools[i] = &localized
		}
		return list, nil
	}
}
