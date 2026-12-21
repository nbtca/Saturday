package router

import (
	"context"
	"database/sql"
	"log"
	"net/http"

	"github.com/danielgtaylor/huma/v2"
	"github.com/nbtca/saturday/middleware"
	"github.com/nbtca/saturday/model"
	"github.com/nbtca/saturday/model/dto"
	"github.com/nbtca/saturday/repo"
	"github.com/nbtca/saturday/service"
	"github.com/nbtca/saturday/util"
)

type MemberRouter struct{}

func directoryViewer(ctx context.Context) model.Identity {
	auth := middleware.GetAuthContext(ctx)
	if auth == nil {
		return model.Identity{}
	}
	return middleware.CreateIdentityFromAuth(auth)
}

func (MemberRouter) GetPublicMemberById(ctx context.Context, input *struct {
	MemberId string `path:"MemberId" maxLength:"36" doc:"User UUID or legacy student number"`
}) (*util.CommonResponse[model.PublicMember], error) {
	member, err := service.MemberServiceApp.GetPublicMemberById(input.MemberId, directoryViewer(ctx))
	if err != nil {
		return nil, huma.NewError(http.StatusUnprocessableEntity, err.Error())
	}
	return util.MakeCommonResponse(member), nil
}

func (MemberRouter) GetPublicMemberByPage(ctx context.Context, input *struct {
	dto.PageRequest
}) (*util.CommonResponse[[]model.PublicMember], error) {
	members, err := service.MemberServiceApp.GetPublicMembers(input.Offset, input.Limit, directoryViewer(ctx))
	if err != nil {
		return nil, huma.NewError(http.StatusUnprocessableEntity, err.Error())
	}
	return util.MakeCommonResponse(members), nil
}

func (MemberRouter) GetMemberByPage(ctx context.Context, input *GetMemberByPageInput) (*util.CommonResponse[[]model.Member], error) {
	_, err := middleware.AuthenticateUser(input.Authorization, "admin")
	if err != nil {
		return nil, err
	}
	members, err := service.MemberServiceApp.GetMembers(input.Offset, input.Limit)
	if err != nil {
		return nil, huma.Error422UnprocessableEntity(err.Error())
	}
	return util.MakeCommonResponse(members), nil
}

func (MemberRouter) GetMemberById(ctx context.Context, input *GetMemberInput) (*util.CommonResponse[model.Member], error) {
	auth, err := middleware.AuthenticateUser(input.Authorization, "member", "admin")
	if err != nil {
		return nil, err
	}
	member, err := repo.GetActiveMemberByUserID(auth.ID)
	if err != nil {
		return nil, huma.Error422UnprocessableEntity(err.Error())
	}
	return util.MakeCommonResponse(member), nil
}

func (MemberRouter) CreateTokenViaLogtoToken(c context.Context, input *struct {
	Authorization string `header:"Authorization"`
}) (*util.CommonResponse[dto.CreateMemberTokenResponse], error) {
	user, err := service.LogtoServiceApp.FetchUserByToken(input.Authorization)
	if err != nil {
		return nil, huma.Error422UnprocessableEntity(err.Error())
	}
	if user.Id == "" {
		return nil, huma.Error422UnprocessableEntity("Invalid token: id missing")
	}
	memberId, err := repo.GetMemberIdByLogtoId(user.Id)
	if err != nil || !memberId.Valid {
		return nil, huma.Error422UnprocessableEntity("Invalid token: member not found")
	}

	member, err := service.MemberServiceApp.GetMemberById(memberId.String)
	if err != nil {
		return nil, huma.Error422UnprocessableEntity(err.Error())
	}
	logto_roles, err := service.LogtoServiceApp.FetchUserRole(user.Id)
	if err != nil {
		return nil, huma.Error422UnprocessableEntity(err.Error())
	}

	mappedRole := service.MemberServiceApp.MapLogtoUserRole(logto_roles)
	if mappedRole != member.Role && mappedRole != "" {
		member.Role = mappedRole
		err = service.MemberServiceApp.UpdateMember(member)
		if err != nil {
			return nil, huma.Error422UnprocessableEntity("error at syncing member role" + err.Error())
		}
	}

	t, err := service.MemberServiceApp.CreateToken(member)
	if err != nil {
		return nil, huma.Error422UnprocessableEntity(err.Error())
	}

	patchLogtoUserRequest := dto.PatchLogtoUserRequest{}

	if member.Alias != "" && user.Name == "" {
		patchLogtoUserRequest.Name = member.Alias
	}
	if member.Avatar != "" && user.Avatar == "" {
		patchLogtoUserRequest.Avatar = member.Avatar
	}

	_, err = service.LogtoServiceApp.PatchUserById(user.Id, patchLogtoUserRequest)
	if err != nil {
		log.Println(err)
	}
	return util.MakeCommonResponse(dto.CreateMemberTokenResponse{
		Member: member,
		Token:  t,
	}), nil
}

func (MemberRouter) Create(ctx context.Context, input *CreateMemberInput) (*util.CommonResponse[model.Member], error) {
	auth, err := middleware.AuthenticateUser(input.Authorization, "admin")
	if err != nil {
		return nil, err
	}
	member := &model.Member{
		MemberId:  input.MemberId,
		Alias:     input.Body.Alias,
		Name:      input.Body.Name,
		Section:   input.Body.Section,
		Avatar:    input.Body.Avatar,
		Profile:   input.Body.Profile,
		QQ:        input.Body.QQ,
		Phone:     input.Body.Phone,
		Role:      input.Body.Role,
		CreatedBy: auth.Member.(model.Member).MemberId,
	}
	err = service.MemberServiceApp.CreateMember(member)
	if err != nil {
		return nil, huma.Error422UnprocessableEntity(err.Error())
	}
	return util.MakeCommonResponse(*member), nil
}

func (MemberRouter) CreateWithLogto(c context.Context, input *struct {
	MemberId string `path:"MemberId" maxLength:"10" example:"2333333333" doc:"Member Id"`
	LogtoId  string `json:"logtoId" doc:"Logto Id"`
	Name     string `json:"name" minLength:"2" maxLength:"4" doc:"Name"`
	Section  string `json:"section"`
	Alias    string `json:"alias" maxLength:"20"`
	Avatar   string `json:"avatar" maxLength:"255"`
	Profile  string `json:"profile" maxLength:"1000"`
	Phone    string `json:"phone"`
	QQ       string `json:"qq" minLength:"5" maxLength:"20"`
	Auth     string `header:"Authorization"`
}) (*util.CommonResponse[model.Member], error) {
	user, err := service.LogtoServiceApp.FetchUserByToken(input.Auth)
	if err != nil {
		return nil, huma.Error422UnprocessableEntity(err.Error())
	}
	if user.Id == "" {
		return nil, huma.Error422UnprocessableEntity("Invalid token: id missing")
	}

	member := &model.Member{
		MemberId:  input.MemberId,
		Alias:     input.Alias,
		Name:      input.Name,
		Section:   input.Section,
		Avatar:    input.Avatar,
		Profile:   input.Profile,
		QQ:        input.QQ,
		Phone:     input.Phone,
		Role:      "member",
		CreatedBy: input.MemberId,
		LogtoId:   user.Id,
	}
	if gh, ok := user.Identities["github"]; ok {
		member.GithubId = gh.UserId
	}

	if err = service.MemberServiceApp.CreateMember(member); err != nil {
		return nil, huma.Error422UnprocessableEntity(err.Error())
	}

	return util.MakeCommonResponse(*member), nil

}

func (MemberRouter) CreateMany(ctx context.Context, input *CreateManyMembersInput) (*util.CommonResponse[[]model.Member], error) {
	_, err := middleware.AuthenticateUser(input.Authorization, "admin")
	if err != nil {
		return nil, err
	}
	//TODO not implemented
	return nil, huma.Error501NotImplemented("CreateMany not implemented")
}

func (MemberRouter) Activate(ctx context.Context, input *ActivateMemberInput) (*util.CommonResponse[model.Member], error) {
	auth, err := middleware.AuthenticateUser(input.Authorization, "member_inactive", "admin_inactive")
	if err != nil {
		return nil, err
	}
	member, err := repo.GetActiveMemberByUserID(auth.ID)
	if err != nil {
		return nil, huma.Error422UnprocessableEntity(err.Error())
	}
	if input.Body.Alias != "" {
		member.Alias = input.Body.Alias
	}
	if input.Body.Phone != "" {
		member.Phone = input.Body.Phone
	}
	if input.Body.QQ != "" {
		member.QQ = input.Body.QQ
	}
	if input.Body.Profile != "" {
		member.Profile = input.Body.Profile
	}
	err = service.MemberServiceApp.ActivateMember(member)
	if err != nil {
		return nil, huma.Error422UnprocessableEntity(err.Error())
	}
	return util.MakeCommonResponse(member), nil
}

func (MemberRouter) Update(ctx context.Context, input *UpdateMemberInput) (*util.CommonResponse[model.Member], error) {
	auth, err := middleware.AuthenticateUser(input.Authorization, "member", "admin")
	if err != nil {
		return nil, err
	}
	member, err := repo.GetActiveMemberByUserID(auth.ID)
	if err != nil {
		return nil, huma.Error422UnprocessableEntity(err.Error())
	}
	if input.Body.Visibility != "" {
		member.Visibility = input.Body.Visibility
	}
	if input.Body.Alias != "" {
		member.Alias = input.Body.Alias
	}
	if input.Body.Phone != "" {
		member.Phone = input.Body.Phone
	}
	if input.Body.QQ != "" {
		member.QQ = input.Body.QQ
	}
	if input.Body.Avatar != "" {
		member.Avatar = input.Body.Avatar
	}
	if input.Body.Profile != "" {
		member.Profile = input.Body.Profile
	}
	err = service.MemberServiceApp.UpdateMember(member)
	if err != nil {
		return nil, huma.Error422UnprocessableEntity(err.Error())
	}
	return util.MakeCommonResponse(member), nil
}

func (MemberRouter) UpdateBasic(ctx context.Context, input *UpdateMemberBasicInput) (*util.CommonResponse[model.Member], error) {
	_, err := middleware.AuthenticateUser(input.Authorization, "admin")
	if err != nil {
		return nil, err
	}
	member, err := service.MemberServiceApp.GetMemberById(input.MemberId)
	if err != nil {
		return nil, huma.Error422UnprocessableEntity(err.Error())
	}
	if input.Body.Name != "" {
		member.Name = input.Body.Name
	}
	if input.Body.Section != "" {
		member.Section = input.Body.Section
	}
	if input.Body.Role != "" {
		member.Role = input.Body.Role
	}
	err = service.MemberServiceApp.UpdateMember(member)
	if err != nil {
		return nil, huma.Error422UnprocessableEntity(err.Error())
	}
	return util.MakeCommonResponse(member), nil
}

func (MemberRouter) UpdateAvatar(ctx context.Context, input *UpdateMemberAvatarInput) (*util.CommonResponse[model.Member], error) {
	auth, err := middleware.AuthenticateUser(input.Authorization, "member", "admin")
	if err != nil {
		return nil, err
	}
	member, err := repo.GetActiveMemberByUserID(auth.ID)
	if err != nil {
		return nil, huma.Error422UnprocessableEntity(err.Error())
	}
	member.Avatar = input.Body.Avatar
	err = service.MemberServiceApp.UpdateMember(member)
	if err != nil {
		return nil, huma.Error422UnprocessableEntity(err.Error())
	}
	return util.MakeCommonResponse(member), nil
}

func (MemberRouter) GetNotificationPreferences(ctx context.Context, input *GetMemberInput) (*util.CommonResponse[[]model.NotificationPreferenceItem], error) {
	auth, err := middleware.AuthenticateUser(input.Authorization, "member", "admin")
	if err != nil {
		return nil, err
	}
	preferences, err := service.MemberServiceApp.GetNotificationPreferences(auth.Member.(model.Member).MemberId)
	if err != nil {
		return nil, huma.Error422UnprocessableEntity(err.Error())
	}
	return util.MakeCommonResponse(preferences), nil
}

func (MemberRouter) UpdateNotificationPreferences(ctx context.Context, input *UpdateNotificationPreferencesInput) (*util.CommonResponse[string], error) {
	auth, err := middleware.AuthenticateUser(input.Authorization, "member", "admin")
	if err != nil {
		return nil, err
	}

	// Build NotificationPreferences from the input array
	prefs := model.NotificationPreferences{}
	for _, item := range input.Body.Preferences {
		switch item.NotificationType {
		case model.NotifNewEventCreated:
			prefs.NewEventCreated = item.Enabled
		case model.NotifEventAssignedToMe:
			prefs.EventAssignedToMe = item.Enabled
		case model.NotifEventStatusChanged:
			prefs.EventStatusChanged = item.Enabled
		}
	}

	err = service.MemberServiceApp.UpdateNotificationPreferences(auth.Member.(model.Member).MemberId, prefs)
	if err != nil {
		return nil, huma.Error422UnprocessableEntity(err.Error())
	}
	return util.MakeCommonResponse("通知偏好已更新"), nil
}

var MemberRouterApp = new(MemberRouter)

type MembershipStateInput struct {
	AdminAuthInput
	UserID string `path:"MemberId" format:"uuid"`
}

func changeMembership(ctx context.Context, input *MembershipStateInput, deleted bool) (*struct{}, error) {
	auth, err := middleware.AuthenticateUserWithContext(ctx, input.Authorization, middleware.Admin)
	if err != nil {
		return nil, err
	}
	actor, ok := auth.Member.(model.Member)
	if !ok || actor.UserID == input.UserID {
		return nil, huma.Error403Forbidden("another administrator is required")
	}
	err = repo.SetMembershipDeleted(ctx, input.UserID, actor.UserID, deleted)
	switch err {
	case nil:
		return nil, nil
	case repo.ErrActiveAssignments:
		return nil, huma.Error409Conflict(err.Error())
	case sql.ErrNoRows:
		return nil, huma.Error404NotFound("member unavailable")
	default:
		return nil, huma.Error500InternalServerError("cannot change membership")
	}
}
func deleteMembership(ctx context.Context, input *MembershipStateInput) (*struct{}, error) {
	return changeMembership(ctx, input, true)
}
func restoreMembership(ctx context.Context, input *MembershipStateInput) (*struct{}, error) {
	return changeMembership(ctx, input, false)
}
