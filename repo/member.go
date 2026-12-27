package repo

import (
	"context"
	"database/sql"
	"errors"
	"strings"

	"github.com/nbtca/saturday/model"
	"github.com/nbtca/saturday/util"

	"github.com/Masterminds/squirrel"
	_ "github.com/go-sql-driver/mysql"
	"github.com/jmoiron/sqlx"
)

var memberFields = []string{"student_id", "alias", "name", "section", "role", "bio",
	"phone", "qq", "avatar", "creator_id", "gmt_create", "gmt_modified", "user_id", "visibility", "join_year", "deleted_at"}

func getMemberStatement() squirrel.SelectBuilder {
	return sq.Select(memberFields...).Columns("logto_id", "github_id", "notification_preferences").From("member_view")
}

func StudentNumberRegistered(id string) (bool, error) {
	var count int
	sql, args, _ := sq.Select("count(*) as count").From("member_view").Where(squirrel.Eq{"student_id": id}).ToSql()
	err := db.Get(&count, sql, args...)
	if err != nil {
		return false, err
	}
	if count == 0 {
		return false, nil
	}
	return true, nil
}

func IsUserID(id string) bool { return uuidPattern.MatchString(id) }

func GetActiveMemberByUserID(id string) (model.Member, error) {
	if !uuidPattern.MatchString(id) {
		return model.Member{}, sql.ErrNoRows
	}
	query, args, err := getMemberStatement().Where("user_id=? AND deleted_at IS NULL", id).ToSql()
	if err != nil {
		return model.Member{}, err
	}
	var member model.Member
	err = db.Get(&member, query, args...)
	return member, err
}

func GetMemberByLogtoId(logtoId string) (model.Member, error) {
	statement, args, _ := getMemberStatement().Where("deleted_at IS NULL").Where(squirrel.Eq{"logto_id": logtoId}).ToSql()
	member := model.Member{}
	if err := db.Get(&member, statement, args...); err != nil {
		if err == sql.ErrNoRows {
			return model.Member{}, nil
		}
		return model.Member{}, err
	}
	return member, nil
}
func GetMemberByGithubId(githubId string) (model.Member, error) {
	statement, args, _ := getMemberStatement().Where("deleted_at IS NULL").Where(squirrel.Eq{"github_id": githubId}).ToSql()
	member := model.Member{}
	if err := db.Get(&member, statement, args...); err != nil {
		if err == sql.ErrNoRows {
			return model.Member{}, nil
		}
		return model.Member{}, err
	}
	return member, nil
}

func GetMembers(offset uint64, limit uint64) ([]model.Member, error) {
	return readMembers(getMemberStatement(), offset, limit, "")
}

// Apply visibility before pagination and alias search, including direct lookups.
func SearchMembers(offset, limit uint64, alias, id string, viewer model.Identity) ([]model.Member, error) {
	stat := directoryStatement(getMemberStatement(), viewer)
	if id != "" {
		if !IsUserID(id) {
			return nil, sql.ErrNoRows
		}
		stat = stat.Where("user_id=?", id)
	}
	return readMembers(stat, offset, limit, alias)
}

func directoryStatement(stat squirrel.SelectBuilder, viewer model.Identity) squirrel.SelectBuilder {
	stat = stat.Where("deleted_at IS NULL AND role IN ('member','admin')")
	switch viewer.Role {
	case "admin":
	case "member":
		stat = stat.Where("(visibility IN ('public','members') OR user_id=?)", viewer.Id)
	default:
		stat = stat.Where("visibility='public'")
	}
	return stat
}

func readMembers(stat squirrel.SelectBuilder, offset, limit uint64, alias string) ([]model.Member, error) {
	if alias != "" {
		stat = stat.Where("strpos(lower(alias),lower(?))>0", alias)
	}
	sql, args, _ := stat.OrderBy("user_id").Offset(offset).Limit(limit).ToSql()
	members := []model.Member{}
	if err := db.Select(&members, sql, args...); err != nil {
		return []model.Member{}, err
	}
	return members, nil
}

// An existing client may already have chosen display values. Only seed empty
// fields when adding membership, in the same transaction as the profile.
func seedUserDisplay(ctx context.Context, tx *sqlx.Tx, m model.Member) error {
	_, err := tx.ExecContext(ctx, `UPDATE users u
		SET alias = coalesce(nullif(u.alias,''), $2),
		    avatar = coalesce(nullif(u.avatar,''), $3),
		    bio = coalesce(nullif(u.bio,''), $4)
		FROM member_profile p WHERE p.user_id=u.id AND p.user_id=$1`,
		m.UserID, m.Alias, m.Avatar, m.Bio)
	return err
}

func CreateMember(member *model.Member) error {
	member.GmtCreate = util.GetDate()
	member.GmtModified = util.GetDate()
	var user any = member.UserID
	if member.UserID == "" {
		user = squirrel.Expr("account_for('')")
	}
	sqlMember, argsMember, _ := sq.Insert("member_profile").Columns(
		"student_id", "user_id", "name", "section",
		"phone", "qq", "creator_id", "gmt_create", "gmt_modified").Values(
		member.StudentID, user, member.Name, member.Section,
		member.Phone, member.QQ, member.CreatorID,
		member.GmtCreate, member.GmtModified).Suffix("RETURNING user_id").ToSql()
	conn, err := db.Beginx()
	if err != nil {
		return err
	}
	defer conn.Rollback()
	if err = conn.QueryRow(sqlMember, argsMember...).Scan(&member.UserID); err != nil {
		return err
	}
	if err = seedUserDisplay(context.Background(), conn, *member); err != nil {
		return err
	}
	if err = SetMemberRole(member.UserID, member.Role, conn); err != nil {
		return err
	}
	return conn.Commit()
}

func UpdateMember(member model.Member) error {
	if member.StudentID != "" && strings.Contains(member.Alias+member.Avatar+member.Bio, member.StudentID) {
		return errors.New("display fields cannot include the student number")
	}
	sql, args, _ := sq.Update("member_profile").
		Set("visibility", member.Visibility).
		Set("join_year", member.JoinYear).Set("name", member.Name).
		Set("section", member.Section).
		Set("phone", member.Phone).
		Set("qq", member.QQ).
		Set("gmt_modified", util.GetDate()).
		Where(squirrel.Eq{"user_id": member.UserID}).Where("deleted_at IS NULL").ToSql()
	conn, err := db.Beginx()
	if err != nil {
		return err
	}
	defer conn.Rollback()
	if err = conn.QueryRow(sql+" RETURNING user_id", args...).Scan(&member.UserID); err != nil {
		return err
	}
	if _, err = conn.Exec(`UPDATE users SET alias=$2,avatar=$3,bio=$4 WHERE id=$1`, member.UserID, member.Alias, member.Avatar, member.Bio); err != nil {
		return err
	}
	if err = SetMemberRole(member.UserID, member.Role, conn); err != nil {
		return err
	}
	if err = conn.Commit(); err != nil {
		return err
	}
	return nil
}

// UpdateNotificationPreferences updates the notification preferences for a member
func UpdateNotificationPreferences(userID string, preferences model.NotificationPreferences) error {
	prefsJSON, err := preferences.Value()
	if err != nil {
		return err
	}

	sql, args, _ := sq.Update("member_profile").
		Set("notification_preferences", prefsJSON).
		Set("gmt_modified", util.GetDate()).
		Where(squirrel.Eq{"user_id": userID}).Where("deleted_at IS NULL").ToSql()

	if err = db.QueryRow(sql+" RETURNING user_id", args...).Scan(&userID); err != nil {
		return err
	}
	return nil
}

// GetMembersWithNotificationEnabled returns all members who have enabled a specific notification type
func GetMembersWithNotificationEnabled(notifType model.NotificationType) ([]model.Member, error) {
	// Query members where the notification_preferences JSONB contains the notification type set to true
	query, args, err := getMemberStatement().
		Where("notification_preferences->? = 'true'::jsonb", string(notifType)).
		Where("deleted_at IS NULL AND role IN ('member', 'admin')").ToSql()
	if err != nil {
		return nil, err
	}
	members := []model.Member{}
	if err := db.Select(&members, query, args...); err != nil {
		return []model.Member{}, err
	}
	return members, nil
}

func UpdateGithubIdentity(userID, githubID string) error {
	_, err := db.Exec("UPDATE member_profile SET github_id=$2 WHERE user_id=$1 AND deleted_at IS NULL", userID, githubID)
	return err
}

// Self-service must never write back an older role, cohort or user profile.
func UpdateOwnMembership(ctx context.Context, userID, visibility string, phone, qq *string) (model.Member, error) {
	err := db.QueryRowContext(ctx, `UPDATE member_profile SET visibility=coalesce(nullif($2,'')::member_visibility,visibility),
 phone=coalesce($3,phone),qq=coalesce($4,qq),gmt_modified=now()
 WHERE user_id=$1 AND deleted_at IS NULL
 AND ($2 NOT IN ('members','public') OR EXISTS (
   SELECT FROM users u WHERE u.id=$1
   AND strpos(u.alias,trim(student_id))=0 AND strpos(u.avatar,trim(student_id))=0 AND strpos(u.bio,trim(student_id))=0
 )) RETURNING user_id`, userID, visibility, phone, qq).Scan(&userID)
	if err != nil {
		return model.Member{}, err
	}
	return GetActiveMemberByUserID(userID)
}
