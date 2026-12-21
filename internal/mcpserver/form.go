package mcpserver

import (
	"context"
	_ "embed"
	"errors"
	"regexp"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/nbtca/saturday/repo"
	"github.com/nbtca/saturday/util"
)

//go:embed form.html
var formTemplate string

var formHTML = widgetHTML(formTemplate)

const formURI = "ui://nbtca/repair-form-v1.html"

func registerForm(s *mcp.Server, origin string) {
	const mime = "text/html;profile=mcp-app"
	meta := mcp.Meta{"ui": map[string]any{"domain": origin, "prefersBorder": true, "csp": map[string]any{"connectDomains": []string{}, "resourceDomains": []string{"https://sunday-res.oss-cn-hangzhou.aliyuncs.com"}}}}
	s.AddResource(&mcp.Resource{URI: formURI, Name: "Repair contact", MIMEType: mime, Meta: meta}, func(context.Context, *mcp.ReadResourceRequest) (*mcp.ReadResourceResult, error) {
		return &mcp.ReadResourceResult{Contents: []*mcp.ResourceContents{{URI: formURI, MIMEType: mime, Meta: meta, Text: formHTML}}}, nil
	})
}

var phonePattern = regexp.MustCompile(`^[0-9]{5,11}$`)

type contactInput struct {
	Phone      string `json:"phone" jsonschema:"Private callback phone entered by the requester in the form"`
	QQ         string `json:"qq,omitempty"`
	Preference string `json:"contactPreference,omitempty" jsonschema:"phone or qq"`
}

func (q contactInput) valid() bool {
	return phonePattern.MatchString(q.Phone) && (q.QQ == "" || qqPattern.MatchString(q.QQ)) && (q.Preference == "" || q.Preference == "phone" || q.Preference == "qq" && q.QQ != "")
}

var qqPattern = regexp.MustCompile(`^[0-9]{5,20}$`)

type contactEdit struct {
	change
	contactInput
}
type formDraft struct {
	draft
	ID      int64 `json:"eventId,omitempty"`
	Version int64 `json:"version,omitempty"`
}

func registerIntake(s *mcp.Server) {
	t := tool("prepare_repair_input", "Open a new request form with a public problem and optional model. To replace private contact details on my open repair, pass only eventId. The requester confirms in the widget. Never ask for contact details in chat.", eventsScope, writeScope)
	t.Meta["ui"] = map[string]any{"resourceUri": formURI}
	type input struct {
		ID      int64  `json:"eventId,omitempty"`
		Model   string `json:"model,omitempty"`
		Problem string `json:"problem,omitempty"`
	}
	mcp.AddTool(s, t, func(ctx context.Context, _ *mcp.CallToolRequest, q input) (*mcp.CallToolResult, formDraft, error) {
		if q.ID != 0 {
			if q.Model != "" || q.Problem != "" {
				return nil, formDraft{}, errors.New("use update_repair to edit the public description")
			}
			a, err := myAccess(ctx)
			if err != nil {
				return nil, formDraft{}, err
			}
			r, err := repo.ReadRepair(ctx, q.ID, false)
			if err != nil || a.user.ClientUserID == "" || r.Event.RequesterID != a.user.ClientUserID || r.Event.Status != util.Open {
				return nil, formDraft{}, repo.ErrRepairAccess
			}
			return nil, formDraft{ID: q.ID, Version: r.Version}, nil
		}
		d := draft{Model: q.Model, Problem: q.Problem}
		if !validDraft(d) {
			return nil, formDraft{}, errors.New("provide a public issue summary (1–500 characters) and optional model (up to 40)")
		}
		return nil, formDraft{draft: d}, nil
	})
	edit := writeTool("update_repair_contact", "Replace private contact details on my open repair using the confirmed form.", writeScope, false)
	edit.Meta["ui"] = map[string]any{"visibility": []string{"app"}}
	mcp.AddTool(s, edit, func(ctx context.Context, _ *mcp.CallToolRequest, q contactEdit) (*mcp.CallToolResult, detail, error) {
		if !q.valid() {
			return nil, detail{}, errors.New("check the callback number and preferred contact channel")
		}
		return apply(ctx, util.Update, q.change, fields{Phone: q.Phone, QQ: q.QQ, Preference: q.Preference})
	})
	create := writeTool("create_repair", "File a public repair using the user-confirmed form. Creates a requester profile if needed.", writeScope, false)
	create.Meta["ui"] = map[string]any{"visibility": []string{"app"}}
	mcp.AddTool(s, create, func(ctx context.Context, _ *mcp.CallToolRequest, q createInput) (*mcp.CallToolResult, detail, error) {
		if !validDraft(q.draft) || !q.valid() {
			return nil, detail{}, errors.New("check the public summary, model and callback number")
		}
		return apply(ctx, util.Create, change{mutation: q.mutation}, fields{Problem: q.Problem, Model: q.Model, Phone: q.Phone, QQ: q.QQ, Preference: q.Preference})
	})
}
func validDraft(q draft) bool {
	return validText(q.Problem, 500) && (q.Model == "" || validText(q.Model, 40))
}
func registerContact(s *mcp.Server) {
	t := tool("get_repair_contact", "Display the preferred callback channel in the private widget for your active assignment. Use only on explicit request.", eventsScope, contactScope)
	t.Meta["ui"] = map[string]any{"resourceUri": formURI}
	type channel struct {
		Channel string `json:"channel"`
	}
	mcp.AddTool(s, t, func(ctx context.Context, _ *mcp.CallToolRequest, q eventID) (*mcp.CallToolResult, channel, error) {
		a, err := myAccess(ctx)
		if err != nil {
			return nil, channel{}, err
		}
		r, err := repo.ReadRepair(ctx, q.ID, false)
		e := r.Event
		if err != nil || !a.Contact || e.AssigneeID != a.user.Id || (e.Status != "accepted" && e.Status != "committed") {
			return nil, channel{}, repo.ErrRepairAccess
		}
		name, value := "phone", e.Phone
		if e.ContactPreference == "qq" && e.QQ != "" {
			name, value = "qq", e.QQ
		}
		return &mcp.CallToolResult{Meta: mcp.Meta{"contact": value}}, channel{name}, nil
	})
}
