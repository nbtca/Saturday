package mcpserver

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strconv"
	"time"

	"github.com/modelcontextprotocol/go-sdk/jsonrpc"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/nbtca/saturday/repo"
)

const created = "repair.created"

type eventTypes struct {
	mcp.ResultBase
	ResultType string           `json:"resultType"`
	Events     []map[string]any `json:"events"`
}

func listTypes(context.Context, *mcp.ServerSession, *mcp.ParamsBase) (*eventTypes, error) {
	return &eventTypes{ResultType: "complete", Events: []map[string]any{{
		"name":        created,
		"description": "A new public repair request was created. Use get_event with its eventId.",
		"delivery":    []string{"poll"},
		"inputSchema": map[string]any{"type": "object", "properties": map[string]any{}, "additionalProperties": false},
		"payloadSchema": map[string]any{
			"type":                 "object",
			"properties":           map[string]any{"eventId": map[string]string{"type": "integer"}},
			"required":             []string{"eventId"},
			"additionalProperties": false,
		},
	}}}, nil
}

type pollParams struct {
	mcp.ParamsBase
	Name      string         `json:"name"`
	Arguments map[string]any `json:"arguments"`
	Cursor    *string        `json:"cursor"`
	MaxEvents *int           `json:"maxEvents"`
	MaxAgeMs  *int64         `json:"maxAgeMs"`
}

type occurrence struct {
	ID        string    `json:"eventId"`
	Name      string    `json:"name"`
	Timestamp time.Time `json:"timestamp"`
	Data      eventID   `json:"data"`
}

type pollResult struct {
	mcp.ResultBase
	ResultType string       `json:"resultType"`
	Events     []occurrence `json:"events"`
	Cursor     string       `json:"cursor"`
	Truncated  bool         `json:"truncated"`
	HasMore    bool         `json:"hasMore"`
	NextPollMs int          `json:"nextPollMs"`
}

func poll(ctx context.Context, _ *mcp.ServerSession, p *pollParams) (*pollResult, error) {
	if p == nil || p.Name == "" || len(p.Arguments) > 0 ||
		(p.MaxEvents != nil && *p.MaxEvents <= 0) || (p.MaxAgeMs != nil && *p.MaxAgeMs < 0) {
		return nil, &jsonrpc.Error{Code: jsonrpc.CodeInvalidParams, Message: "invalid event subscription"}
	}
	if p.Name != created {
		return nil, &jsonrpc.Error{Code: -32023, Message: "unknown event"}
	}
	limit := 50
	if p.MaxEvents != nil {
		limit = min(limit, *p.MaxEvents)
	}
	unavailable := &jsonrpc.Error{Code: jsonrpc.CodeInternalError, Message: "repair feed unavailable"}
	head, err := repo.LatestRepairPosition(ctx)
	if err != nil {
		return nil, unavailable
	}
	result := &pollResult{ResultType: "complete", Events: []occurrence{}, Cursor: strconv.FormatInt(head, 10), NextPollMs: 30000}
	if p.Cursor == nil {
		return result, nil
	}
	after, err := strconv.ParseInt(*p.Cursor, 10, 64)
	if err != nil || after < 0 || after > head {
		result.Truncated = true
		return result, nil
	}
	if after == head {
		return result, nil
	}
	// Bound the work of a single request, even when skipping expired entries.
	rows, err := repo.RepairCreations(ctx, after, head, limit+1)
	if err != nil {
		return nil, unavailable
	}
	if len(rows) > limit {
		rows = rows[:limit]
		result.HasMore = true
		result.Cursor = strconv.FormatInt(rows[limit-1].Position, 10)
	}
	now := time.Now().UnixMilli()
	for _, row := range rows {
		if p.MaxAgeMs != nil && now-row.OccurredAt.UnixMilli() > *p.MaxAgeMs {
			result.Truncated = true
			continue
		}
		result.Events = append(result.Events, occurrence{
			ID:        strconv.FormatInt(row.EventID, 10),
			Name:      created,
			Timestamp: row.OccurredAt.UTC(),
			Data:      eventID{ID: row.EventID},
		})
	}
	return result, nil
}

// The Go SDK validates Mcp-Name only for core methods. Keep the original
// request for SDK validation and dispatch after checking the extension header.
func checkPollHeader(w http.ResponseWriter, r *http.Request) bool {
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, mcp.DefaultMaxRequestBodyBytes))
	if err != nil {
		http.Error(w, "unable to read event poll", http.StatusRequestEntityTooLarge)
		return false
	}
	r.Body = io.NopCloser(bytes.NewReader(body))
	var request struct {
		ID     json.RawMessage `json:"id"`
		Params struct {
			Name string `json:"name"`
		} `json:"params"`
	}
	if json.Unmarshal(body, &request) != nil {
		return true // SDK handles malformed requests.
	}
	names := r.Header.Values("Mcp-Name")
	if len(names) == 1 && names[0] == request.Params.Name {
		return true
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusBadRequest)
	json.NewEncoder(w).Encode(map[string]any{"jsonrpc": "2.0", "id": request.ID,
		"error": &jsonrpc.Error{Code: mcp.CodeHeaderMismatch, Message: "Mcp-Name must match the event name"}})
	return false
}
