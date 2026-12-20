package main

import (
	"database/sql"
	"encoding/base64"
	"fmt"
	"io"
	"testing"

	"github.com/golang-jwt/jwt/v4"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/nbtca/saturday/util"
	"github.com/stretchr/testify/require"
)

func testRepairWorkflow(t *testing.T, f *fixture, db *sql.DB) {
	_, err := db.Exec(`SELECT setval(pg_get_serial_sequence('event','number'),max(number)+100) FROM event;
 SELECT setval(pg_get_serial_sequence('event_log','event_log_id'), max(event_log_id)+100) FROM event_log;
 UPDATE user_role SET role_id=CASE WHEN user_id=account_for('alex') THEN 2 ELSE 4 END WHERE user_id IN (account_for('alex'),account_for('kim'))`)
	require.NoError(t, err)
	checkWorkflowDiscovery(t, f)
	token := func(sub, scope string) string { return f.token(t, sub, jwt.MapClaims{"scope": "events:read " + scope}) }
	clientToken := token("new-requester", "events:write")
	workerToken := token("alex", "events:write events:contact")
	reviewerToken := token("kim", "events:admin")
	client, worker, reviewer := f.connect(t, clientToken), f.connect(t, workerToken), f.connect(t, reviewerToken)
	invoke := func(s *mcp.ClientSession, name string, q object) *mcp.CallToolResult {
		t.Helper()
		result, err := s.CallTool(t.Context(), &mcp.CallToolParams{Name: name, Arguments: q})
		require.NoError(t, err, name)
		return result
	}
	call := func(s *mcp.ClientSession, name string, q object) object {
		t.Helper()
		r := invoke(s, name, q)
		require.False(t, r.IsError, "%s: %+v", name, r.Content[0])
		return r.StructuredContent.(object)
	}
	poll := func(token, name string, cursor any) object {
		t.Helper()
		return f.extension(t, token, "events/poll", name, object{"name": name, "cursor": cursor, "arguments": object{}}, 200)["result"].(object)
	}
	feeds := func(tok string) []string {
		list := f.extension(t, tok, "events/list", "", object{}, 200)
		var names []string
		for _, def := range list["result"].(object)["events"].([]any) {
			names = append(names, def.(object)["name"].(string))
		}
		return names
	}
	require.NotContains(t, feeds(clientToken), "repair.request_updated")
	require.Contains(t, feeds(token("alex", "")), "repair.reviewed")
	require.NotContains(t, feeds(token("alex", "events:admin")), "repair.review_ready")
	require.Contains(t, feeds(reviewerToken), "repair.review_ready")
	var n int
	next := func() string { n++; return fmt.Sprintf("ab123456-1234-4567-8901-%012d", n) }
	require.True(t, call(reviewer, "get_my_access", object{})["canReview"].(bool))
	draft := object{"model": "ThinkPad", "problem": "No power"}
	call(client, "prepare_repair_input", draft)
	draft["requestId"] = next()
	draft["phone"] = "13700000000"
	made := call(client, "create_repair", draft)
	require.NotContains(t, fmt.Sprint(made), "13700000000")
	require.Contains(t, feeds(clientToken), "repair.request_updated")
	require.Contains(t, made["availableActions"], "cancel_repair")
	id := made["event"].(object)["eventId"]
	require.Equal(t, true, call(client, "create_repair", draft)["replayed"])
	draft["problem"] = "different"
	require.True(t, invoke(client, "create_repair", draft).IsError)
	query := object{"eventId": id}
	change := func(v any) object { return object{"eventId": id, "expectedVersion": v, "requestId": next()} }
	require.Len(t, call(client, "list_my_events", object{"view": "requested", "query": "thinkPAD"})["events"], 1)
	require.Len(t, call(client, "list_events", object{"query": "%"})["events"], 0)
	require.True(t, invoke(worker, "cancel_repair", change(made["version"])).IsError)
	start := poll(clientToken, "repair.request_updated", nil)["cursor"]
	readerToken := token("alex", "")
	assigned := poll(readerToken, "repair.assignment_changed", nil)["cursor"]
	ready := poll(reviewerToken, "repair.review_ready", nil)["cursor"]
	decision := poll(workerToken, "repair.reviewed", nil)["cursor"]
	contactForm := call(client, "prepare_repair_input", query)
	contactEdit := change(contactForm["version"])
	contactEdit["phone"] = "13800000000"
	contactEdit["qq"] = "10012345"
	contactEdit["contactPreference"] = "qq"
	saved := call(client, "update_repair_contact", contactEdit)
	require.NotContains(t, fmt.Sprint(saved), "10012345")
	edit := change(saved["version"])
	edit["problem"] = "Loose jack"
	updated := call(client, "update_repair", edit)
	accepted := call(worker, "accept_repair", change(updated["version"]))
	require.Len(t, poll(readerToken, "repair.assignment_changed", assigned)["events"], 1)
	require.Len(t, poll(clientToken, "repair.request_updated", start)["events"], 1)
	require.Len(t, poll(token("bob", "events:write"), "repair.request_updated", start)["events"], 0)
	contactOnly := f.connect(t, token("alex", "events:contact"))
	contact := invoke(contactOnly, "get_repair_contact", query)
	require.Equal(t, "10012345", contact.Meta["contact"])
	require.NotContains(t, fmt.Sprint(contact.StructuredContent), "10012345")
	oldStore := util.Photos
	util.Photos = testPhotoStore{}
	t.Cleanup(func() { util.Photos = oldStore })
	upload := change(accepted["version"])
	upload["image"] = base64.StdEncoding.EncodeToString([]byte{255, 216, 255, 1})
	gallery := call(worker, "add_repair_photo", upload)
	require.Len(t, gallery["photoIds"], 1)
	require.Len(t, call(worker, "add_repair_photo", upload)["photoIds"], 1)
	remove := change(gallery["version"])
	remove["photoId"] = gallery["photoIds"].([]any)[0]
	empty := call(worker, "remove_repair_photo", remove)
	require.Empty(t, empty["photoIds"])
	report := change(empty["version"])
	report["content"] = "Replaced jack"
	report["size"] = "m"
	report["mode"] = "submit"
	submitted := call(worker, "submit_repair_report", report)
	report = change(submitted["version"])
	report["content"] = "New report"
	report["mode"] = "revise"
	revised := call(worker, "submit_repair_report", report)
	require.Len(t, poll(reviewerToken, "repair.review_ready", ready)["events"], 2)
	stale := invoke(reviewer, "close_repair", change(submitted["version"]))
	require.True(t, stale.IsError)
	require.Equal(t, "stale_review", stale.StructuredContent.(object)["code"])
	require.Len(t, call(reviewer, "get_repair_work", query)["reports"], 2)
	require.Contains(t, call(reviewer, "get_event", query), "history")
	require.False(t, call(reviewer, "manage_repair_photos", query)["editable"].(bool))
	legacyToken := f.token(t, "kim", jwt.MapClaims{"scope": "events:read:all"})
	legacy := f.connect(t, legacyToken)
	require.NotContains(t, feeds(legacyToken), "repair.review_ready")
	require.Contains(t, call(legacy, "get_event", query), "history")
	require.False(t, call(legacy, "get_my_access", object{})["canReview"].(bool))
	f.extension(t, legacyToken, "events/poll", "repair.review_ready", object{"name": "repair.review_ready"}, 400)
	_, err = legacy.CallTool(t.Context(), &mcp.CallToolParams{Name: "close_repair", Arguments: change(revised["version"])})
	require.Error(t, err)
	back := change(revised["version"])
	back["reason"] = "Private battery test"
	returned := call(reviewer, "return_repair", back)
	require.NotContains(t, fmt.Sprint(call(client, "get_event", query)), "Private battery test")
	require.Contains(t, fmt.Sprint(call(worker, "get_repair_work", query)), "Private battery test")
	report = change(returned["version"])
	report["content"] = "Battery passed"
	report["mode"] = "submit"
	final := call(worker, "submit_repair_report", report)
	require.Equal(t, "closed", call(reviewer, "close_repair", change(final["version"]))["event"].(object)["status"])
	require.Len(t, poll(workerToken, "repair.reviewed", decision)["events"], 2)
	require.True(t, invoke(worker, "get_repair_contact", query).IsError)
	draft["requestId"] = next()
	another := call(worker, "create_repair", draft)
	id = another["event"].(object)["eventId"]
	require.Len(t, call(worker, "list_my_events", object{"view": "requested"})["events"], 1)
	claim := call(worker, "accept_repair", change(another["version"]))
	released := call(worker, "release_repair", change(claim["version"]))
	call(worker, "cancel_repair", change(released["version"]))
	// Two active technicians compete for the same open revision.
	draft["requestId"] = next()
	race := call(client, "create_repair", draft)
	id = race["event"].(object)["eventId"]
	otherWorker := f.connect(t, token("kim", "events:write"))
	type outcome struct {
		r   *mcp.CallToolResult
		err error
	}
	results := make(chan outcome, 2)
	for _, session := range []*mcp.ClientSession{worker, otherWorker} {
		args := change(race["version"])
		go func() {
			r, err := session.CallTool(t.Context(), &mcp.CallToolParams{Name: "accept_repair", Arguments: args})
			results <- outcome{r, err}
		}()
	}
	successes := 0
	for range 2 {
		res := <-results
		require.NoError(t, res.err)
		if !res.r.IsError {
			successes++
		}
	}
	require.Equal(t, 1, successes)
	// An elevated scope cannot turn a local technician into an administrator.
	falseAdmin := f.connect(t, token("alex", "events:admin"))
	require.False(t, call(falseAdmin, "get_my_access", object{})["canReview"].(bool))
	_, err = falseAdmin.CallTool(t.Context(), &mcp.CallToolParams{Name: "get_repair_work", Arguments: query})
	require.Error(t, err)
	_, err = db.Exec("UPDATE user_role SET role_id=0 WHERE user_id=account_for('alex')")
	require.NoError(t, err)
	_, err = worker.CallTool(t.Context(), &mcp.CallToolParams{Name: "get_repair_work", Arguments: query})
	require.Error(t, err)
	f.extension(t, workerToken, "events/poll", "repair.reviewed", object{"name": "repair.reviewed", "cursor": decision}, 400)
}

type testPhotoStore struct{}

func (testPhotoStore) Put(string, string, io.Reader) error { return nil }
func (testPhotoStore) Delete(...string) error              { return nil }
func (testPhotoStore) SignURL(string) (string, error)      { return "https://example.org/private", nil }

func checkWorkflowDiscovery(t *testing.T, f *fixture) {
	requester := []string{"prepare_repair_input", "create_repair", "update_repair_contact", "update_repair", "cancel_repair"}
	worker := append(append([]string{}, requester...), "accept_repair", "release_repair", "submit_repair_report", "get_repair_work", "manage_repair_photos", "add_repair_photo", "remove_repair_photo")
	for _, tc := range []struct {
		subject, scope string
		extra          []string
	}{
		{"kim", "events:read:all", nil},
		{"kim", "events:read", nil},
		{"alice", "events:read events:admin events:contact", nil},
		{"alice", "events:read events:write", requester},
		{"alex", "events:read events:write", worker},
		{"alex", "events:read events:admin", nil},
		{"alex", "events:read events:contact", []string{"get_repair_contact"}},
		{"kim", "events:read events:admin", []string{"close_repair", "return_repair", "get_repair_work", "manage_repair_photos"}},
		{"kim", "events:read events:write events:admin events:contact", append(worker, "get_repair_contact", "close_repair", "return_repair")},
	} {
		s := f.connect(t, f.token(t, tc.subject, jwt.MapClaims{"scope": tc.scope}))
		list, err := s.ListTools(t.Context(), nil)
		require.NoError(t, err)
		var names []string
		for _, tool := range list.Tools {
			names = append(names, tool.Name)
			switch tool.Name {
			case "get_profile", "get_my_access", "list_events", "list_my_events", "get_event", "get_repair_contact", "prepare_repair_input", "manage_repair_photos", "get_repair_work":
				require.True(t, tool.Annotations.ReadOnlyHint, tool.Name)
			default:
				require.False(t, tool.Annotations.ReadOnlyHint, tool.Name)
				require.True(t, tool.Annotations.IdempotentHint, tool.Name)
				require.Contains(t, tool.InputSchema.(object)["properties"], "requestId")
			}
			switch tool.Name {
			case "create_repair", "update_repair_contact", "add_repair_photo", "remove_repair_photo":
				require.Equal(t, []any{"app"}, tool.Meta["ui"].(object)["visibility"])
			}
		}
		require.ElementsMatch(t, append([]string{"get_profile", "get_my_access", "list_events", "list_my_events", "get_event"}, tc.extra...), names, tc.scope)
	}
}
