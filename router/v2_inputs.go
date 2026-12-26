package router

import (
	"context"

	"github.com/danielgtaylor/huma/v2"
	"github.com/nbtca/saturday/middleware"
	"github.com/nbtca/saturday/model"
	"github.com/nbtca/saturday/model/dto"
	"github.com/nbtca/saturday/model/v2"
	"github.com/nbtca/saturday/repo"
	"github.com/nbtca/saturday/service"
	"github.com/nbtca/saturday/util"
)

func legacyGetPublicMemberById(ctx context.Context, in *struct {
	MemberId string `path:"MemberId" maxLength:"36"`
}) (*util.CommonResponse[v2.PublicMember], error) {
	id, err := repo.LegacyMemberID(ctx, in.MemberId)
	if err != nil {
		return nil, huma.Error422UnprocessableEntity("member unavailable")
	}
	return project(MemberRouterApp.GetPublicMemberById, legacyPublicMember)(ctx, &struct {
		UserID string `path:"userId" format:"uuid"`
	}{id})
}

func legacyGetPublicEventByPage(ctx context.Context, in *struct {
	dto.PageRequest
	Status   []string `query:"status"`
	Order    string   `query:"order" default:"ASC"`
	MemberId string   `query:"memberId" maxLength:"36"`
}) (*util.CommonResponse[[]v2.PublicEvent], error) {
	q := PublicEventsInput{PageRequest: in.PageRequest, Status: in.Status, Order: in.Order}
	if in.MemberId != "" {
		id, err := repo.LegacyMemberID(ctx, in.MemberId)
		if err != nil {
			return util.MakePaginatedResponse([]v2.PublicEvent{}, 0, in.Offset, in.Limit), nil
		}
		q.AssigneeID = id
	}
	return project(EventRouterApp.GetPublicEventByPage, projectList(legacyPublicEvent))(ctx, &q)
}

func legacyActivate(ctx context.Context, in *struct {
	MemberAuthInput
	Body v2.ActivateMemberRequest
}) (*util.CommonResponse[v2.Member], error) {
	b := in.Body
	return project(MemberRouterApp.Activate, legacyMember)(ctx, &ActivateMemberInput{MemberAuthInput: in.MemberAuthInput, Body: dto.ActivateMemberRequest{Alias: b.Alias, Bio: b.Profile, Phone: b.Phone, QQ: b.QQ}})
}

func legacyUpdate(ctx context.Context, in *struct {
	MemberAuthInput
	Body v2.UpdateMemberRequest
}) (*util.CommonResponse[v2.Member], error) {
	r, err := MemberRouterApp.GetMemberById(ctx, &GetMemberInput{MemberAuthInput: in.MemberAuthInput})
	if err != nil {
		return nil, err
	}
	m := r.Body
	b := in.Body
	if b.Alias != "" {
		m.Alias = b.Alias
	}
	if b.Profile != "" {
		m.Bio = b.Profile
	}
	if b.Avatar != "" {
		m.Avatar = b.Avatar
	}
	if b.Phone != "" {
		m.Phone = b.Phone
	}
	if b.QQ != "" {
		m.QQ = b.QQ
	}
	if err := service.MemberServiceApp.UpdateMember(m); err != nil {
		return nil, huma.Error422UnprocessableEntity("cannot update member")
	}
	out, _ := legacyMember(ctx, m)
	return util.MakeCommonResponse(out), nil
}

func legacyUpdateBasic(ctx context.Context, in *struct {
	AdminAuthInput
	MemberId string `path:"MemberId" maxLength:"36"`
	Body     v2.UpdateMemberBasicRequest
}) (*util.CommonResponse[v2.Member], error) {
	if _, err := middleware.AuthenticateUserWithContext(ctx, in.Authorization, "admin"); err != nil {
		return nil, err
	}
	id, err := repo.LegacyMemberID(ctx, in.MemberId)
	if err != nil {
		return nil, huma.Error422UnprocessableEntity("member unavailable")
	}
	b := in.Body
	return project(MemberRouterApp.UpdateBasic, legacyMember)(ctx, &UpdateMemberBasicInput{AdminAuthInput: in.AdminAuthInput, MemberPathInput: MemberPathInput{UserID: id}, Body: dto.UpdateMemberBasicRequest{Name: b.Name, Section: b.Section, Role: b.Role}})
}

func legacyCreate(ctx context.Context, in *struct {
	AdminAuthInput
	MemberId string `path:"MemberId" pattern:"^[0-9]{10}$"`
	Body     v2.CreateMemberRequest
}) (*util.CommonResponse[v2.Member], error) {
	auth, err := middleware.AuthenticateUserWithContext(ctx, in.Authorization, "admin")
	if err != nil {
		return nil, err
	}
	b := in.Body
	m := model.Member{StudentID: in.MemberId, CreatorID: auth.ID, Alias: b.Alias, Name: b.Name, Section: b.Section, Avatar: b.Avatar, Bio: b.Profile, Phone: b.Phone, QQ: b.QQ, Role: b.Role}
	if err = service.MemberServiceApp.CreateMember(&m); err != nil {
		return nil, huma.Error422UnprocessableEntity("cannot create member")
	}
	out, _ := legacyMember(ctx, m)
	return util.MakeCommonResponse(out), nil
}

func legacyCreateMany(ctx context.Context, in *struct {
	AdminAuthInput
	Body []v2.CreateMemberRequest
}) (*util.CommonResponse[[]v2.Member], error) {
	if _, err := middleware.AuthenticateUserWithContext(ctx, in.Authorization, "admin"); err != nil {
		return nil, err
	}
	return nil, huma.Error501NotImplemented("CreateMany not implemented")
}

type ProvisionMemberInput struct {
	AuthenticatedInput
	MemberId string `path:"MemberId" pattern:"^[0-9]{10}$"`
	Body     struct {
		Invitation string `json:"invitation" pattern:"^[a-f0-9]{64}$"`
		Name       string `json:"name" minLength:"1" maxLength:"20"`
		Section    string `json:"section" minLength:"1" maxLength:"20"`
	}
}

func legacyProvision(ctx context.Context, in *ProvisionMemberInput) (*util.CommonResponse[string], error) {
	q := AcceptInvitationInput{AuthenticatedInput: in.AuthenticatedInput}
	q.Body.StudentID = in.MemberId
	q.Body.Name = in.Body.Name
	q.Body.Section = in.Body.Section
	q.Body.Invitation = in.Body.Invitation
	if _, err := acceptInvitation(ctx, &q); err != nil {
		return nil, err
	}
	return util.MakeCommonResponse(in.MemberId), nil
}
