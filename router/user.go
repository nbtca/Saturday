package router

import (
	"context"
	"github.com/danielgtaylor/huma/v2"
	"github.com/nbtca/saturday/middleware"
	"github.com/nbtca/saturday/model"
	"github.com/nbtca/saturday/repo"
	"github.com/nbtca/saturday/util"
)

type UpdateUserInput struct {
	AuthenticatedInput
	Body model.UserChanges
}

func currentUser(ctx context.Context, changes *model.UserChanges) (*util.CommonResponse[model.User], error) {
	auth := middleware.GetAuthContext(ctx)
	if auth == nil {
		return nil, huma.Error401Unauthorized("sign in required")
	}
	user, err := repo.UserProfile(ctx, auth.ID, auth.User.UserInfo.Sub, changes)
	if err != nil {
		return nil, huma.Error422UnprocessableEntity("profile unavailable or invalid display information")
	}
	return util.MakeCommonResponse(user), nil
}
func getMe(ctx context.Context, _ *AuthenticatedInput) (*util.CommonResponse[model.User], error) {
	return currentUser(ctx, nil)
}
func patchMe(ctx context.Context, input *UpdateUserInput) (*util.CommonResponse[model.User], error) {
	return currentUser(ctx, &input.Body)
}
