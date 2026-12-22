package repo

import (
	"net/url"
	"os"
	"path/filepath"
	"testing"

	"github.com/Masterminds/squirrel"
	"github.com/jmoiron/sqlx"
	"github.com/nbtca/saturday/model"
	"github.com/stretchr/testify/require"
)

// Run only on the empty, disposable database created by scripts/test-mcp.sh.
func TestIdentityMigration(t *testing.T) {
	dsn := os.Getenv("IDENTITY_TEST_DB")
	if dsn == "" {
		t.Skip("run scripts/test-mcp.sh")
	}
	u, err := url.Parse(dsn)
	require.NoError(t, err)
	require.Equal(t, "127.0.0.1", u.Hostname())
	require.Equal(t, "/saturday_identity_test", u.Path)
	prev, prevSQ := db, sq
	db = sqlx.MustConnect("postgres", dsn)
	sq = squirrel.StatementBuilder.PlaceholderFormat(squirrel.Dollar)
	t.Cleanup(func() { db.Close(); db, sq = prev, prevSQ })
	check := func(query string) {
		t.Helper()
		var ok bool
		require.NoError(t, db.Get(&ok, "SELECT "+query))
		require.True(t, ok, query)
	}
	check("to_regclass('public.member') IS NULL AND to_regclass('public.users') IS NULL")
	migrate := func(pattern string) error {
		t.Helper()
		files, err := filepath.Glob("../migrations/" + pattern)
		require.NoError(t, err)
		require.NotEmpty(t, files)
		for _, name := range files {
			sql, err := os.ReadFile(name)
			require.NoError(t, err)
			if _, err = db.Exec(string(sql)); err != nil {
				return err
			}
		}
		return nil
	}
	require.NoError(t, migrate("00000*.up.sql"))
	require.NoError(t, migrate("00001[01]*.up.sql"))
	db.MustExec(`
	INSERT INTO client(logto_id,gmt_create,gmt_modified) VALUES ('shared',now(),now()),('',now(),now()),('shared',now(),now());
	INSERT INTO member(member_id,logto_id,created_by,gmt_create,gmt_modified) VALUES
	 ('1000000001','shared','1000000001',now(),now()),('1000000002','','1000000001',now(),now());
	INSERT INTO member_role_relation VALUES ('1000000001',2),('1000000002',0);
	INSERT INTO event(client_id,member_id,closed_by,gmt_create,gmt_modified) VALUES (1,'1000000001','1000000002',now(),now()),(2,'','',now(),now());
	INSERT INTO event_log(event_id,member_id,gmt_create) VALUES (1,'',now()),(1,'1000000001',now());
	INSERT INTO event_event_action_relation VALUES (1,1),(2,2);
	INSERT INTO event_photo(event_id,member_id,object_key,gmt_create) VALUES (1,'1000000001','photo',now());
	INSERT INTO repair_invitation VALUES ('a','b','1000000002',now(),'shared','1000000001');`)
	require.Error(t, migrate("000012*.up.sql"))
	db.MustExec("DELETE FROM client WHERE client_id=3")
	up := func() {
		require.NoError(t, migrate("000012*.up.sql"))
		require.NoError(t, migrate("000013*.up.sql"))
	}
	up()
	check("count(*)=3 FROM users")
	check("requester_id=assignee_id AND closer_id=member_uuid('1000000002') FROM event WHERE event_id=1")
	check("assignee_id IS NULL AND closer_id IS NULL FROM event WHERE event_id=2")
	check("actor_client_id=member_uuid('1000000001') FROM event_log WHERE event_log_id=1")
	check("actor_member_id=member_uuid('1000000001') FROM event_log WHERE event_log_id=2")
	check("uploader_id=member_uuid('1000000001') FROM event_photo")
	check("accepted_user_id=member_uuid('1000000001') AND inviter_id=member_uuid('1000000002') FROM repair_invitation")
	require.NoError(t, migrate("000013*.down.sql"))
	require.NoError(t, migrate("000012*.down.sql"))
	check("client_id=1 AND member_id='1000000001' AND closed_by='1000000002' FROM event WHERE event_id=1")
	check("role='member_inactive' AND logto_id='' FROM member_view WHERE member_id='1000000002'")
	up()

	require.NoError(t, migrate("000014*.up.sql"))
	require.NoError(t, migrate("000015*.up.sql"))
	require.NoError(t, migrate("000016*.up.sql"))
	check("NOT EXISTS (SELECT FROM information_schema.columns WHERE table_schema='public' AND table_name IN ('member_profile','member_view') AND column_name='password')")
	db.MustExec("UPDATE member_profile SET alias='Legacy', avatar='/old.png' WHERE student_id='1000000002'")
	db.MustExec("UPDATE member_profile SET alias=NULL, avatar=NULL WHERE student_id='1000000001'")
	require.NoError(t, migrate("000017*.up.sql"))
	check("alias='' AND avatar='' FROM users WHERE logto_id='shared'")
	check("alias='Legacy' AND avatar='/old.png' FROM users WHERE id=member_uuid('1000000002')")
	check("NOT EXISTS (SELECT FROM information_schema.columns WHERE table_schema='public' AND table_name='member_profile' AND column_name IN ('alias','avatar'))")
	db.MustExec("UPDATE users SET alias='Updated', avatar='/new.png' WHERE id=member_uuid('1000000002')")
	require.NoError(t, migrate("000017*.down.sql"))
	check("alias='Updated' AND avatar='/new.png' FROM member_profile WHERE student_id='1000000002'")
	require.NoError(t, migrate("000017*.up.sql"))

	require.NoError(t, migrate("000018*.up.sql"))
	check("to_regclass('public.setting') IS NULL")
	require.NoError(t, migrate("000018*.down.sql"))
	db.MustExec("INSERT INTO public.setting DEFAULT VALUES")
	check("setting='' FROM public.setting")
	require.NoError(t, migrate("000018*.up.sql"))
	check("to_regclass('public.setting') IS NULL")

	db.MustExec("UPDATE member_profile SET profile='Original' WHERE student_id='1000000002'")
	require.NoError(t, migrate("000019*.up.sql"))
	check("bio='Original' FROM users WHERE id=member_uuid('1000000002')")
	db.MustExec("UPDATE users SET bio='Revised' WHERE id=member_uuid('1000000002')")
	require.NoError(t, migrate("000019*.down.sql"))
	check("profile='Revised' FROM member_profile WHERE student_id='1000000002'")
	require.NoError(t, migrate("000019*.up.sql"))

	require.NoError(t, migrate("000020*.up.sql"))
	check("visibility='public' FROM member_view WHERE member_id='1000000001'")
	check("visibility='private' FROM member_view WHERE member_id='1000000002'")
	require.NoError(t, migrate("000020*.down.sql"))
	require.NoError(t, migrate("000020*.up.sql"))
	require.NoError(t, migrate("000021*.up.sql"))
	check("requester_id=assignee_id FROM event_view WHERE number=1")
	require.NoError(t, migrate("000021*.down.sql"))
	require.NoError(t, migrate("000021*.up.sql"))
	_, err = db.Exec(`INSERT INTO repair_subscription
 (id,owner_id,endpoint_hash,verified_at,credentials,name,event_id,member_id,status,position,expires_at,lease,attempts)
 VALUES ('old','owner','endpoint',now(),'secret','repair.assigned',0,'missing','',27,now()+interval '1 day','lease',2)`)
	require.NoError(t, err)
	require.Error(t, migrate("000022*.up.sql"))
	_, err = db.Exec("UPDATE repair_subscription SET member_id='1000000001' WHERE id='old'")
	require.NoError(t, err)
	require.NoError(t, migrate("000022*.up.sql"))
	check("assignee_id=member_uuid('1000000001') AND position=27 AND credentials='secret' AND lease='lease' AND attempts=2 FROM repair_subscription WHERE id='old'")
	require.NoError(t, migrate("000022*.down.sql"))
	check("member_id='1000000001' AND position=27 FROM repair_subscription WHERE id='old'")
	require.NoError(t, migrate("000022*.up.sql"))
	var assignee string
	require.NoError(t, db.Get(&assignee, "SELECT assignee_id FROM repair_subscription WHERE id='old'"))
	renewal := Subscription{ID: "new", OwnerID: "owner", EndpointHash: "endpoint", RepairFilter: RepairFilter{Name: "repair.assigned", AssigneeID: assignee}, Position: 90}
	require.NoError(t, SaveSubscription(t.Context(), &renewal, func(old []byte) ([]byte, error) {
		require.Equal(t, "old", renewal.ID)
		require.Equal(t, "secret", string(old))
		return old, nil
	}))
	check("count(*)=1 FROM repair_subscription")
	check("position=27 AND lease='lease' AND attempts=2 FROM repair_subscription WHERE id='old'")
	require.NoError(t, RemoveSubscription(t.Context(), &renewal))
	check("count(*)=0 FROM repair_subscription")
	require.NoError(t, migrate("000023*.up.sql"))
	check("actor_id=member_uuid('1000000001') AND actor_role='client' FROM event_log WHERE event_log_id=1")
	check("actor_id=member_uuid('1000000001') AND actor_role='member' FROM event_log WHERE event_log_id=2")
	require.NoError(t, migrate("000023*.down.sql"))
	check("actor_member_id=member_uuid('1000000001') FROM event_log WHERE event_log_id=2")
	check("member_id='1000000001' FROM event_photo")
	require.NoError(t, migrate("000023*.up.sql"))
	db.MustExec("UPDATE client_profile SET client_id=42 WHERE client_id=2")
	db.MustExec("CREATE TEMP TABLE client_rollback AS SELECT user_id,client_id FROM client_profile")
	require.NoError(t, migrate("000024*.up.sql"))
	db.MustExec("INSERT INTO client_profile(user_id,gmt_create,gmt_modified) VALUES (account_for('after'),now(),now())")
	require.NoError(t, migrate("000024*.down.sql"))
	check("client_id=43 FROM client_profile WHERE user_id=account_for('after')")
	check("client_id=42 FROM event_view WHERE number=2")
	require.NoError(t, migrate("000024*.up.sql"))
	client := model.Client{LogtoId: "bind"}
	require.NoError(t, CreateClient(&client))
	retry := model.Client{LogtoId: client.LogtoId}
	require.NoError(t, CreateClient(&retry))
	require.Equal(t, client.UserID, retry.UserID)
	// Reconcile the legacy pending membership before retiring bind_member.
	db.MustExec("SELECT bind_member('1000000002','bind')")
	require.NoError(t, migrate("000025*.up.sql"))
	check("inviter_id=account_for('bind') AND accepted_user_id=account_for('shared') FROM repair_invitation")
	require.NoError(t, migrate("000025*.down.sql"))
	check("invited_by='1000000002' AND accepted_member='1000000001' FROM repair_invitation")
	require.NoError(t, migrate("000025*.up.sql"))
	m, err := GetActiveMemberByUserID(client.UserID)
	require.NoError(t, err)
	m.Alias, m.Avatar, m.Bio = "Updated", "/new.png", "Revised"
	require.NoError(t, UpdateMember(m))
	check("closer_id=(SELECT id FROM users WHERE logto_id='bind') FROM event WHERE number=1")
	check("alias='Updated' AND avatar='/new.png' FROM users WHERE logto_id='bind'")
	memberID, clientID, err := FindAccountLinks("bind")
	require.NoError(t, err)
	require.Empty(t, memberID)
	require.Equal(t, client.UserID, clientID)
	m.Bio = "New biography"
	m.Visibility = "public"
	m.Role = "member"
	m.Alias, m.Avatar = "Edited", "/edited.png"
	require.NoError(t, UpdateMember(m))
	memberID, clientID, err = FindAccountLinks("bind")
	require.NoError(t, err)
	require.Equal(t, client.UserID, memberID)
	require.Equal(t, client.UserID, clientID)

	var newID string
	require.NoError(t, db.Get(&newID, "SELECT account_for('new')"))
	newMember := model.Member{UserID: newID, StudentID: "1000000003", CreatorID: memberID, Role: "member", LogtoId: "new", Alias: "New", Avatar: "/created.png"}
	require.NoError(t, CreateMember(&newMember))
	check("alias='New' AND avatar='/created.png' FROM users WHERE logto_id='new'")
	check("creator_id=account_for('bind') FROM member_profile WHERE student_id='1000000003'")
	_, err = db.Exec("UPDATE member_profile SET user_id=account_for('replacement') WHERE student_id='1000000003'")
	require.Error(t, err)
	check("user_id=(SELECT id FROM users WHERE logto_id='new') FROM member_profile WHERE student_id='1000000003'")
	// A legacy repair without a status row must not reappear as an open ticket.
	check("status='' FROM event_view WHERE number=2")
	check("status IS NULL FROM event WHERE number=2")
	check("count(*)=0 FROM repair_journal WHERE name='repair.status_changed'")
	event := model.Event{RequesterID: clientID, Model: "Laptop"}
	event.Status = "open"
	created := model.EventLog{Action: "create", ToStatus: "open", Actor: model.Identity{Role: "client", ClientUserID: clientID}}
	require.NoError(t, CreateEvent(&event, &created))
	check("actor_role='client' AND actor_id=(SELECT id FROM users WHERE logto_id='bind') FROM event_log ORDER BY event_log_id DESC LIMIT 1")
	event.Status = "accepted"
	event.AssigneeID = memberID
	log := model.EventLog{EventId: event.EventId, Action: "accept", ActorID: memberID, FromStatus: "open", ToStatus: "accepted", Actor: model.Identity{Role: "member", Id: memberID}}
	require.NoError(t, UpdateEvent(&event, &log))
	got, err := GetEventById(event.EventId)
	require.NoError(t, err)
	require.Equal(t, clientID, got.RequesterID)
	require.Equal(t, memberID, got.AssigneeID)
	require.NotNil(t, got.Member)
	require.Equal(t, "Edited", got.Member.Alias)
	require.Equal(t, "New biography", got.Member.Bio)
	require.Equal(t, "/edited.png", got.Member.Avatar)
	require.Len(t, got.Logs, 2)
	require.Equal(t, clientID, got.Logs[0].ActorID)
	require.Equal(t, memberID, got.Logs[1].ActorID)
	check("actor_role='member' AND actor_id=account_for('bind') FROM event_log ORDER BY event_log_id DESC LIMIT 1")
}
