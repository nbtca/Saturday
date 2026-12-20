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
	token := func(sub, scope string) string { return f.token(t, sub, jwt.MapClaims{"scope": "events:read " + scope}) }
	clientToken := token("new-requester", "repairs:request")
	workerToken := token("alex", "repairs:work repairs:photos repairs:contact repairs:request")
	reviewerToken := token("kim", "repairs:review")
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
	var n int
	next := func() string { n++; return fmt.Sprintf("ab123456-1234-4567-8901-%012d", n) }
	require.True(t, call(reviewer, "get_my_access", object{})["canReview"].(bool))
	draft := object{"model": "ThinkPad", "problem": "No power"}
	call(client, "prepare_repair_input", draft)
	draft["requestId"] = next()
	draft["phone"] = "13700000000"
	made := call(client, "create_repair", draft)
	require.NotContains(t, fmt.Sprint(made), "13700000000")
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
	assigned := poll(workerToken, "repair.assignment_changed", nil)["cursor"]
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
	require.Len(t, poll(workerToken, "repair.assignment_changed", assigned)["events"], 1)
	require.Len(t, poll(clientToken, "repair.request_updated", start)["events"], 1)
	require.Len(t, poll(token("bob", "repairs:request"), "repair.request_updated", start)["events"], 0)
	contact := invoke(worker, "get_repair_contact", query)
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
	otherWorker := f.connect(t, token("kim", "repairs:work"))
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
	falseAdmin := f.connect(t, token("alex", "repairs:review"))
	require.False(t, call(falseAdmin, "get_my_access", object{})["canReview"].(bool))
	require.True(t, invoke(falseAdmin, "get_repair_work", query).IsError)
	_, err = db.Exec("UPDATE user_role SET role_id=0 WHERE user_id=account_for('alex')")
	require.NoError(t, err)
	require.True(t, invoke(worker, "get_repair_work", query).IsError)
	f.extension(t, workerToken, "events/poll", "repair.reviewed", object{"name": "repair.reviewed", "cursor": decision}, 400)
}

type testPhotoStore struct{}

func (testPhotoStore) Put(string, string, io.Reader) error { return nil }
func (testPhotoStore) Delete(...string) error              { return nil }
func (testPhotoStore) SignURL(string) (string, error)      { return "https://example.org/private", nil }
