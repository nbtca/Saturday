package router

import (
	"context"

	"github.com/danielgtaylor/huma/v2"
	"github.com/nbtca/saturday/model"
	"github.com/nbtca/saturday/model/dto"
	"github.com/nbtca/saturday/model/v2"
	"github.com/nbtca/saturday/repo"
	"github.com/nbtca/saturday/service"
	"github.com/nbtca/saturday/util"
)

// Adapt only successful bodies. Authentication, writes, errors and pagination
// are handled by the same operations as V3.
func project[I, A, B any](handler func(context.Context, *I) (*util.CommonResponse[A], error), convert func(context.Context, A) (B, error)) func(context.Context, *I) (*util.CommonResponse[B], error) {
	return func(ctx context.Context, in *I) (*util.CommonResponse[B], error) {
		r, err := handler(ctx, in)
		if err != nil {
			return nil, err
		}
		b, err := convert(ctx, r.Body)
		if err != nil {
			return nil, err
		}
		return &util.CommonResponse[B]{Body: b, Total: r.Total, Offset: r.Offset, Limit: r.Limit, Page: r.Page, TotalPages: r.TotalPages}, nil
	}
}

func projectList[A, B any](convert func(context.Context, A) (B, error)) func(context.Context, []A) ([]B, error) {
	return func(ctx context.Context, items []A) ([]B, error) {
		result := make([]B, len(items))
		for i, item := range items {
			b, err := convert(ctx, item)
			if err != nil {
				return nil, err
			}
			result[i] = b
		}
		return result, nil
	}
}

func legacyMember(_ context.Context, m model.Member) (v2.Member, error) {
	return v2.Member{MemberId: m.StudentID, Alias: m.Alias, Avatar: m.Avatar, Profile: m.Bio, Name: m.Name, Role: m.Role, Phone: m.Phone, QQ: m.QQ, Section: m.Section, NotificationPreferences: m.NotificationPreferences, GmtCreate: m.GmtCreate, GmtModified: m.GmtModified, LogtoId: m.LogtoId, GithubId: m.GithubId, CreatedBy: m.CreatorID}, nil
}

func legacyMemberToken(ctx context.Context, t dto.CreateMemberTokenResponse) (v2.CreateMemberTokenResponse, error) {
	m, err := legacyMember(ctx, t.Member)
	return v2.CreateMemberTokenResponse{Member: m, Token: t.Token}, err
}

func legacyClientToken(ctx context.Context, t dto.ClientTokenResponse) (v2.ClientTokenResponse, error) {
	n, err := repo.LegacyClientID(ctx, t.UserID)
	if err != nil {
		return v2.ClientTokenResponse{}, huma.Error500InternalServerError("client unavailable")
	}
	return v2.ClientTokenResponse{Token: t.Token, Client: v2.Client{ClientId: n, LogtoId: t.LogtoId, OpenId: t.OpenId, GmtCreate: t.GmtCreate, GmtModified: t.GmtModified}}, nil
}

func legacyPublicMember(_ context.Context, m model.PublicMember) (v2.PublicMember, error) {
	return v2.PublicMember{MemberId: m.V2MemberID(), Alias: m.Alias, Avatar: m.Avatar, Profile: m.Bio, Role: m.Role, GmtCreate: m.GmtCreate, GmtModified: m.GmtModified}, nil
}

func legacyDisplay(ctx context.Context, m *model.PublicMember) *v2.PublicMember {
	if m == nil {
		return nil
	}
	d, _ := legacyPublicMember(ctx, *m)
	return &d
}

// Translate only identities already visible on this ticket. Actor and
// uploader IDs are UUIDs internally, even for V2 requests.
type ticketMembers struct {
	assigneeID, assigneeNumber string
	closerID, closerNumber     string
}

func (m ticketMembers) number(id string) string {
	switch {
	case id == "":
		return ""
	case id == m.assigneeID:
		return m.assigneeNumber
	case id == m.closerID:
		return m.closerNumber
	default:
		return ""
	}
}

func legacyLogs(logs []model.EventLog, members ticketMembers) []v2.EventLog {
	result := make([]v2.EventLog, len(logs))
	for i, l := range logs {
		result[i] = v2.EventLog{EventLogId: l.EventLogId, Description: l.Description, Action: l.Action, GmtCreate: l.GmtCreate}
		if l.ActorRole == "member" || l.ActorRole == "admin" {
			result[i].MemberId = members.number(l.ActorID)
		}
	}
	return result
}

func legacyPublicEvent(ctx context.Context, e model.PublicEvent) (v2.PublicEvent, error) {
	return v2.PublicEvent{ID: e.ID, Number: e.Number, EventId: e.EventId, Model: e.Model, Problem: e.Problem, Member: legacyDisplay(ctx, e.Assignee), ClosedByMember: legacyDisplay(ctx, e.ClosedByMember), Status: e.Status, Logs: legacyLogs(e.Logs, ticketMembers{}), Size: e.Size, GithubIssueId: e.GithubIssueId, GithubIssueNumber: e.GithubIssueNumber, GmtCreate: e.GmtCreate, GmtModified: e.GmtModified}, nil
}

func legacyEvent(ctx context.Context, e model.Event) (v2.Event, error) {
	list, err := legacyEvents(ctx, []model.Event{e})
	if err != nil {
		return v2.Event{}, err
	}
	return list[0], nil
}

func legacyEvents(ctx context.Context, events []model.Event) ([]v2.Event, error) {
	viewer, err := repairViewer(ctx)
	if err != nil {
		return nil, err
	}
	var clientID int64
	out := make([]v2.Event, len(events))
	for i, e := range events {
		owner := viewer.ClientUserID != "" && viewer.ClientUserID == e.RequesterID
		if owner && clientID == 0 {
			clientID, err = repo.LegacyClientID(ctx, e.RequesterID)
			if err != nil {
				return nil, huma.Error500InternalServerError("client unavailable")
			}
		}
		out[i] = legacyDetail(ctx, e, viewer, clientID)
	}
	return out, nil
}

func legacyDetail(ctx context.Context, e model.Event, viewer model.Identity, clientID int64) v2.Event {
	out := v2.Event{ID: e.ID, Number: e.Number, EventId: e.EventId, Model: e.Model, Problem: e.Problem, Member: legacyDisplay(ctx, e.Member), ClosedByMember: legacyDisplay(ctx, e.ClosedByMember), Status: e.Status, Size: e.Size, GithubIssueId: e.GithubIssueId, GithubIssueNumber: e.GithubIssueNumber, GmtCreate: e.GmtCreate, GmtModified: e.GmtModified}
	// Native apps compare /member with the ticket to enable technician actions.
	if out.Member != nil {
		out.MemberId = out.Member.MemberId
	} else if viewer.Id != "" && viewer.Id == e.AssigneeID && viewer.Member.UserID == viewer.Id {
		out.MemberId = viewer.Member.StudentID
	}
	if out.ClosedByMember != nil {
		out.ClosedBy = out.ClosedByMember.MemberId
	}
	owner := viewer.ClientUserID != "" && viewer.ClientUserID == e.RequesterID
	if owner {
		out.ClientId = clientID
	}
	if owner || service.CanContactAssignee(e, viewer) {
		out.Phone = e.Phone
		out.QQ = e.QQ
		out.ContactPreference = e.ContactPreference
	}
	members := ticketMembers{assigneeID: e.AssigneeID, assigneeNumber: out.MemberId, closerID: e.CloserID, closerNumber: out.ClosedBy}
	out.Logs = legacyLogs(e.Logs, members)
	out.Photos = make([]v2.EventPhoto, len(e.Photos))
	for i, p := range e.Photos {
		out.Photos[i] = v2.EventPhoto{PhotoId: p.PhotoId, Url: p.Url, GmtCreate: p.GmtCreate}
		out.Photos[i].MemberId = members.number(p.UploaderID)
	}
	return out
}
