package router

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/nbtca/saturday/model"
	"github.com/stretchr/testify/require"
)

func TestV2TicketMemberNumbers(t *testing.T) {
	worker := model.Member{UserID: "10000000-0000-4000-8000-000000000001", StudentID: "0234567890"}
	admin := model.Member{UserID: "10000000-0000-4000-8000-000000000002", StudentID: "0212345678"}
	assigned, closed := model.CreatePublicMember(worker), model.CreatePublicMember(admin)
	e := model.Event{
		AssigneeID: worker.UserID, Member: &assigned,
		CloserID: admin.UserID, ClosedByMember: &closed,
		Logs: []model.EventLog{
			{ActorID: worker.UserID, ActorRole: "member"},
			{ActorID: admin.UserID, ActorRole: "admin"},
			{ActorID: worker.UserID, ActorRole: "client"},
		},
		Photos: []model.EventPhoto{{UploaderID: worker.UserID}},
	}
	got := legacyDetail(context.Background(), e, model.Identity{}, 0)
	require.Equal(t, worker.StudentID, got.MemberId)
	require.Equal(t, worker.StudentID, got.Member.MemberId)
	require.Equal(t, admin.StudentID, got.ClosedBy)
	require.Equal(t, admin.StudentID, got.ClosedByMember.MemberId)
	require.Equal(t, worker.StudentID, got.Logs[0].MemberId)
	require.Equal(t, admin.StudentID, got.Logs[1].MemberId)
	require.Empty(t, got.Logs[2].MemberId)
	require.Equal(t, worker.StudentID, got.Photos[0].MemberId)

	for _, body := range []any{e, model.CreatePublicEvent(e)} {
		data, err := json.Marshal(body)
		require.NoError(t, err)
		require.NotContains(t, string(data), worker.StudentID)
		require.NotContains(t, string(data), admin.StudentID)
	}
}
