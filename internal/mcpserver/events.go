package mcpserver

import (
	"context"
	"encoding/json"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/auth"
	"github.com/modelcontextprotocol/go-sdk/jsonrpc"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/nbtca/saturday/repo"
)

const (
	requestUpdated    = "repair.request_updated"
	assignmentChanged = "repair.assignment_changed"
	reviewed          = "repair.reviewed"
	reviewReady       = "repair.review_ready"
	created           = "repair.created"
	assigned          = "repair.assigned"
	statusChanged     = "repair.status_changed"
)

var statuses = []string{"open", "accepted", "committed", "closed", "cancelled"}

type eventTypes struct {
	mcp.ResultBase
	ResultType string           `json:"resultType"`
	Events     []map[string]any `json:"events"`
}

func (h *Webhooks) listTypes(ctx context.Context, _ *mcp.ServerSession, _ *mcp.ParamsBase) (*eventTypes, error) {
	delivery := []string{"poll"}
	if h != nil {
		delivery = append(delivery, "webhook")
	}
	out := &eventTypes{ResultType: "complete"}
	info := auth.TokenInfoFromContext(ctx)
	p := grants(info.Scopes)
	var a access
	if p.work || p.review {
		var err error
		a, err = myAccess(ctx)
		if err != nil {
			return nil, feedUnavailable
		}
	}
	for _, d := range []struct {
		name, description, field string
		schema                   any
	}{
		{created, "A public repair request was created. Use get_event with data.eventId.", "", nil},
		{assigned, "A repair was assigned or reassigned. Filter by memberId for a specific assignee.", "memberId", map[string]any{"type": "string", "minLength": 1, "maxLength": 10}},
		{statusChanged, "A repair changed status. Filter by eventId to follow one repair or status for a destination status.", "status", map[string]any{"type": "string", "enum": statuses}},
		{requestUpdated, "Assignment or status changes on requests I filed. Requires a linked requester profile. Defaults to all my requests.", "status", map[string]any{"type": "string", "enum": statuses}},
		{assignmentChanged, "Repairs assigned to or released by me.", "change", map[string]any{"type": "string", "enum": []string{"gained", "lost"}}},
		{reviewed, "Review decisions on my assigned reports.", "outcome", map[string]any{"type": "string", "enum": []string{"returned", "closed"}}},
		{reviewReady, "New or revised reports and evidence awaiting admin review. Read get_repair_work before acting.", "", nil},
	} {
		if !a.canWatch(d.name) {
			continue
		}
		id := map[string]any{"type": "integer", "minimum": 1}
		input := map[string]any{}
		payload := map[string]any{"eventId": id}
		required := []string{"eventId"}
		if d.name == reviewReady {
			input["eventId"] = id
		}
		if d.field != "" {
			input["eventId"] = id
			input[d.field] = d.schema
			payload[d.field] = d.schema
			required = append(required, d.field)
		}
		out.Events = append(out.Events, map[string]any{
			"name": d.name, "description": d.description, "delivery": delivery,
			"inputSchema":   map[string]any{"type": "object", "properties": input, "additionalProperties": false},
			"payloadSchema": map[string]any{"type": "object", "properties": payload, "required": required, "additionalProperties": false},
		})
	}
	return out, nil
}

var invalidSubscription = &jsonrpc.Error{Code: jsonrpc.CodeInvalidParams, Message: "invalid event subscription"}
var feedUnavailable = &jsonrpc.Error{Code: jsonrpc.CodeInternalError, Message: "repair feed unavailable"}

type eventParams struct {
	mcp.ParamsBase
	Name      string                     `json:"name"`
	Arguments map[string]json.RawMessage `json:"arguments"`
	Cursor    *string                    `json:"cursor"`
	MaxAgeMs  *int64                     `json:"maxAgeMs"`
}

func (p eventParams) filter() (repo.RepairFilter, error) {
	f := repo.RepairFilter{Name: p.Name}
	if p.Name == "" || (p.MaxAgeMs != nil && *p.MaxAgeMs < 0) {
		return f, invalidSubscription
	}
	if p.Name != created && p.Name != assigned && p.Name != statusChanged && !privateFeed(p.Name) {
		return f, &jsonrpc.Error{Code: -32023, Message: "unknown event"}
	}
	for key, value := range p.Arguments {
		switch {
		case key == "eventId" && p.Name != created:
			if json.Unmarshal(value, &f.EventID) != nil || f.EventID <= 0 {
				return f, invalidSubscription
			}
		case key == "memberId" && p.Name == assigned:
			if json.Unmarshal(value, &f.MemberID) != nil || f.MemberID == "" || len(f.MemberID) > 10 || strings.TrimSpace(f.MemberID) != f.MemberID || strings.ContainsRune(f.MemberID, 0) {
				return f, invalidSubscription
			}
		case key == "change" && p.Name == assignmentChanged:
			if json.Unmarshal(value, &f.Status) != nil || !slices.Contains([]string{"gained", "lost"}, f.Status) {
				return f, invalidSubscription
			}
		case key == "outcome" && p.Name == reviewed:
			if json.Unmarshal(value, &f.Status) != nil || !slices.Contains([]string{"returned", "closed"}, f.Status) {
				return f, invalidSubscription
			}
		case key == "status" && (p.Name == statusChanged || p.Name == requestUpdated):
			if json.Unmarshal(value, &f.Status) != nil || !slices.Contains(statuses, f.Status) {
				return f, invalidSubscription
			}
		default:
			return f, invalidSubscription
		}
	}
	return f, nil
}

type pollParams struct {
	eventParams
	MaxEvents *int `json:"maxEvents"`
}
type occurrence struct {
	ID        string         `json:"eventId"`
	Name      string         `json:"name"`
	Timestamp time.Time      `json:"timestamp"`
	Data      map[string]any `json:"data"`
	Cursor    string         `json:"cursor,omitempty"`
}

func occurrenceFor(row repo.RepairOccurrence) occurrence {
	e := occurrence{ID: "evt_" + strconv.FormatInt(row.Position, 10), Name: row.Name,
		Timestamp: row.OccurredAt.UTC(), Data: map[string]any{"eventId": row.EventID}}
	switch row.Name {
	case created:
		e.ID = strconv.FormatInt(row.EventID, 10) // Existing polling clients deduplicate by this ID.
	case assigned:
		e.Data["memberId"] = row.MemberID
	case assignmentChanged:
		e.Data["change"] = row.Status
	case reviewed:
		e.Data["outcome"] = row.Status
	case statusChanged, requestUpdated:
		e.Data["status"] = row.Status
	}
	return e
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
	if p == nil || p.MaxEvents != nil && *p.MaxEvents <= 0 {
		return nil, invalidSubscription
	}
	f, err := p.filter()
	if err != nil {
		return nil, err
	}
	if err = bindFeed(ctx, &f); err != nil {
		return nil, err
	}
	limit := 50
	if p.MaxEvents != nil {
		limit = min(limit, *p.MaxEvents)
	}
	head, err := repo.LatestRepairPosition(ctx)
	if err != nil {
		return nil, feedUnavailable
	}
	result := &pollResult{ResultType: "complete", Events: []occurrence{}, Cursor: feedCursor(f, head), NextPollMs: 30000}
	after, truncated := feedStart(f, p.Cursor, head)
	result.Truncated = truncated
	if after == head {
		return result, nil
	}
	rows, err := repo.RepairOccurrences(ctx, f, after, head, limit+1)
	if err != nil {
		return nil, feedUnavailable
	}
	if len(rows) > limit {
		rows = rows[:limit]
		result.HasMore = true
		result.Cursor = feedCursor(f, rows[limit-1].Position)
	}
	now := time.Now().UnixMilli()
	for _, row := range rows {
		if p.MaxAgeMs != nil && now-row.OccurredAt.UnixMilli() > *p.MaxAgeMs {
			result.Truncated = true
			continue
		}
		result.Events = append(result.Events, occurrenceFor(row))
	}
	return result, nil
}

func startPosition(cursor *string, head int64) (int64, bool) {
	if cursor == nil {
		return head, false
	}
	after, err := strconv.ParseInt(*cursor, 10, 64)
	if err != nil || after < 0 || after > head {
		return head, true
	}
	return after, false
}

func privateFeed(name string) bool {
	return name == requestUpdated || name == assignmentChanged || name == reviewed || name == reviewReady
}
func (a access) canWatch(name string) bool {
	switch name {
	case assignmentChanged, reviewed:
		return a.Work
	case reviewReady:
		return a.Review
	default:
		return true
	}
}

func bindFeed(ctx context.Context, f *repo.RepairFilter) error {
	if !privateFeed(f.Name) {
		return nil
	}
	a, err := myAccess(ctx)
	if err != nil {
		return feedUnavailable
	}
	if !a.canWatch(f.Name) || f.Name == requestUpdated && a.user.ClientId == 0 {
		return invalidSubscription
	}
	f.Recipient, err = repo.FeedRecipient(ctx, auth.TokenInfoFromContext(ctx).UserID)
	if err != nil || f.Recipient == "" {
		return invalidSubscription
	}
	return nil
}
func cursorPrefix(f repo.RepairFilter) string {
	if f.Recipient == "" {
		return ""
	}
	b, _ := json.Marshal([]any{f.Recipient, f})
	return digest(b) + "."
}
func feedCursor(f repo.RepairFilter, pos int64) string {
	return cursorPrefix(f) + strconv.FormatInt(pos, 10)
}
func feedStart(f repo.RepairFilter, cursor *string, head int64) (int64, bool) {
	if cursor == nil {
		return head, false
	}
	raw, ok := strings.CutPrefix(*cursor, cursorPrefix(f))
	if !ok {
		return head, true
	}
	return startPosition(&raw, head)
}
