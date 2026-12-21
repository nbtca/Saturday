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
	MemberId                string                  `json:"memberId" db:"member_id"`
	LogtoId                 string                  `json:"logtoId" db:"logto_id"`
	Alias                   string                  `json:"alias"`
	Name                    string                  `json:"name" `
	Section                 string                  `json:"section" `
	Role                    string                  `json:"role"`
	Profile                 string                  `json:"profile"`
	Phone                   string                  `json:"phone" `
	QQ                      string                  `json:"qq" `
	Avatar                  string                  `json:"avatar"`
	CreatedBy               string                  `json:"createdBy" db:"created_by"`
	GithubId                string                  `json:"githubId" db:"github_id"`
	NotificationPreferences NotificationPreferences `json:"notificationPreferences" db:"notification_preferences"`
	GmtCreate               string                  `json:"gmtCreate" db:"gmt_create"`
	GmtModified             string                  `json:"gmtModified" db:"gmt_modified"`
}

// GetNotificationPreferences returns the notification preferences with defaults if not set
func (m *Member) GetNotificationPreferences() NotificationPreferences {
	// If preferences are all false (zero value), return defaults
	if !m.NotificationPreferences.NewEventCreated &&
		!m.NotificationPreferences.EventAssignedToMe &&
		!m.NotificationPreferences.EventStatusChanged {
		return DefaultNotificationPreferences()
	}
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
	MemberId    sql.NullString `json:"memberId" db:"member_id"`
	Alias       sql.NullString `json:"alias"`
	Name        sql.NullString `json:"name" `
	Section     sql.NullString `json:"section" `
	Role        sql.NullString `json:"role"`
	Profile     sql.NullString `json:"profile"`
	Phone       sql.NullString `json:"phone" `
	QQ          sql.NullString `json:"qq" `
	Avatar      sql.NullString `json:"avatar"`
	GithubId    string         `json:"githubId" db:"github_id"`
	CreatedBy   sql.NullString `json:"createdBy" db:"created_by"`
	GmtCreate   sql.NullString `json:"gmtCreate" db:"gmt_create"`
	GmtModified sql.NullString `json:"gmtModified" db:"gmt_modified"`
}

func (nm NullMember) Member() *Member {
	if !nm.MemberId.Valid {
		return nil
	}
	return &Member{UserID: nm.UserID.String, Visibility: nm.Visibility.String, JoinYear: nm.JoinYear, DeletedAt: nm.DeletedAt,
		MemberId:    nm.MemberId.String,
		Alias:       nm.Alias.String,
		Role:        nm.Role.String,
		Profile:     nm.Profile.String,
		Section:     nm.Section.String,
		Phone:       nm.Phone.String,
		QQ:          nm.QQ.String,
		Avatar:      nm.Avatar.String,
		CreatedBy:   nm.CreatedBy.String,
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

type MemberRoleRelation struct {
	MemberId string `json:"memberId"`
	RoleId   int64  `json:"role_id"`
}
type Role struct {
	RoleId int64  `json:"role_id"`
	Role   string `json:"role"`
}

type PublicMember struct {
	UserID      string `json:"userId"`
	JoinYear    *int   `json:"joinYear,omitempty"`
	Bio         string `json:"bio"`
	MemberId    string `json:"memberId" db:"member_id"`
	Alias       string `json:"alias"`
	Role        string `json:"role"`
	Profile     string `json:"profile"`
	Avatar      string `json:"avatar"`
	CreatedBy   string `json:"createdBy" db:"created_by"`
	GmtCreate   string `json:"gmtCreate" db:"gmt_create"`
	GmtModified string `json:"gmtModified" db:"gmt_modified"`
}

func CreatePublicMember(m Member) PublicMember {
	return PublicMember{UserID: m.UserID, JoinYear: m.JoinYear, Bio: m.Profile,
		MemberId:    m.MemberId,
		Alias:       m.Alias,
		Role:        m.Role,
		Profile:     m.Profile,
		Avatar:      m.Avatar,
		CreatedBy:   m.CreatedBy,
		GmtCreate:   m.GmtCreate,
		GmtModified: m.GmtModified,
	}
}
