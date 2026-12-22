package repo

import (
	"context"
	"errors"
	"os"
	"testing"

	"github.com/jmoiron/sqlx"
)

func TestInvitationResendAndAcceptance(t *testing.T) {
	dsn := os.Getenv("TEST_DB_DATASOURCE")
	if dsn == "" {
		t.Skip("TEST_DB_DATASOURCE is not set")
	}
	prev := db
	db = sqlx.MustConnect("postgres", dsn)
	t.Cleanup(func() { db.Close(); db = prev })
	const email = "invitation-test@example.invalid"
	t.Cleanup(func() { db.MustExec("DELETE FROM repair_invitation WHERE email=$1", email) })
	ctx := context.Background()
	send := func() error { return nil }
	failure := errors.New("temporary failure")
	var admin string
	if err := db.Get(&admin, "SELECT id FROM users WHERE logto_id='shared'"); err != nil {
		t.Fatal(err)
	}
	issue := func(token string, deliver func() error) error {
		return SendInvitation(ctx, email, token, admin, deliver)
	}
	var calls int
	complete := func(actor string) error {
		if actor != admin {
			t.Fatal(actor)
		}
		calls++
		return nil
	}
	accept := func(token string, provision func(string) error) error {
		return AcceptInvitation(ctx, token, email, "shared", "1000000001", provision)
	}
	if err := issue("first", send); err != nil {
		t.Fatal(err)
	}
	if err := issue("failed", func() error { return failure }); !errors.Is(err, failure) {
		t.Fatal(err)
	}
	if err := accept("first", func(string) error { return failure }); !errors.Is(err, failure) {
		t.Fatal(err)
	}
	if err := issue("second", send); err != nil {
		t.Fatal(err)
	}
	for _, invalid := range []string{"first", "failed"} {
		if err := accept(invalid, complete); !errors.Is(err, ErrInvitation) {
			t.Fatal(err)
		}
	}
	for i := 0; i < 2; i++ {
		if err := accept("second", complete); err != nil {
			t.Fatal(err)
		}
	}
	if calls != 1 {
		t.Fatalf("provisioned %d times", calls)
	}
	db.MustExec("UPDATE repair_invitation SET expires_at=now() WHERE email=$1", email)
	if err := accept("second", complete); !errors.Is(err, ErrInvitation) {
		t.Fatal(err)
	}
}
