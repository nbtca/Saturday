package router

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/nbtca/saturday/middleware"
	"github.com/nbtca/saturday/model"
	"github.com/nbtca/saturday/model/dto"
	"github.com/nbtca/saturday/repo"
	"github.com/nbtca/saturday/service"
	"github.com/nbtca/saturday/util"
)

type EventRouter struct {
	huma huma.API
}

func (EventRouter) GetPublicEventById(c context.Context, input *EventPathInput) (*util.CommonResponse[model.PublicEvent], error) {
	viewer, err := repairViewer(c)
	if err != nil {
		return nil, err
	}
	event, err := service.EventServiceApp.GetPublicEventById(input.EventId, viewer)
	if err != nil {
		return nil, huma.Error422UnprocessableEntity(err.Error())
	}
	return util.MakeCommonResponse(event), nil
}

type PublicEventsInput struct {
	dto.PageRequest
	Status     []string `query:"status"`
	Order      string   `query:"order" default:"ASC"`
	AssigneeID string   `query:"assigneeId" format:"uuid"`
}

func (EventRouter) GetPublicEventByPage(c context.Context, input *PublicEventsInput) (*util.CommonResponse[[]model.PublicEvent], error) {
	viewer, err := repairViewer(c)
	if err != nil {
		return nil, err
	}
	if input.AssigneeID != "" && !repo.IsUserID(input.AssigneeID) {
		return nil, huma.Error422UnprocessableEntity("invalid assignee")
	}
	filter := repo.EventFilter{
		Viewer: viewer, AssigneeID: input.AssigneeID,
		Offset: input.Offset,
		Limit:  input.Limit,
		Status: input.Status,
		Order:  input.Order,
	}
	events, count, err := service.EventServiceApp.GetPublicEventsWithCount(filter)
	if err != nil {
		return nil, huma.Error422UnprocessableEntity(err.Error())
	}
	return util.MakePaginatedResponse(events, count, input.Offset, input.Limit), nil
}

func (er EventRouter) GetEventById(ctx context.Context, input *GetEventByIdInput) (*util.CommonResponse[model.Event], error) {
	auth, err := middleware.AuthenticateUserWithContext(ctx, input.Authorization, "member", "admin", "client")
	if err != nil {
		return nil, err
	}

	event, err := service.EventServiceApp.GetEventByKey(input.EventId)
	if err != nil {
		return nil, huma.Error422UnprocessableEntity(err.Error())
	}

	clientUserID, err := middleware.ClientUserID(auth)
	if err != nil {
		return nil, err
	}

	if !canViewEvent(event, auth, clientUserID) {
		return nil, huma.Error401Unauthorized("not authorized")
	}

	if err := service.LoadPhotos(&event); err != nil {
		return nil, huma.Error500InternalServerError(err.Error())
	}

	return util.MakeCommonResponse(event), nil
}

// return events that is accepted by current member
func (EventRouter) GetMemberEventByPage(ctx context.Context, input *GetMemberEventByPageInput) (*util.CommonResponse[[]model.Event], error) {
	auth, err := middleware.AuthenticateUserWithContext(ctx, input.Authorization, "member", "admin")
	if err != nil {
		return nil, err
	}
	var status []string
	if input.Status != "" {
		status = []string{input.Status}
	}
	filter := repo.EventFilter{
		Offset: input.Offset,
		Limit:  input.Limit,
		Status: status,
		Order:  input.Order,
	}
	events, count, err := service.EventServiceApp.GetMemberEventsWithCount(filter, auth.ID)
	if err != nil {
		return nil, huma.Error422UnprocessableEntity(err.Error())
	}
	return util.MakePaginatedResponse(events, count, input.Offset, input.Limit), nil
}

// ExportEventsToXlsx exports events to XLSX format
// Note: This endpoint returns raw file data instead of CommonResponse
func (EventRouter) ExportEventsToXlsx(ctx context.Context, input *ExportEventsToXlsxInput) (*huma.StreamResponse, error) {
	auth, err := middleware.AuthenticateUserWithContext(ctx, input.Authorization, "admin")
	if err != nil {
		return nil, err
	}

	var status []string
	if input.Status != "" {
		status = []string{input.Status}
	}

	// Prepare export metadata
	exportMetadata := service.ExportMetadata{
		ExportTime: time.Now(),
		UserId:     auth.ID,
		UserRole:   auth.Role,
		StartTime:  input.StartTime,
		EndTime:    input.EndTime,
		Status:     input.Status,
		Order:      input.Order,
	}

	f, err := service.EventServiceApp.ExportEventToXlsx(repo.EventFilter{
		Offset: 0,
		Limit:  1000000,
		Status: status,
		Order:  input.Order,
	}, input.StartTime, input.EndTime, exportMetadata)
	if err != nil {
		return nil, huma.Error422UnprocessableEntity(err.Error())
	}

	formatDate := func(date string) string {
		t, err := time.Parse("2006-01-02T15:04:05Z", date)
		if err != nil {
			return date
		}
		return t.Format("2006-01-02")
	}

	filename := fmt.Sprintf("events_%s_to_%s.xlsx", formatDate(input.StartTime), formatDate(input.EndTime))

	// Create a buffer to write the Excel file
	var buf bytes.Buffer
	if err := f.Write(&buf); err != nil {
		return nil, huma.Error500InternalServerError("Failed to generate Excel file")
	}

	return &huma.StreamResponse{
		Body: func(ctx huma.Context) {
			w := ctx.BodyWriter()
			ctx.SetHeader("Content-Type", "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet")
			ctx.SetHeader("Content-Disposition", fmt.Sprintf("attachment; filename=%s", filename))
			ctx.SetHeader("Content-Transfer-Encoding", "binary")
			w.Write(buf.Bytes())
		},
	}, nil
}

func (EventRouter) Accept(ctx context.Context, input *AcceptEventInput) (*util.CommonResponse[model.Event], error) {
	auth, err := middleware.AuthenticateUserWithContext(ctx, input.Authorization, "member", "admin")
	if err != nil {
		return nil, err
	}

	event, err := middleware.LoadEvent(input.EventId)
	if err != nil {
		return nil, err
	}

	identity := middleware.CreateIdentityFromAuth(auth)
	if err := service.EventServiceApp.Accept(&event, identity); err != nil {
		return nil, huma.Error422UnprocessableEntity(err.Error())
	}
	return util.MakeCommonResponse(event), nil
}

func (EventRouter) Drop(ctx context.Context, input *DropEventInput) (*util.CommonResponse[model.Event], error) {
	auth, err := middleware.AuthenticateUserWithContext(ctx, input.Authorization, "member", "admin")
	if err != nil {
		return nil, err
	}

	event, err := middleware.LoadEvent(input.EventId)
	if err != nil {
		return nil, err
	}

	identity := middleware.CreateIdentityFromAuth(auth)
	if err := service.EventServiceApp.Act(&event, identity, util.Drop); err != nil {
		return nil, huma.Error422UnprocessableEntity(err.Error())
	}
	event.Member = nil
	if !canViewEvent(event, auth, identity.ClientUserID) {
		event.Logs = model.CreatePublicEvent(event).Logs
		event.Photos = nil
	}
	return util.MakeCommonResponse(event), nil
}

func (EventRouter) Commit(ctx context.Context, input *CommitEventInput) (*util.CommonResponse[model.Event], error) {
	auth, err := middleware.AuthenticateUserWithContext(ctx, input.Authorization, "member", "admin")
	if err != nil {
		return nil, err
	}

	event, err := middleware.LoadEvent(input.EventId)
	if err != nil {
		return nil, err
	}

	identity := middleware.CreateIdentityFromAuth(auth)
	if input.Body.Size != "" {
		event.Size = input.Body.Size
	}
	if err := service.EventServiceApp.Act(&event, identity, util.Commit, input.Body.Content); err != nil {
		return nil, huma.Error422UnprocessableEntity(err.Error())
	}
	return util.MakeCommonResponse(event), nil
}

func (EventRouter) AlterCommit(ctx context.Context, input *AlterCommitEventInput) (*util.CommonResponse[model.Event], error) {
	auth, err := middleware.AuthenticateUserWithContext(ctx, input.Authorization, "member", "admin")
	if err != nil {
		return nil, err
	}

	event, err := middleware.LoadEvent(input.EventId)
	if err != nil {
		return nil, err
	}

	identity := middleware.CreateIdentityFromAuth(auth)
	if input.Body.Size != "" {
		event.Size = input.Body.Size
	}
	if err := service.EventServiceApp.Act(&event, identity, util.AlterCommit, input.Body.Content); err != nil {
		return nil, huma.Error422UnprocessableEntity(err.Error())
	}
	return util.MakeCommonResponse(event), nil
}

func (EventRouter) UploadPhotos(ctx context.Context, input *UploadEventPhotosInput) (*util.CommonResponse[model.Event], error) {
	files := input.RawBody.File["photos"]
	if len(files) == 0 {
		return nil, huma.Error422UnprocessableEntity("at least one photo is required")
	}
	for _, f := range files {
		if contentType := f.Header.Get("Content-Type"); contentType != "" && contentType != "image/jpeg" && contentType != "image/webp" {
			return nil, huma.Error422UnprocessableEntity("expected webp or jpeg")
		}
	}

	auth, err := middleware.AuthenticateUserWithContext(ctx, input.Authorization, "member", "admin")
	if err != nil {
		return nil, err
	}

	event, err := middleware.LoadEvent(input.EventId)
	if err != nil {
		return nil, err
	}

	if event.Photos, err = repo.GetEventPhotos(event.EventId); err != nil {
		return nil, huma.Error500InternalServerError(err.Error())
	}

	uploads := make([]service.PhotoUpload, len(files))
	for i, f := range files {
		file, err := f.Open()
		if err != nil {
			return nil, huma.Error422UnprocessableEntity("failed to open photo")
		}
		defer file.Close()
		uploads[i] = service.PhotoUpload{File: file, Size: f.Size}
	}
	if err := service.EventServiceApp.AddPhotos(&event, middleware.CreateIdentityFromAuth(auth), uploads); err != nil {
		if errors.Is(err, service.ErrPhotoStorage) {
			util.Logger.Error(err)
			detail := service.ErrPhotoStorage.Error()
			if code := util.PhotoErrorCode(err); code != "" {
				detail += ": OSS " + code
			}
			return nil, huma.Error500InternalServerError(detail)
		}
		return nil, huma.Error422UnprocessableEntity(err.Error())
	}

	event, err = middleware.LoadEvent(input.EventId)
	if err != nil {
		return nil, err
	}
	if err := service.LoadPhotos(&event); err != nil {
		return nil, huma.Error500InternalServerError(err.Error())
	}
	return util.MakeCommonResponse(event), nil
}

func (EventRouter) DeletePhoto(ctx context.Context, input *DeleteEventPhotoInput) (*util.CommonResponse[model.Event], error) {
	auth, err := middleware.AuthenticateUserWithContext(ctx, input.Authorization, "member", "admin")
	if err != nil {
		return nil, err
	}
	event, err := middleware.LoadEvent(input.EventId)
	if err != nil {
		return nil, err
	}
	if err := service.EventServiceApp.RemovePhoto(event, middleware.CreateIdentityFromAuth(auth), input.PhotoId); err != nil {
		if errors.Is(err, repo.ErrPhotoNotFound) {
			return nil, huma.Error404NotFound(err.Error())
		}
		return nil, huma.Error422UnprocessableEntity(err.Error())
	}
	event, err = middleware.LoadEvent(input.EventId)
	if err != nil {
		return nil, err
	}
	if err := service.LoadPhotos(&event); err != nil {
		return nil, huma.Error500InternalServerError(err.Error())
	}
	return util.MakeCommonResponse(event), nil
}

func (EventRouter) RejectCommit(ctx context.Context, input *RejectCommitEventInput) (*util.CommonResponse[model.Event], error) {
	auth, err := middleware.AuthenticateUserWithContext(ctx, input.Authorization, "admin")
	if err != nil {
		return nil, err
	}

	event, err := middleware.LoadEvent(input.EventId)
	if err != nil {
		return nil, err
	}

	identity := middleware.CreateIdentityFromAuth(auth)
	if err := service.EventServiceApp.Act(&event, identity, util.Reject); err != nil {
		return nil, huma.Error422UnprocessableEntity(err.Error())
	}
	return util.MakeCommonResponse(event), nil
}

func (EventRouter) Close(ctx context.Context, input *CloseEventInput) (*util.CommonResponse[model.Event], error) {
	auth, err := middleware.AuthenticateUserWithContext(ctx, input.Authorization, "admin")
	if err != nil {
		return nil, err
	}

	event, err := middleware.LoadEvent(input.EventId)
	if err != nil {
		return nil, err
	}

	identity := middleware.CreateIdentityFromAuth(auth)
	if err := service.EventServiceApp.Act(&event, identity, util.Close); err != nil {
		return nil, huma.Error422UnprocessableEntity(err.Error())
	}
	return util.MakeCommonResponse(event), nil
}

func (er EventRouter) GetClientEventByPage(ctx context.Context, input *GetClientEventByPageInput) (*util.CommonResponse[[]model.Event], error) {
	auth, err := middleware.AuthenticateUserWithContext(ctx, input.Authorization, "client")
	if err != nil {
		return nil, err
	}

	clientUserID, err := middleware.ClientUserID(auth)
	if err != nil {
		return nil, err
	}
	if clientUserID == "" {
		return util.MakePaginatedResponse([]model.Event{}, 0, input.Offset, input.Limit), nil
	}
	var status []string
	if input.Status != "" {
		status = []string{input.Status}
	}
	filter := repo.EventFilter{
		Offset: input.Offset,
		Limit:  input.Limit,
		Status: status,
		Order:  input.Order,
	}
	events, count, err := service.EventServiceApp.GetClientEventsWithCount(filter, clientUserID)
	if err != nil {
		return nil, huma.Error422UnprocessableEntity(err.Error())
	}
	return util.MakePaginatedResponse(events, count, input.Offset, input.Limit), nil
}

func (EventRouter) Create(ctx context.Context, input *CreateClientEventInput) (*util.CommonResponse[model.Event], error) {
	auth, err := middleware.AuthenticateUserWithContext(ctx, input.Authorization, "client")
	if err != nil {
		return nil, err
	}

	clientUserID, err := middleware.EnsureClientUserID(auth)
	if err != nil {
		return nil, err
	}

	event := &model.Event{
		RequesterID:       clientUserID,
		Model:             input.Body.Model,
		Phone:             input.Body.Phone,
		QQ:                input.Body.QQ,
		ContactPreference: input.Body.ContactPreference,
		Problem:           input.Body.Problem,
	}
	err = service.EventServiceApp.CreateEvent(event)
	if err != nil {
		return nil, huma.Error422UnprocessableEntity(err.Error())
	}
	return util.MakeCommonResponse(*event), nil
}

func (er EventRouter) Update(ctx context.Context, input *UpdateClientEventInput) (*util.CommonResponse[model.Event], error) {
	auth, err := middleware.AuthenticateUserWithContext(ctx, input.Authorization, "client")
	if err != nil {
		return nil, err
	}

	event, err := middleware.LoadEvent(input.EventId)
	if err != nil {
		return nil, err
	}

	clientUserID, err := middleware.ClientUserID(auth)
	if err != nil {
		return nil, err
	}

	identity := model.Identity{Role: "client", ClientUserID: clientUserID}

	if input.Body.Phone != "" {
		event.Phone = input.Body.Phone
	}
	if input.Body.QQ != "" {
		event.QQ = input.Body.QQ
	}
	if input.Body.Problem != "" {
		event.Problem = input.Body.Problem
	}
	if input.Body.Model != "" {
		event.Model = input.Body.Model
	}
	if input.Body.ContactPreference != "" {
		event.ContactPreference = input.Body.ContactPreference
	}
	if input.Body.Size != "" {
		event.Size = input.Body.Size
	}
	if err := service.EventServiceApp.Act(&event, identity, util.Update); err != nil {
		return nil, huma.Error422UnprocessableEntity(err.Error())
	}
	return util.MakeCommonResponse(event), nil
}

func (er EventRouter) Cancel(ctx context.Context, input *CancelClientEventInput) (*util.CommonResponse[model.Event], error) {
	auth, err := middleware.AuthenticateUserWithContext(ctx, input.Authorization, "client")
	if err != nil {
		return nil, err
	}

	event, err := middleware.LoadEvent(input.EventId)
	if err != nil {
		return nil, err
	}

	clientUserID, err := middleware.ClientUserID(auth)
	if err != nil {
		return nil, err
	}

	identity := model.Identity{Role: "client", ClientUserID: clientUserID}

	if err := service.EventServiceApp.Act(&event, identity, util.Cancel); err != nil {
		return nil, huma.Error422UnprocessableEntity(err.Error())
	}
	return util.MakeCommonResponse(event), nil
}

var EventRouterApp = EventRouter{}

func canViewEvent(event model.Event, auth *middleware.AuthContext, clientUserID string) bool {
	return service.CanViewEvent(event, model.Identity{Id: auth.ID, Role: auth.Role, ClientUserID: clientUserID})
}

type EventVisibilityInput struct {
	AdminAuthInput
	EventPathInput
}

func (EventRouter) DeleteEvent(ctx context.Context, input *EventVisibilityInput) (*struct{}, error) {
	return changeEventVisibility(ctx, input, true)
}

func (EventRouter) RestoreEvent(ctx context.Context, input *EventVisibilityInput) (*struct{}, error) {
	return changeEventVisibility(ctx, input, false)
}

func changeEventVisibility(ctx context.Context, input *EventVisibilityInput, deleted bool) (*struct{}, error) {
	auth, err := middleware.AuthenticateUserWithContext(ctx, input.Authorization, "admin")
	if err != nil {
		return nil, err
	}
	err = repo.SetEventDeleted(input.EventId, auth.ID, deleted)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, huma.Error404NotFound("event unavailable")
	}
	if err != nil {
		return nil, huma.Error500InternalServerError("could not change event visibility")
	}
	return &struct{}{}, nil
}

func repairViewer(ctx context.Context) (model.Identity, error) {
	auth := middleware.GetAuthContext(ctx)
	if auth == nil {
		return model.Identity{}, nil
	}
	v := middleware.CreateIdentityFromAuth(auth)
	if auth.IsLegacyJWT {
		if auth.Role == "client" {
			v.ClientUserID = auth.ID
			v.Id = ""
		}
	} else {
		_, id, err := repo.FindAccountLinks(auth.User.UserInfo.Sub)
		if err != nil {
			return model.Identity{}, huma.Error503ServiceUnavailable("account unavailable")
		}
		v.ClientUserID = id
	}
	return v, nil
}

func repairContact(ctx context.Context, in *GetEventByIdInput) (*util.CommonResponse[service.RepairContact], error) {
	v, err := repairViewer(ctx)
	if err != nil {
		return nil, err
	}
	if v.Id == "" && v.ClientUserID == "" {
		return nil, huma.Error401Unauthorized("sign in required")
	}
	e, err := repo.GetEventByKey(in.EventId)
	if err != nil || !(v.ClientUserID != "" && v.ClientUserID == e.RequesterID || service.CanContactAssignee(e, v)) {
		return nil, huma.Error404NotFound("contact unavailable")
	}
	return util.MakeCommonResponse(service.PreferredContact(e)), nil
}
