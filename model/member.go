package model

import (
	"database/sql"
	"encoding/json"
	"time"
)

type Member struct {
	UserID                  string                  `json:"userId" db:"user_id"`
	Visibility              string                  `json:"visibility"`
	JoinYear                *int                    `json:"joinYear,omitempty" db:"join_year"`
	DeletedAt               *time.Time              `json:"deletedAt,omitempty" db:"deleted_at"`
	StudentID               string                  `json:"studentId" db:"student_id"`
	LogtoId                 string                  `json:"-" db:"logto_id"`
	Alias                   string                  `json:"alias"`
	Name                    string                  `json:"name" `
	Section                 string                  `json:"section" `
	Role                    string                  `json:"role"`
	Bio                     string                  `json:"bio"`
	Phone                   string                  `json:"phone" `
	QQ                      string                  `json:"qq" `
	Avatar                  string                  `json:"avatar"`
	CreatorID               string                  `json:"-" db:"creator_id"`
	GithubId                string                  `json:"-" db:"github_id"`
	NotificationPreferences NotificationPreferences `json:"notificationPreferences" db:"notification_preferences"`
	GmtCreate               string                  `json:"gmtCreate" db:"gmt_create"`
	GmtModified             string                  `json:"gmtModified" db:"gmt_modified"`
}

// Scan handles missing settings. An explicit all-false preference opts out.
func (m *Member) GetNotificationPreferences() NotificationPreferences {
	return m.NotificationPreferences
}

// Value implements driver.Valuer for NotificationPreferences
func (np NotificationPreferences) Value() ([]byte, error) {
	return json.Marshal(np)
}

// Scan implements sql.Scanner for NotificationPreferences
func (np *NotificationPreferences) Scan(value interface{}) error {
	if value == nil {
		*np = DefaultNotificationPreferences()
		return nil
	}

	bytes, ok := value.([]byte)
	if !ok {
		*np = DefaultNotificationPreferences()
		return nil
	}

	if err := json.Unmarshal(bytes, np); err != nil {
		*np = DefaultNotificationPreferences()
		return err
	}

	return nil
}

type NullMember struct {
	UserID      sql.NullString `db:"user_id"`
	Visibility  sql.NullString
	JoinYear    *int           `db:"join_year"`
	DeletedAt   *time.Time     `db:"deleted_at"`
	StudentID   sql.NullString `json:"studentId" db:"student_id"`
	Alias       sql.NullString `json:"alias"`
	Name        sql.NullString `json:"name" `
	Section     sql.NullString `json:"section" `
	Role        sql.NullString `json:"role"`
	Bio         sql.NullString `json:"bio"`
	Phone       sql.NullString `json:"phone" `
	QQ          sql.NullString `json:"qq" `
	Avatar      sql.NullString `json:"avatar"`
	GithubId    string         `json:"-" db:"github_id"`
	CreatorID   sql.NullString `json:"-" db:"creator_id"`
	GmtCreate   sql.NullString `json:"gmtCreate" db:"gmt_create"`
	GmtModified sql.NullString `json:"gmtModified" db:"gmt_modified"`
}

func (nm NullMember) Member() *Member {
	if !nm.UserID.Valid {
		return nil
	}
	return &Member{UserID: nm.UserID.String, Visibility: nm.Visibility.String, JoinYear: nm.JoinYear, DeletedAt: nm.DeletedAt,
		StudentID:   nm.StudentID.String,
		Alias:       nm.Alias.String,
		Role:        nm.Role.String,
		Bio:         nm.Bio.String,
		Section:     nm.Section.String,
		Phone:       nm.Phone.String,
		QQ:          nm.QQ.String,
		Avatar:      nm.Avatar.String,
		CreatorID:   nm.CreatorID.String,
		GmtCreate:   nm.GmtCreate.String,
		GmtModified: nm.GmtModified.String,
	}
}

func (nm NullMember) PublicMember() *PublicMember {
	m := nm.Member()
	if m == nil || m.DeletedAt != nil || m.Visibility != "public" || (m.Role != "member" && m.Role != "admin") {
		return nil
	}
	public := CreatePublicMember(*m)
	return &public
}

type Role struct {
	RoleId int64  `json:"role_id"`
	Role   string `json:"role"`
}

type PublicMember struct {
	// Keep this private so neither V3 nor MCP can serialize the V2 identifier.
	legacyMemberID string
	GmtCreate      string `json:"-"`
	GmtModified    string `json:"-"`
	UserID         string `json:"userId" format:"uuid"`
	JoinYear       *int   `json:"joinYear,omitempty"`
	Alias          string `json:"alias"`
	Avatar         string `json:"avatar"`
	Bio            string `json:"bio"`
	Role           string `json:"role"`
}

func (m PublicMember) V2MemberID() string { return m.legacyMemberID }

func CreatePublicMember(m Member) PublicMember {
	return PublicMember{legacyMemberID: m.StudentID, GmtCreate: m.GmtCreate, GmtModified: m.GmtModified, UserID: m.UserID, JoinYear: m.JoinYear, Alias: m.Alias, Avatar: m.Avatar, Bio: m.Bio, Role: m.Role}
}
