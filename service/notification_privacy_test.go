package service

import (
	"github.com/nbtca/saturday/model"
	"github.com/stretchr/testify/require"
	"testing"
)

func TestRepairNotificationPrivacy(t *testing.T) {
	const sensitive = "private-5551234"
	e := model.Event{EventId: 19, RequesterID: sensitive, AssigneeID: sensitive, Phone: sensitive, QQ: sensitive, Model: sensitive, Problem: sensitive, Status: "accepted", Member: &model.PublicMember{Alias: sensitive}}
	l := model.EventLog{EventId: 19, Action: "accept", ActorID: sensitive, Description: sensitive, GmtCreate: "now"}
	payload, err := repairNotification(l)
	require.NoError(t, err)
	require.JSONEq(t, `{"event_id":19,"action":"accept","gmt_create":"now"}`, string(payload))
	for _, client := range []bool{false, true} {
		title, body := repairEmail(e, client)
		require.NotContains(t, title+body, sensitive)
		require.Contains(t, title, "#19")
		if client {
			require.Contains(t, body, "ticket-detail?eventId=19")
		} else {
			require.Contains(t, body, "admin?eventid=19")
		}
	}
	issue := RenderEventToMarkdownString(&e)
	require.NotContains(t, issue, sensitive)
	require.Contains(t, issue, "Repair #19")
}
