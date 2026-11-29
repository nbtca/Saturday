package router

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/nbtca/saturday/middleware"
	"github.com/nbtca/saturday/model"
	"github.com/nbtca/saturday/repo"
	"github.com/nbtca/saturday/service"
	"github.com/nbtca/saturday/util"
)

type ProvisionMemberInput struct {
	AdminAuthInput
	MemberId string `path:"MemberId" pattern:"^[0-9]{10}$"`
	Body     struct {
		LogtoID string `json:"logtoId,omitempty" pattern:"^[A-Za-z0-9_-]{1,50}$"`
		Email   string `json:"email" format:"email"`
		Name    string `json:"name" minLength:"1" maxLength:"20"`
		Section string `json:"section" minLength:"1" maxLength:"20"`
	}
}

func (MemberRouter) Provision(ctx context.Context, in *ProvisionMemberInput) (*util.CommonResponse[string], error) {
	auth, err := middleware.AuthenticateUserWithContext(ctx, in.Authorization, middleware.Admin)
	if err != nil {
		return nil, err
	}
	if auth.IsLegacyJWT {
		return nil, huma.Error403Forbidden("Sign in with a Logto Repair Admin account")
	}
	name, section := strings.TrimSpace(in.Body.Name), strings.TrimSpace(in.Body.Section)
	if name == "" || section == "" {
		return nil, huma.Error422UnprocessableEntity("Name and class are required")
	}
	l := service.LogtoServiceApp
	user, err := l.FindActiveUserByEmail(in.Body.Email)
	if err != nil {
		return nil, huma.Error502BadGateway("Unable to look up the Logto account")
	}
	if user == nil {
		return nil, huma.Error409Conflict("Check the primary email and account status: a unique active Logto account is required")
	}
	if in.Body.LogtoID != "" && user.Id != in.Body.LogtoID {
		return nil, huma.Error409Conflict("The supplied Logto user ID does not match the primary email")
	}
	roles, err := l.FetchUserRole(user.Id)
	if err != nil {
		return nil, huma.Error502BadGateway("Unable to verify Logto roles")
	}
	mapped := service.MemberServiceApp.MapLogtoUserRole(roles)
	if mapped == "admin" {
		return nil, huma.Error409Conflict("This account is a repair administrator")
	}
	alias := user.UserName
	if alias == "" || len([]rune(alias)) > 50 {
		alias = in.MemberId
	}
	member := model.Member{MemberId: in.MemberId, LogtoId: user.Id, Name: name, Section: section, Alias: alias, CreatedBy: auth.ID}
	save := func(active bool) error {
		err := repo.ProvisionMember(ctx, member, active)
		if errors.Is(err, repo.ErrMemberConflict) {
			return huma.Error409Conflict(err.Error())
		}
		if err != nil {
			return huma.Error500InternalServerError("Could not save the member record")
		}
		return nil
	}
	if err := save(mapped == "member"); err != nil {
		return nil, err
	}
	if mapped != "member" {
		grantCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
		defer cancel()
		err = l.GrantRepairMember(grantCtx, user.Id)
		// Another admin or a timed-out POST may already have applied the grant.
		roles, verifyErr := l.FetchUserRole(user.Id)
		if verifyErr != nil || service.MemberServiceApp.MapLogtoUserRole(roles) != "member" {
			util.Logger.Warnf("Repair member grant pending: actor=%s member=%s error=%v", auth.ID, member.MemberId, err)
			return nil, huma.Error502BadGateway("Member record saved. Verify Logto role configuration and retry")
		}
		if err := save(true); err != nil {
			return nil, err
		}
	}
	util.Logger.Infof("Repair member provisioned: actor=%s member=%s", auth.ID, member.MemberId)
	return util.MakeCommonResponse(in.MemberId), nil
}
