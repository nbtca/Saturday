package repo

import (
	"context"
	"database/sql"
	"errors"
)

var ErrActiveAssignments = errors.New("release or complete active assignments before removing membership")

// SetMembershipDeleted leaves client access, history and publication preference intact.
func SetMembershipDeleted(ctx context.Context, userID, actorID string, deleted bool) error {
	tx, err := db.BeginTxx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var removed bool
	if err = tx.GetContext(ctx, &removed, "SELECT deleted_at IS NOT NULL FROM member_profile WHERE user_id=$1 FOR UPDATE", userID); err != nil {
		return err
	}
	if removed == deleted {
		return nil
	}
	if deleted {
		var busy bool
		err = tx.GetContext(ctx, &busy, `SELECT EXISTS(SELECT FROM event WHERE assignee_id=$1 AND status IN ('accepted','committed') AND deleted_at IS NULL)`, userID)
		if err != nil {
			return err
		}
		if busy {
			return ErrActiveAssignments
		}
	}
	result, err := tx.ExecContext(ctx, `UPDATE member_profile SET
 deleted_at=CASE WHEN $3 THEN now() END,deleted_by=CASE WHEN $3 THEN $2::uuid END,gmt_modified=now()
 WHERE user_id=$1 AND user_id<>$2 AND EXISTS (SELECT FROM member_view WHERE user_id=$2 AND deleted_at IS NULL AND role='admin')`, userID, actorID, deleted)
	if err != nil {
		return err
	}
	if n, err := result.RowsAffected(); err != nil {
		return err
	} else if n != 1 {
		return sql.ErrNoRows
	}
	return tx.Commit()
}
