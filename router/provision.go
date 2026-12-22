package router

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"

	"net/mail"
	"net/url"
	"strings"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/nbtca/saturday/middleware"
	"github.com/nbtca/saturday/model"
	"github.com/nbtca/saturday/repo"
	"github.com/nbtca/saturday/service"
	"github.com/nbtca/saturday/util"
	"github.com/spf13/viper"
	"gopkg.in/gomail.v2"
)

type InviteMemberInput struct {
	AdminAuthInput
	Body struct {
		Email string `json:"email" format:"email" maxLength:"254"`
	}
}

func (MemberRouter) Invite(ctx context.Context, in *InviteMemberInput) (*util.CommonResponse[string], error) {
	auth, err := middleware.AuthenticateUserWithContext(ctx, in.Authorization, middleware.Admin)
	if err != nil {
		return nil, err
	}
	if auth.IsLegacyJWT {
		return nil, huma.Error403Forbidden("Sign in with a Logto Repair Admin account")
	}
	email := strings.TrimSpace(in.Body.Email)
	address, err := mail.ParseAddress(email)
	if err != nil || address.Address != email {
		return nil, huma.Error422UnprocessableEntity("Enter a single email address")
	}
	page, err := url.Parse(viper.GetString("web.repair_invitation_url"))
	if err != nil || page.Scheme != "https" || page.Host == "" || page.User != nil {
		return nil, huma.Error503ServiceUnavailable("Repair invitation page is not configured")
	}
	var secret [32]byte
	if _, err = rand.Read(secret[:]); err != nil {
		return nil, huma.Error500InternalServerError("Unable to create invitation")
	}
	token := hex.EncodeToString(secret[:])
	page.Fragment = "invite=" + token
	message := gomail.NewMessage()
	message.SetHeader("To", email)
	message.SetHeader("Subject", "NBTCA 维修队邀请")
	message.SetBody("text/plain", "你已受邀加入 NBTCA 维修队。请在 72 小时内打开以下链接，使用收件邮箱登录，填写学号、姓名和专业班级后即可开通。\n\n"+page.String())
	err = repo.SendInvitation(ctx, email, token, auth.Member.(model.Member).MemberId, func() error { return util.SendMail(message) })
	if err != nil {
		return nil, huma.Error502BadGateway("邀请发送失败，请稍后重试。")
	}
	return util.MakeCommonResponse(email), nil
}

type AcceptInvitationInput struct {
	AuthenticatedInput
	Body struct {
		StudentID  string `json:"studentId" pattern:"^[0-9]{10}$"`
		Invitation string `json:"invitation" pattern:"^[a-f0-9]{64}$"`
		Name       string `json:"name" minLength:"1" maxLength:"20"`
		Section    string `json:"section" minLength:"1" maxLength:"20"`
	}
}

func acceptInvitation(ctx context.Context, in *AcceptInvitationInput) (*struct{}, error) {
	var legacy ProvisionMemberInput
	legacy.AuthenticatedInput = in.AuthenticatedInput
	legacy.MemberId = in.Body.StudentID
	legacy.Body.Invitation, legacy.Body.Name, legacy.Body.Section = in.Body.Invitation, in.Body.Name, in.Body.Section
	_, err := MemberRouterApp.Provision(ctx, &legacy)
	return nil, err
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

func (MemberRouter) Provision(ctx context.Context, in *ProvisionMemberInput) (*util.CommonResponse[string], error) {
	bearer, ok := strings.CutPrefix(in.Authorization, "Bearer ")
	if !ok || bearer == "" {
		return nil, huma.Error401Unauthorized("请先登录受邀账号。")
	}
	l := service.LogtoServiceApp
	info, err := l.FetchUserInfo(bearer)
	if err != nil || info.Sub == "" {
		return nil, huma.Error401Unauthorized("请重新登录受邀账号。")
	}
	if !info.EmailVerified || info.Email == "" {
		return nil, huma.Error403Forbidden("请使用已验证的受邀邮箱登录。")
	}
	name, section := strings.TrimSpace(in.Body.Name), strings.TrimSpace(in.Body.Section)
	if name == "" || section == "" {
		return nil, huma.Error422UnprocessableEntity("请填写姓名和专业班级。")
	}
	err = repo.AcceptInvitation(ctx, in.Body.Invitation, info.Email, info.Sub, in.MemberId, func(actor string) error {
		user, err := l.FindActiveUserByEmail(info.Email)
		if err != nil {
			return huma.Error502BadGateway("暂时无法核对账号，请重试。")
		}
		if user == nil || user.Id != info.Sub {
			return huma.Error403Forbidden("请核对登录账号及其主邮箱。")
		}
		return provisionRepairMember(ctx, in.MemberId, name, section, actor, user)
	})
	if errors.Is(err, repo.ErrInvitation) {
		return nil, huma.Error403Forbidden("邀请已失效或邮箱不匹配，请核对登录账号或申请重新发送。")
	}
	if err != nil {
		var status huma.StatusError
		if errors.As(err, &status) {
			return nil, status
		}
		return nil, huma.Error500InternalServerError("无法保存开通结果，请重试。")
	}
	return util.MakeCommonResponse(in.MemberId), nil
}

func provisionRepairMember(ctx context.Context, memberID, name, section, actor string, user *service.FetchLogtoUsersResponse) error {
	l := service.LogtoServiceApp
	roles, err := l.FetchUserRole(user.Id)
	if err != nil {
		return huma.Error502BadGateway("Unable to verify Logto roles")
	}
	mapped := service.MemberServiceApp.MapLogtoUserRole(roles)
	if mapped == "admin" {
		return huma.Error409Conflict("This account is a repair administrator")
	}
	alias := user.UserName
	if alias == "" || strings.Contains(alias, memberID) || len([]rune(alias)) > 50 {
		alias = "Volunteer"
	}
	member := model.Member{MemberId: memberID, LogtoId: user.Id, Name: name, Section: section, Alias: alias, CreatedBy: actor}
	save := func(active bool) error {
		err := repo.ProvisionMember(ctx, member, active)
		if errors.Is(err, repo.ErrMemberConflict) {
			return huma.Error409Conflict("学号或成员档案已被占用，请核对资料。")
		}
		if err != nil {
			return huma.Error500InternalServerError("Could not save the member record")
		}
		return nil
	}
	if err := save(mapped == "member"); err != nil {
		return err
	}
	if mapped != "member" {
		grantCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
		defer cancel()
		err = l.GrantRepairMember(grantCtx, user.Id)
		// Another admin or a timed-out POST may already have applied the grant.
		roles, verifyErr := l.FetchUserRole(user.Id)
		if verifyErr != nil || service.MemberServiceApp.MapLogtoUserRole(roles) != "member" {
			util.Logger.Warn("Repair member grant pending")
			return huma.Error502BadGateway("成员档案已保存，权限开通暂未完成，请稍后用相同资料重试。")
		}
		if err := save(true); err != nil {
			return err
		}
	}
	util.Logger.Info("Repair member provisioned")
	return nil
}
