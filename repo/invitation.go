package repo

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"strings"
)

var ErrInvitation = errors.New("invitation is invalid, expired, or belongs to a different account")

func invitationHash(token string) string {
	digest := sha256.Sum256([]byte(token))
	return hex.EncodeToString(digest[:])
}

// Commit the replacement invitation only if the mail server accepts it.
func SendInvitation(ctx context.Context, email, token, actor string, send func() error) error {
	tx, err := db.BeginTxx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	_, err = tx.ExecContext(ctx, `INSERT INTO repair_invitation(email,token_hash,inviter_id,expires_at)
 VALUES ($1,$2,$3,now()+interval '72 hours') ON CONFLICT(email) DO UPDATE SET
 token_hash=excluded.token_hash, expires_at=excluded.expires_at,
 inviter_id=excluded.inviter_id, accepted_user_id=NULL`, strings.ToLower(email), invitationHash(token), actor)
	if err != nil {
		return err
	}
	if err = send(); err != nil {
		return err
	}
	return tx.Commit()
}

// Serialize acceptance and resends per mailbox. Retrying a completed submission never re-grants a role.
func AcceptInvitation(ctx context.Context, token, email, subject, member string, provision func(string) error) error {
	tx, err := db.BeginTxx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var actor string
	var accepted, matches bool
	err = tx.QueryRowContext(ctx, `SELECT inviter_id,accepted_user_id IS NOT NULL,
 EXISTS(SELECT FROM member_profile p JOIN users u ON u.id=p.user_id
 WHERE p.user_id=i.accepted_user_id AND u.logto_id=$3 AND p.student_id::text=$4)
 FROM repair_invitation i WHERE token_hash=$1 AND email=$2 AND expires_at>now() FOR UPDATE`,
		invitationHash(token), strings.ToLower(email), subject, member).Scan(&actor, &accepted, &matches)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrInvitation
	}
	if err != nil {
		return err
	}
	if accepted {
		if !matches {
			return ErrInvitation
		}
		return nil
	}
	if err = provision(actor); err != nil {
		return err
	}
	err = tx.QueryRowContext(ctx, `UPDATE repair_invitation i SET accepted_user_id=p.user_id
 FROM member_profile p JOIN users u ON u.id=p.user_id
 WHERE p.student_id::text=$2 AND u.logto_id=$1 AND i.token_hash=$3 AND p.deleted_at IS NULL
 RETURNING true`, subject, member, invitationHash(token)).Scan(&accepted)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrInvitation
	}
	if err != nil {
		return err
	}
	return tx.Commit()
}
