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
	_, err = tx.ExecContext(ctx, `INSERT INTO repair_invitation(email,token_hash,invited_by,inviter_id,expires_at)
 VALUES ($1,$2,$3,(SELECT user_id FROM member_profile WHERE student_id::text=$3),now()+interval '72 hours') ON CONFLICT(email) DO UPDATE SET
 token_hash=excluded.token_hash, invited_by=excluded.invited_by, expires_at=excluded.expires_at,
 inviter_id=excluded.inviter_id, accepted_subject=NULL, accepted_member=NULL, accepted_user_id=NULL`, strings.ToLower(email), invitationHash(token), actor)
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
	var actor, acceptedSubject, acceptedMember string
	err = tx.QueryRowContext(ctx, `SELECT invited_by,coalesce(accepted_subject,''),coalesce(accepted_member,'')
 FROM repair_invitation WHERE token_hash=$1 AND email=$2 AND expires_at>now() FOR UPDATE`, invitationHash(token), strings.ToLower(email)).Scan(&actor, &acceptedSubject, &acceptedMember)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrInvitation
	}
	if err != nil {
		return err
	}
	if acceptedSubject != "" {
		if acceptedSubject != subject || acceptedMember != member {
			return ErrInvitation
		}
		return nil
	}
	if err = provision(actor); err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `UPDATE repair_invitation SET accepted_subject=$1,accepted_member=$2,
 accepted_user_id=(SELECT p.user_id FROM member_profile p JOIN users u ON u.id=p.user_id
 WHERE p.student_id::text=$2 AND u.logto_id=$1) WHERE token_hash=$3`, subject, member, invitationHash(token))
	if err != nil {
		return err
	}
	return tx.Commit()
}
