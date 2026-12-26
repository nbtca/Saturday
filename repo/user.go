package repo

import (
	"context"
	"database/sql"
	"github.com/nbtca/saturday/model"
)

// UserProfile takes only a verified local user ID or external subject.
func UserProfile(ctx context.Context, id, subject string, changes *model.UserChanges) (model.User, error) {
	var u model.User
	if id == "" {
		if subject == "" {
			return u, sql.ErrNoRows
		}
		if err := db.GetContext(ctx, &id, "SELECT account_for($1)", subject); err != nil {
			return u, err
		}
	}
	if changes == nil {
		err := db.GetContext(ctx, &u, "SELECT id,alias,avatar,bio FROM users WHERE id=$1", id)
		return u, err
	}
	err := db.GetContext(ctx, &u, `UPDATE users SET alias=coalesce($2,alias),avatar=coalesce($3,avatar),bio=coalesce($4,bio)
 WHERE id=$1 AND NOT EXISTS (SELECT FROM member_profile WHERE user_id=$1 AND (
 strpos(coalesce($2,''),trim(student_id))>0 OR strpos(coalesce($3,''),trim(student_id))>0 OR strpos(coalesce($4,''),trim(student_id))>0))
 RETURNING id,alias,avatar,bio`, id, changes.Alias, changes.Avatar, changes.Bio)
	return u, err
}
