package repo

import (
	"context"
	"errors"
	"os"
	"testing"

	"github.com/jmoiron/sqlx"
	"github.com/nbtca/saturday/model"
)

func TestProvisionMemberRetryAndConflict(t *testing.T) {
	dsn := os.Getenv("TEST_DB_DATASOURCE")
	if dsn == "" {
		t.Skip("TEST_DB_DATASOURCE is not set")
	}
	prev := db
	db = sqlx.MustConnect("postgres", dsn)
	t.Cleanup(func() { db.Close(); db = prev })
	m := model.Member{StudentID: "9900000123", LogtoId: "provision-fixture", Name: "Test", Section: "Class", Alias: "Initial"}
	var count int
	if err := db.Get(&count, "SELECT count(*) FROM member_view WHERE student_id IN ($1,$2) OR logto_id=$3", m.StudentID, "9900000124", m.LogtoId); err != nil || count != 0 {
		t.Fatalf("expected unused test IDs: count=%d err=%v", count, err)
	}
	t.Cleanup(func() {
		db.MustExec("DELETE FROM user_role WHERE user_id IN (SELECT id FROM users WHERE logto_id=$1)", m.LogtoId)
		db.MustExec("DELETE FROM member_profile WHERE student_id=$1", m.StudentID)
		db.MustExec("DELETE FROM users WHERE logto_id=$1 AND NOT EXISTS (SELECT FROM client_profile WHERE user_id=users.id)", m.LogtoId)
	})
	db.MustExec("INSERT INTO users(logto_id,avatar) VALUES ($1,'/existing.png')", m.LogtoId)
	ctx := context.Background()
	for _, active := range []bool{false, true, true} {
		if err := ProvisionMember(ctx, m, active); err != nil {
			t.Fatal(err)
		}
		m.Alias = "Retry"
		var role string
		if err := db.Get(&role, "SELECT role FROM member_view WHERE student_id=$1 AND logto_id=$2 AND alias='Initial' AND avatar='/existing.png'", m.StudentID, m.LogtoId); err != nil {
			t.Fatal(err)
		}
		if active && role != "member" || !active && role != "member_inactive" {
			t.Fatalf("unexpected role %s", role)
		}
	}
	other := m
	other.LogtoId = "other-fixture"
	if err := ProvisionMember(ctx, other, true); !errors.Is(err, ErrMemberConflict) {
		t.Fatalf("student number reuse: %v", err)
	}
	other = m
	other.StudentID = "9900000124"
	if err := ProvisionMember(ctx, other, true); !errors.Is(err, ErrMemberConflict) {
		t.Fatalf("Logto ID reuse: %v", err)
	}
}
