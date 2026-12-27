// Package v2 freezes the legacy REST wire types independently of persistence and V3.
package v2

import (
	"database/sql"
	"github.com/nbtca/saturday/model"
)

type Event struct {
	ID                string        `json:"id" format:"uuid"`
	Number            int64         `json:"number"`
	EventId           int64         `json:"eventId"` // Legacy alias of Number.
	ClientId          int64         `json:"clientId"`
	GithubIssueId     sql.NullInt64 `json:"githubIssueId"`
	GithubIssueNumber sql.NullInt64 `json:"githubIssueNumber"`
	Model             string        `json:"model"`
	Phone             string        `json:"phone"`
	QQ                string        `json:"qq"`
	ContactPreference string        `json:"contactPreference" `
	Problem           string        `json:"problem"`
	MemberId          string        `json:"memberId"`
	Member            *PublicMember `json:"member"`
	ClosedBy          string        `json:"closedById"`
	ClosedByMember    *PublicMember `json:"closedBy"`
	Status            string        `json:"status"`
	Size              string        `json:"size"`
	Logs              []EventLog    `json:"logs"`
	Photos            []EventPhoto  `json:"photos"`
	GmtCreate         string        `json:"gmtCreate"`
	GmtModified       string        `json:"gmtModified"`
}

type PublicEvent struct {
	ID                string        `json:"id" format:"uuid"`
	Number            int64         `json:"number"`
	EventId           int64         `json:"eventId"` // Legacy alias of Number.
	ClientId          int64         `json:"clientId"`
	Model             string        `json:"model"`
	Problem           string        `json:"problem"`
	Member            *PublicMember `json:"member"`
	ClosedByMember    *PublicMember `json:"closedBy"`
	Status            string        `json:"status"`
	Logs              []EventLog    `json:"logs"`
	Size              string        `json:"size"`
	GithubIssueId     int64         `json:"githubIssueId"`
	GithubIssueNumber int64         `json:"githubIssueNumber"`
	GmtCreate         string        `json:"gmtCreate"`
	GmtModified       string        `json:"gmtModified"`
}

type EventLog struct {
	EventLogId  int64  `json:"logId"`
	Description string `json:"description"`
	MemberId    string `json:"memberId"`
	Action      string `json:"action"`
	GmtCreate   string `json:"gmtCreate"`
}

type EventPhoto struct {
	PhotoId   int64  `json:"photoId"`
	Url       string `json:"url"`
	MemberId  string `json:"memberId"`
	GmtCreate string `json:"gmtCreate"`
}

type PublicMember struct {
	MemberId    string `json:"memberId"`
	Alias       string `json:"alias"`
	Role        string `json:"role"`
	Profile     string `json:"profile"`
	Avatar      string `json:"avatar"`
	CreatedBy   string `json:"createdBy"`
	GmtCreate   string `json:"gmtCreate"`
	GmtModified string `json:"gmtModified"`
}

type Member struct {
	MemberId                string                        `json:"memberId"`
	LogtoId                 string                        `json:"logtoId"`
	Alias                   string                        `json:"alias"`
	Name                    string                        `json:"name" `
	Section                 string                        `json:"section" `
	Role                    string                        `json:"role"`
	Profile                 string                        `json:"profile"`
	Phone                   string                        `json:"phone" `
	QQ                      string                        `json:"qq" `
	Avatar                  string                        `json:"avatar"`
	CreatedBy               string                        `json:"createdBy"`
	GithubId                string                        `json:"githubId"`
	NotificationPreferences model.NotificationPreferences `json:"notificationPreferences"`
	GmtCreate               string                        `json:"gmtCreate"`
	GmtModified             string                        `json:"gmtModified"`
}

type Client struct {
	ClientId    int64  `json:"clientId"`
	OpenId      string `json:"openid"`
	LogtoId     string `json:"logtoId"`
	GmtCreate   string `json:"gmtCreate"`
	GmtModified string `json:"gmtModified"`
}

type CreateMemberRequest struct {
	MemberId string `uri:"MemberId" json:"memberId"`
	LogtoId  string `json:"logtoId"`
	Name     string `json:"name"`
	Section  string `json:"section"`
	Alias    string `json:"alias"`
	Avatar   string `json:"avatar"`
	Profile  string `json:"profile"`
	Phone    string `json:"phone"`
	QQ       string `json:"qq"`
	Role     string `json:"role"`
}

type ActivateMemberRequest struct {
	MemberId string
	Alias    string `json:"alias"`
	Profile  string `json:"profile"`
	Phone    string `json:"phone"`
	QQ       string `json:"qq"`
}

type UpdateMemberBasicRequest struct {
	MemberId string `uri:"MemberId" json:"memberId"`
	Name     string `json:"name"`
	Section  string `json:"section"`
	Role     string `json:"role"`
}

type UpdateMemberRequest struct {
	MemberId string
	Alias    string `json:"alias"`
	Avatar   string `json:"avatar"`
	Profile  string `json:"profile"`
	Phone    string `json:"phone"`
	QQ       string `json:"qq"`
}

type CreateMemberTokenResponse struct {
	Member
	Token string `json:"token"`
}

type ClientTokenResponse struct {
	Token string `json:"token"`
	Client
}
