package router

import (
	"net/http"

	"github.com/danielgtaylor/huma/v2"
)

func registerV2(api huma.API) {
	registerShared(api)
	huma.Register(api, huma.Operation{
		OperationID: "get-public-member",
		Method:      http.MethodGet,
		Path:        "/members/{MemberId}",
		Summary:     "Get a public member by id",
		Tags:        []string{"Member", "Public"},
	}, legacyGetPublicMemberById)

	huma.Register(api, huma.Operation{
		OperationID: "get-public-member-by-page",
		Method:      http.MethodGet,
		Path:        "/members",
		Summary:     "Get a public member by page",
		Tags:        []string{"Member", "Public"},
	}, project(MemberRouterApp.GetPublicMemberByPage, projectList(legacyPublicMember)))

	huma.Register(api, huma.Operation{
		OperationID: "create-token-via-logto-token",
		Method:      http.MethodGet,
		Path:        "/member/token/logto",
		Summary:     "Create token via logto token",
		Tags:        []string{"Member", "Public"},
	}, project(MemberRouterApp.CreateTokenViaLogtoToken, legacyMemberToken))

	huma.Register(api, huma.Operation{
		OperationID: "create-token-via-wechat",
		Method:      http.MethodPost,
		Path:        "/clients/token/wechat",
		Summary:     "Create token via wechat",
		Tags:        []string{"Client", "Public"},
	}, project(ClientRouterApp.CreateTokenViaWeChat, legacyClientToken))

	huma.Register(api, huma.Operation{
		OperationID: "get-public-event-by-id",
		Method:      http.MethodGet,
		Path:        "/events/{EventId}",
		Summary:     "Get a public event by id",
		Tags:        []string{"Event", "Public"},
	}, project(EventRouterApp.GetPublicEventById, legacyPublicEvent))

	huma.Register(api, huma.Operation{
		OperationID: "get-public-event-by-page",
		Method:      http.MethodGet,
		Path:        "/events",
		Summary:     "Get a public event by page",
		Tags:        []string{"Event", "Public"},
	}, legacyGetPublicEventByPage)

	huma.Register(api, huma.Operation{
		OperationID: "create-token-via-logto",
		Method:      http.MethodPost,
		Path:        "/clients/token/logto",
		Summary:     "Create token via logto",
		Tags:        []string{"Client", "Private"},
	}, project(ClientRouterApp.CreateTokenViaLogto, legacyClientToken))

	huma.Register(api, huma.Operation{
		OperationID: "get-client-event-by-id",
		Method:      http.MethodGet,
		Path:        "/client/events/{EventId}",
		Summary:     "Get client event by id",
		Tags:        []string{"Event", "Client"},
	}, project(EventRouterApp.GetEventById, legacyEvent))

	huma.Register(api, huma.Operation{
		OperationID: "get-client-events",
		Method:      http.MethodGet,
		Path:        "/client/events",
		Summary:     "Get client events by page",
		Tags:        []string{"Event", "Client"},
	}, project(EventRouterApp.GetClientEventByPage, legacyEvents))

	huma.Register(api, huma.Operation{
		OperationID: "create-client-event",
		Method:      http.MethodPost,
		Path:        "/client/event",
		Summary:     "Create client event",
		Tags:        []string{"Event", "Client"},
	}, project(EventRouterApp.Create, legacyEvent))

	huma.Register(api, huma.Operation{
		OperationID: "update-client-event",
		Method:      http.MethodPatch,
		Path:        "/client/events/{EventId}",
		Summary:     "Update client event",
		Tags:        []string{"Event", "Client"},
	}, project(EventRouterApp.Update, legacyEvent))

	huma.Register(api, huma.Operation{
		OperationID: "cancel-client-event",
		Method:      http.MethodDelete,
		Path:        "/client/events/{EventId}",
		Summary:     "Cancel client event",
		Tags:        []string{"Event", "Client"},
	}, project(EventRouterApp.Cancel, legacyEvent))

	huma.Register(api, huma.Operation{
		OperationID: "activate-member",
		Method:      http.MethodPatch,
		Path:        "/member/activate",
		Summary:     "Activate member",
		Tags:        []string{"Member", "Private"},
	}, legacyActivate)

	huma.Register(api, huma.Operation{
		OperationID: "get-member",
		Method:      http.MethodGet,
		Path:        "/member",
		Summary:     "Get current member",
		Tags:        []string{"Member", "Private"},
	}, project(MemberRouterApp.GetMemberById, legacyMember))

	huma.Register(api, huma.Operation{
		OperationID: "update-member",
		Method:      http.MethodPut,
		Path:        "/member",
		Summary:     "Update member",
		Tags:        []string{"Member", "Private"},
	}, legacyUpdate)

	huma.Register(api, huma.Operation{
		OperationID: "update-member-avatar",
		Method:      http.MethodPatch,
		Path:        "/member/avatar",
		Summary:     "Update member avatar",
		Tags:        []string{"Member", "Private"},
	}, project(MemberRouterApp.UpdateAvatar, legacyMember))

	huma.Register(api, huma.Operation{
		OperationID: "get-member-events",
		Method:      http.MethodGet,
		Path:        "/member/events",
		Summary:     "Get member events",
		Tags:        []string{"Event", "Member"},
	}, project(EventRouterApp.GetMemberEventByPage, legacyEvents))

	huma.Register(api, huma.Operation{
		OperationID: "get-member-event-by-id",
		Method:      http.MethodGet,
		Path:        "/member/events/{EventId}",
		Summary:     "Get member event by id",
		Tags:        []string{"Event", "Member"},
	}, project(EventRouterApp.GetEventById, legacyEvent))

	huma.Register(api, huma.Operation{
		OperationID: "accept-event",
		Method:      http.MethodPost,
		Path:        "/member/events/{EventId}/accept",
		Summary:     "Accept event",
		Tags:        []string{"Event", "Member"},
	}, project(EventRouterApp.Accept, legacyEvent))

	huma.Register(api, huma.Operation{
		OperationID: "drop-event",
		Method:      http.MethodDelete,
		Path:        "/member/events/{EventId}/accept",
		Summary:     "Drop event",
		Tags:        []string{"Event", "Member"},
	}, project(EventRouterApp.Drop, legacyEvent))

	huma.Register(api, huma.Operation{
		OperationID: "commit-event",
		Method:      http.MethodPost,
		Path:        "/member/events/{EventId}/commit",
		Summary:     "Commit event",
		Tags:        []string{"Event", "Member"},
	}, project(EventRouterApp.Commit, legacyEvent))

	huma.Register(api, huma.Operation{
		OperationID: "alter-commit-event",
		Method:      http.MethodPatch,
		Path:        "/member/events/{EventId}/commit",
		Summary:     "Alter commit event",
		Tags:        []string{"Event", "Member"},
	}, project(EventRouterApp.AlterCommit, legacyEvent))

	huma.Register(api, huma.Operation{
		OperationID: "upload-event-photos",
		Method:      http.MethodPost,
		Path:        "/member/events/{EventId}/photos",
		Summary:     "Upload event photos",
		Tags:        []string{"Event", "Member"},
		RequestBody: &huma.RequestBody{
			Required: true,
			Content: map[string]*huma.MediaType{
				"multipart/form-data": {
					Schema: &huma.Schema{
						Type:     "object",
						Required: []string{"photos"},
						Properties: map[string]*huma.Schema{
							"photos": {Type: "array", Items: &huma.Schema{Type: "string", Format: "binary", ContentEncoding: "binary"}},
						},
					},
					Encoding: map[string]*huma.Encoding{
						"photos": {ContentType: "image/webp,image/jpeg"},
					},
				},
			},
		},
	}, project(EventRouterApp.UploadPhotos, legacyEvent))

	huma.Register(api, huma.Operation{
		OperationID: "delete-event-photo",
		Method:      http.MethodDelete,
		Path:        "/member/events/{EventId}/photos/{PhotoId}",
		Summary:     "Delete an event photo",
		Tags:        []string{"Event", "Member"},
	}, project(EventRouterApp.DeletePhoto, legacyEvent))

	huma.Register(api, huma.Operation{
		OperationID: "provision-repair-member",
		Method:      http.MethodPut,
		Path:        "/member-invitations/accept/{MemberId}",
		Summary:     "Accept a repair team invitation",
		Tags:        []string{"Member", "Private"},
	}, legacyProvision)

	huma.Register(api, huma.Operation{
		OperationID: "create-members",
		Method:      http.MethodPost,
		Path:        "/members",
		Summary:     "Create multiple members",
		Tags:        []string{"Member", "Admin"},
	}, legacyCreateMany)

	huma.Register(api, huma.Operation{
		OperationID: "create-member",
		Method:      http.MethodPost,
		Path:        "/members/{MemberId}",
		Summary:     "Create member",
		Tags:        []string{"Member", "Admin"},
	}, legacyCreate)

	huma.Register(api, huma.Operation{
		OperationID: "get-members-full",
		Method:      http.MethodGet,
		Path:        "/members/full",
		Summary:     "Get members with full details",
		Tags:        []string{"Member", "Admin"},
	}, project(MemberRouterApp.GetMemberByPage, projectList(legacyMember)))

	huma.Register(api, huma.Operation{
		OperationID: "update-member-basic",
		Method:      http.MethodPatch,
		Path:        "/members/{MemberId}",
		Summary:     "Update member basic info",
		Tags:        []string{"Member", "Admin"},
	}, legacyUpdateBasic)

	huma.Register(api, huma.Operation{
		OperationID: "reject-commit-event",
		Method:      http.MethodDelete,
		Path:        "/events/{EventId}/commit",
		Summary:     "Reject commit event",
		Tags:        []string{"Event", "Admin"},
	}, project(EventRouterApp.RejectCommit, legacyEvent))

	huma.Register(api, huma.Operation{
		OperationID: "close-event",
		Method:      http.MethodPost,
		Path:        "/events/{EventId}/close",
		Summary:     "Close event",
		Tags:        []string{"Event", "Admin"},
	}, project(EventRouterApp.Close, legacyEvent))
}
