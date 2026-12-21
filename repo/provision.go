package repo

import (
	"context"
	"errors"

	"github.com/nbtca/saturday/model"
)

var ErrMemberConflict = errors.New("student number, identity or existing member details conflict")

// Prepare the binding before granting remote access. A failed grant leaves a
// matching pending row which the administrator can safely resume.
func ProvisionMember(ctx context.Context, m model.Member, active bool) error {
	tx, err := db.BeginTxx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	// Serialize the profile check and pending-to-active transition.
	if _, err := tx.ExecContext(ctx, "LOCK TABLE member_profile, user_role IN SHARE ROW EXCLUSIVE MODE"); err != nil {
		return err
	}
	var rows []struct {
		ID      string `db:"member_id"`
		LogtoID string `db:"logto_id"`
		Name    string
		Section string
		Role    string
	}
	err = tx.SelectContext(ctx, &rows, `SELECT member_id, coalesce(logto_id,'') AS logto_id,
		coalesce(name,'') AS name, coalesce(section,'') AS section, CASE WHEN deleted_at IS NULL THEN role ELSE 'deleted' END AS role
		FROM member_view WHERE member_id=$1 OR logto_id=$2`, m.MemberId, m.LogtoId)
	if err != nil {
		return err
	}
	role := "member_inactive"
	if active {
		role = "member"
	}
	if len(rows) == 0 {
		_, err = tx.ExecContext(ctx, `INSERT INTO member_profile (student_id, user_id, name, section,
			created_by, gmt_create, gmt_modified) VALUES ($1,account_for($2),$3,$4,$5,now(),now())`,
			m.MemberId, m.LogtoId, m.Name, m.Section, m.CreatedBy)
		if err != nil {
			return err
		}
		if err := seedUserDisplay(ctx, tx, m); err != nil {
			return err
		}
	} else {
		r := rows[0]
		if len(rows) != 1 || r.ID != m.MemberId || r.LogtoID != m.LogtoId ||
			r.Name != m.Name || r.Section != m.Section || (r.Role != "member" && r.Role != "member_inactive") {
			return ErrMemberConflict
		}
		if r.Role == "member" {
			role = r.Role
		}
	}
	if len(rows) == 0 || rows[0].Role != role {
		if err := SetMemberRole(m.MemberId, role, tx); err != nil {
			return err
		}
	}
	return tx.Commit()
}
