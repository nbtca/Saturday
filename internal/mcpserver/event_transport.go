package mcpserver

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"

	"github.com/modelcontextprotocol/go-sdk/jsonrpc"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// The SDK advertises the beta extension under capabilities.extensions.
// ChatGPT also looks for the draft capabilities.events on both handshakes.
// Only wrap the SDK's single JSON response, preserving IDs and other fields.
type discoveryWriter struct{ http.ResponseWriter }

func (w discoveryWriter) Write(body []byte) (int, error) {
	type fields = map[string]json.RawMessage
	var message, result, caps fields
	if json.Unmarshal(body, &message) != nil || json.Unmarshal(message["result"], &result) != nil || json.Unmarshal(result["capabilities"], &caps) != nil || caps == nil {
		return w.ResponseWriter.Write(body)
	}
	caps["events"] = json.RawMessage(`{}`)
	result["capabilities"], _ = json.Marshal(caps)
	message["result"], _ = json.Marshal(result)
	updated, err := json.Marshal(message)
	if err != nil {
		return 0, err
	}
	_, err = w.ResponseWriter.Write(updated)
	return len(body), err
}
func (w discoveryWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }

// The SDK only validates routing names for core methods. Legacy initialize
// clients may omit routing headers altogether.
func serveEvents(w http.ResponseWriter, r *http.Request, transport http.Handler, webhooks bool) {
	method := r.Header.Get("Mcp-Method")
	if r.Method == "POST" && (method == "events/poll" || method == "events/subscribe" || method == "events/unsubscribe") {
		body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, mcp.DefaultMaxRequestBodyBytes))
		if err != nil {
			http.Error(w, "unable to read event request", http.StatusRequestEntityTooLarge)
			return
		}
		r.Body = io.NopCloser(bytes.NewReader(body))
		var request struct {
			ID     json.RawMessage `json:"id"`
			Params struct {
				Name string `json:"name"`
			} `json:"params"`
		}
		names := r.Header.Values("Mcp-Name")
		if json.Unmarshal(body, &request) == nil && (len(names) != 1 || names[0] != request.Params.Name) {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusBadRequest)
			json.NewEncoder(w).Encode(map[string]any{"jsonrpc": "2.0", "id": request.ID, "error": &jsonrpc.Error{Code: mcp.CodeHeaderMismatch, Message: "Mcp-Name must match the event name"}})
			return
		}
	}
	if webhooks && r.Method == "POST" && (method == "server/discover" || method == "initialize" || method == "") {
		w = discoveryWriter{w}
	}
	transport.ServeHTTP(w, r)
}
