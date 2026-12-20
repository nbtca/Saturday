package model

import (
	"bytes"
	"database/sql"
	"fmt"

	md "github.com/nao1215/markdown"
)

type Event struct {
	ID                string        `json:"id" db:"id" format:"uuid"`
	Number            int64         `json:"number" db:"number"`
	EventId           int64         `json:"eventId" db:"-"` // Legacy alias of Number.
	ClientId          int64         `json:"clientId" db:"client_id"`
	GithubIssueId     sql.NullInt64 `json:"githubIssueId" db:"github_issue_id"`
	GithubIssueNumber sql.NullInt64 `json:"githubIssueNumber" db:"github_issue_number"`
	Model             string        `json:"model"`
	Phone             string        `json:"phone"`
	QQ                string        `json:"qq"`
	ContactPreference string        `json:"contactPreference" db:"contact_preference" `
	Problem           string        `json:"problem" db:"problem"`
	MemberId          string        `json:"memberId" db:"member_id"`
	Member            *PublicMember `json:"member" db:"-"`
	ClosedBy          string        `json:"closedById" db:"closed_by"`
	ClosedByMember    *PublicMember `json:"closedBy" db:"-"`
	Status            string        `json:"status"`
	Size              string        `json:"size"`
	Logs              []EventLog    `json:"logs"`
	Photos            []EventPhoto  `json:"photos" db:"-"`
	GmtCreate         string        `json:"gmtCreate" db:"gmt_create"`
	GmtModified       string        `json:"gmtModified" db:"gmt_modified"`
}

func (e Event) ToMarkdown() *md.Markdown {
	buf := new(bytes.Buffer)
	markdown := md.NewMarkdown(buf).H2("Description")
	markdown.PlainText(e.Problem)
	if e.Model != "" {
		markdown.BulletList(fmt.Sprintf("Model: %s", e.Model))
	}
	return markdown
}

type EventLog struct {
	FromStatus  string   `json:"-" db:"from_status"`
	ToStatus    string   `json:"-" db:"to_status"`
	Actor       Identity `json:"-" db:"-"`
	EventLogId  int64    `json:"logId" db:"event_log_id"`
	EventId     int64    `json:"-" db:"-"`
	Description string   `json:"description"`
	MemberId    string   `json:"memberId" db:"member_id"`
	Action      string   `json:"action"`
	GmtCreate   string   `json:"gmtCreate" db:"gmt_create"`
}

type EventPhoto struct {
	PhotoId   int64  `json:"photoId" db:"photo_id"`
	EventId   int64  `json:"-" db:"event_id"`
	ObjectKey string `json:"-" db:"object_key"`
	Url       string `json:"url" db:"-"`
	MemberId  string `json:"memberId" db:"member_id"`
	GmtCreate string `json:"gmtCreate" db:"gmt_create"`
}

type PublicEvent struct {
	ID                string        `json:"id" db:"id" format:"uuid"`
	Number            int64         `json:"number" db:"number"`
	EventId           int64         `json:"eventId" db:"-"` // Legacy alias of Number.
	ClientId          int64         `json:"clientId" db:"client_id"`
	Model             string        `json:"model"`
	Problem           string        `json:"problem" db:"event_description"`
	MemberId          string        `json:"-" db:"member_id"`
	Member            *PublicMember `json:"member"`
	ClosedBy          string        `json:"-" db:"closed_by"`
	ClosedByMember    *PublicMember `json:"closedBy"`
	Status            string        `json:"status"`
	Logs              []EventLog    `json:"logs"`
	Size              string        `json:"size"`
	GithubIssueId     int64         `json:"githubIssueId" db:"github_issue_id"`
	GithubIssueNumber int64         `json:"githubIssueNumber" db:"github_issue_number"`
	GmtCreate         string        `json:"gmtCreate" db:"gmt_create"`
	GmtModified       string        `json:"gmtModified" db:"gmt_modified"`
}

func CreatePublicEvent(e Event) PublicEvent {
	return PublicEvent{
		ID:                e.ID,
		Number:            e.Number,
		EventId:           e.EventId,
		ClientId:          e.ClientId,
		Model:             e.Model,
		Problem:           e.Problem,
		MemberId:          e.MemberId,
		Member:            e.Member,
		ClosedBy:          e.ClosedBy,
		ClosedByMember:    e.ClosedByMember,
		Status:            e.Status,
		Logs:              e.Logs,
		Size:              e.Size,
		GithubIssueId:     e.GithubIssueId.Int64,
		GithubIssueNumber: e.GithubIssueNumber.Int64,
		GmtCreate:         e.GmtCreate,
		GmtModified:       e.GmtModified,
	}
}

type EventActionNotifyRequest struct {
	Subject    string
	Model      string
	Problem    string
	ActorAlias string
	Link       string
	GmtCreate  string
}

type EventActionNotifyResponse struct {
	Success bool
}

type EventExported struct {
	EventId                int64
	MemberId               string
	MemberName             string
	MemberSection          string
	MemberPhone            string
	EventSize              string
	EventDescription       string
	EventGithubIssueNumber int
	EventStatus            string
	ClosedByMemberId       string
	CreatedAt              string
	ClosedAt               string
}

type EventExportedGroupedByMember struct {
	MemberId      string
	MemberName    string
	MemberSection string
	MemberPhone   string
	Hour          float64
}
