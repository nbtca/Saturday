package repo

import (
	"context"
	"database/sql"

	"github.com/nbtca/saturday/model"
	"github.com/nbtca/saturday/util"

	"github.com/Masterminds/squirrel"
	_ "github.com/go-sql-driver/mysql"
	"github.com/jmoiron/sqlx"
)

var memberFields = []string{"member_id", "alias", "name", "section", "role", "profile",
	"phone", "qq", "avatar", "created_by", "gmt_create", "gmt_modified", "user_id", "visibility", "join_year", "deleted_at"}

func getMemberStatement() squirrel.SelectBuilder {
	return sq.Select(memberFields...).Columns("logto_id", "github_id", "notification_preferences").From("member_view")
}

func ExistMember(id string) (bool, error) {
	var count int
	sql, args, _ := sq.Select("count(*) as count").From("member_view").Where(squirrel.Eq{"member_id": id}).ToSql()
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

func GetMemberById(id string) (model.Member, error) {
	statement, args, _ := getMemberStatement().Where(squirrel.Eq{"member_id": id}).Where("deleted_at IS NULL").ToSql()
	member := model.Member{}
	if err := db.Get(&member, statement, args...); err != nil {
		if err == sql.ErrNoRows {
			return model.Member{}, nil
		}
		return model.Member{}, err
	}
	return member, nil
}

func GetMemberIdByLogtoId(logtoId string) (sql.NullString, error) {
	var memberId sql.NullString
	s, args, _ := sq.Select("member_id").From("member_view").Where("deleted_at IS NULL").Where(squirrel.Eq{"logto_id": logtoId}).ToSql()
	err := db.Get(&memberId, s, args...)
	if err != nil {
		return sql.NullString{}, err
	}
	return memberId, nil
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
		if IsUserID(id) {
			stat = stat.Where("user_id=?", id)
		} else {
			stat = stat.Where("member_id=?", id)
		}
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
	sql, args, _ := stat.OrderBy("member_id").Offset(offset).Limit(limit).ToSql()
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
		FROM member_profile p WHERE p.user_id=u.id AND p.student_id=$1`,
		m.MemberId, m.Alias, m.Avatar, m.Profile)
	return err
}

func CreateMember(member *model.Member) error {
	member.GmtCreate = util.GetDate()
	member.GmtModified = util.GetDate()
	sqlMember, argsMember, _ := sq.Insert("member_profile").Columns(
		"student_id", "user_id", "name", "section",
		"phone", "qq", "created_by", "gmt_create", "gmt_modified").Values(
		member.MemberId, squirrel.Expr("account_for(?)", member.LogtoId), member.Name, member.Section,
		member.Phone, member.QQ, member.CreatedBy,
		member.GmtCreate, member.GmtModified).ToSql()
	conn, err := db.Beginx()
	if err != nil {
		return err
	}
	defer conn.Rollback()
	if _, err = conn.Exec(sqlMember, argsMember...); err != nil {
		return err
	}
	if err = seedUserDisplay(context.Background(), conn, *member); err != nil {
		return err
	}
	if err = SetMemberRole(member.MemberId, member.Role, conn); err != nil {
		return err
	}
	return conn.Commit()
}

func UpdateMember(member model.Member) error {
	sql, args, _ := sq.Update("member_profile").
		Set("github_id", member.GithubId).
		Set("visibility", member.Visibility).
		Set("name", member.Name).
		Set("section", member.Section).
		Set("phone", member.Phone).
		Set("qq", member.QQ).
		Set("gmt_modified", util.GetDate()).
		Where(squirrel.Eq{"student_id": member.MemberId}).ToSql()
	conn, err := db.Beginx()
	if err != nil {
		return err
	}
	defer conn.Rollback()
	if _, err = conn.Exec("SELECT bind_member($1, $2)", member.MemberId, member.LogtoId); err != nil {
		return err
	}
	// Binding can move the profile onto an existing client account.
	if _, err = conn.Exec(`UPDATE users u SET alias=$2, avatar=$3, bio=$4
		FROM member_profile p WHERE p.user_id=u.id AND p.student_id=$1`,
		member.MemberId, member.Alias, member.Avatar, member.Profile); err != nil {
		return err
	}
	if _, err = conn.Exec(sql, args...); err != nil {
		return err
	}
	if err = SetMemberRole(member.MemberId, member.Role, conn); err != nil {
		return err
	}
	if err = conn.Commit(); err != nil {
		return err
	}
	return nil
}

// UpdateNotificationPreferences updates the notification preferences for a member
func UpdateNotificationPreferences(memberId string, preferences model.NotificationPreferences) error {
	prefsJSON, err := preferences.Value()
	if err != nil {
		return err
	}

	sql, args, _ := sq.Update("member_profile").
		Set("notification_preferences", prefsJSON).
		Set("gmt_modified", util.GetDate()).
		Where(squirrel.Eq{"student_id": memberId}).ToSql()

	if _, err = db.Exec(sql, args...); err != nil {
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
