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
	// Older databases have no unique constraint on nonempty logto_id.
	if _, err := tx.ExecContext(ctx, "LOCK TABLE member, member_role_relation IN SHARE ROW EXCLUSIVE MODE"); err != nil {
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
		coalesce(name,'') AS name, coalesce(section,'') AS section, role
		FROM member_view WHERE member_id=$1 OR logto_id=$2`, m.MemberId, m.LogtoId)
	if err != nil {
		return err
	}
	role := "member_inactive"
	if active {
		role = "member"
	}
	if len(rows) == 0 {
		_, err = tx.ExecContext(ctx, `INSERT INTO member (member_id, logto_id, name, section, alias,
			password, created_by, gmt_create, gmt_modified) VALUES ($1,$2,$3,$4,$5,
			gen_random_uuid()::text,$6,now(),now())`, m.MemberId, m.LogtoId, m.Name, m.Section, m.Alias, m.CreatedBy)
	} else {
		r := rows[0]
		if len(rows) != 1 || r.ID != m.MemberId || (r.LogtoID != "" && r.LogtoID != m.LogtoId) ||
			r.Name != m.Name || r.Section != m.Section || (r.Role != "member" && r.Role != "member_inactive") {
			return ErrMemberConflict
		}
		if r.Role == "member" {
			role = r.Role
		}
		_, err = tx.ExecContext(ctx, `UPDATE member SET logto_id=$2,
			password=coalesce(nullif(password,''),gen_random_uuid()::text), gmt_modified=now()
			WHERE member_id=$1 AND (logto_id IS DISTINCT FROM $2 OR coalesce(password,'')='')`, m.MemberId, m.LogtoId)
	}
	if err != nil {
		return err
	}
	if len(rows) == 0 || rows[0].Role != role {
		if err := SetMemberRole(m.MemberId, role, tx); err != nil {
			return err
		}
	}
	return tx.Commit()
}
