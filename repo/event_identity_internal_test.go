package repo

import (
	"database/sql"
	"fmt"
	"os"
	"testing"

	"github.com/Masterminds/squirrel"
	"github.com/jmoiron/sqlx"
	"github.com/nbtca/saturday/model"
	"github.com/nbtca/saturday/util"
	"github.com/stretchr/testify/require"
)

func TestEventIdentityAndVisibility(t *testing.T) {
	dsn := os.Getenv("TEST_DB_DATASOURCE")
	if dsn == "" {
		t.Skip("requires a migrated disposable PostgreSQL database")
	}
	previousDB, previousBuilder := db, sq
	db = sqlx.MustConnect("postgres", dsn)
	sq = squirrel.StatementBuilder.PlaceholderFormat(squirrel.Dollar)
	defer func() { db.Close(); db, sq = previousDB, previousBuilder }()
	var owner string
	require.NoError(t, db.Get(&owner, "SELECT user_id FROM client_profile LIMIT 1"))
	var admin string
	require.NoError(t, db.Get(&admin, "SELECT user_id FROM member_profile LIMIT 1"))
	e := model.Event{RequesterID: owner, Status: util.Open}
	initial := model.EventLog{Action: "create", ToStatus: util.Open, Actor: model.Identity{Role: "client", ClientUserID: owner}}
	require.NoError(t, CreateEvent(&e, &initial))
	defer func() {
		for _, table := range []string{"event_photo", "event_log", "repair_journal"} {
			db.MustExec("DELETE FROM "+table+" WHERE event_id=$1", e.ID)
		}
		db.MustExec("DELETE FROM event WHERE id=$1", e.ID)
	}()
	require.Regexp(t, uuidPattern, e.ID)
	require.Positive(t, e.Number)
	require.Equal(t, e.Number, e.EventId)
	number := fmt.Sprint(e.Number)
	loaded, err := GetEventByKey(number)
	require.NoError(t, err)
	require.Equal(t, e.ID, loaded.ID)
	require.Len(t, loaded.Logs, 1)

	// A failing log write must roll back the state change and journal row.
	e.Status = util.Accepted
	change := model.EventLog{Actor: model.Identity{Id: admin, Role: "member"}, Action: "invalid", FromStatus: util.Open, ToStatus: util.Accepted}
	require.Error(t, UpdateEvent(&e, &change))
	loaded, err = GetEventByKey(e.ID)
	require.NoError(t, err)
	require.Equal(t, util.Open, loaded.Status)
	change.Action = "accept"
	require.NoError(t, UpdateEvent(&e, &change))
	require.NoError(t, CreateEventPhotos(e.Number, []model.EventPhoto{{ObjectKey: "photo", GmtCreate: e.GmtCreate}}, func(string, int) error { return nil }))
	count, err := CountEvents(EventFilter{Status: []string{util.Accepted}})
	require.NoError(t, err)
	require.NoError(t, SetEventDeleted(e.ID, admin, true))
	require.ErrorIs(t, SetEventDeleted(number, admin, true), sql.ErrNoRows)
	for _, key := range []string{e.ID, number} {
		_, err = GetEventByKey(key)
		require.ErrorIs(t, err, sql.ErrNoRows)
	}
	hidden, err := CountEvents(EventFilter{Status: []string{util.Accepted}})
	require.NoError(t, err)
	require.Equal(t, count-1, hidden)
	photos, err := GetEventPhotos(e.Number)
	require.NoError(t, err)
	require.Empty(t, photos)
	head, err := LatestRepairPosition(t.Context())
	require.NoError(t, err)
	filter := RepairFilter{Name: "repair.status_changed", EventID: e.Number}
	rows, err := RepairOccurrences(t.Context(), filter, 0, head, 10)
	require.NoError(t, err)
	require.Empty(t, rows)
	require.NoError(t, SetEventDeleted(number, admin, false))
	loaded, err = GetEventByKey(e.ID)
	require.NoError(t, err)
	require.Equal(t, util.Accepted, loaded.Status)
	require.Len(t, loaded.Logs, 4)
	require.Equal(t, "delete", loaded.Logs[2].Action)
	require.Equal(t, "restore", loaded.Logs[3].Action)
	rows, err = RepairOccurrences(t.Context(), filter, 0, head, 10)
	require.NoError(t, err)
	require.Len(t, rows, 1)
	photos, err = GetEventPhotos(e.Number)
	require.NoError(t, err)
	require.Len(t, photos, 1)
}
