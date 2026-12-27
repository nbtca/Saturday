package mcpserver

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"

	"github.com/modelcontextprotocol/go-sdk/auth"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/nbtca/saturday/repo"
	"github.com/nbtca/saturday/service"
	"github.com/nbtca/saturday/util"
)

type gallery struct {
	eventID
	Version  int64   `json:"version"`
	PhotoIDs []int64 `json:"photoIds"`
	Editable bool    `json:"editable"`
}
type photoInput struct {
	change
	Image string `json:"image" jsonschema:"One base64 JPEG or WebP from the file picker"`
}
type removeInput struct {
	change
	PhotoID int64 `json:"photoId"`
}

func registerPhotos(s *mcp.Server, p permissions) {
	scope := writeScope
	if p.admin {
		scope = adminScope
	}
	t := tool("manage_repair_photos", "Open private photos for your assignment or admin review. With events:write the widget can add or remove photos while accepted or awaiting review.", eventsScope, scope)
	t.Meta["ui"] = map[string]any{"resourceUri": formURI}
	mcp.AddTool(s, t, showGallery)
	if !p.write {
		return
	}
	appTool := func(name, description string, destructive bool) *mcp.Tool {
		t := tool(name, description, eventsScope, writeScope)
		t.Meta["ui"] = map[string]any{"visibility": []string{"app"}}
		t.Annotations = &mcp.ToolAnnotations{DestructiveHint: &destructive, IdempotentHint: true, OpenWorldHint: new(false)}
		return t
	}
	mcp.AddTool(s, appTool("add_repair_photo", "Attach one private JPEG or WebP up to 5 MiB to an active repair. May alert reviewers.", false), func(ctx context.Context, _ *mcp.CallToolRequest, q photoInput) (*mcp.CallToolResult, gallery, error) {
		image, err := base64.StdEncoding.DecodeString(q.Image)
		if err != nil || len(image) == 0 || len(image) > 5<<20 {
			return nil, gallery{}, errors.New("choose a JPEG or WebP up to 5 MiB")
		}
		return editPhoto(ctx, q.change, image, 0)
	})
	mcp.AddTool(s, appTool("remove_repair_photo", "Permanently remove the selected photo. May alert reviewers.", true), func(ctx context.Context, _ *mcp.CallToolRequest, q removeInput) (*mcp.CallToolResult, gallery, error) {
		if q.PhotoID <= 0 {
			return nil, gallery{}, errors.New("select an existing photo")
		}
		return editPhoto(ctx, q.change, nil, q.PhotoID)
	})
}

func photoAccess(ctx context.Context, q eventID) (access, repo.RepairSnapshot, error) {
	a, err := myAccess(ctx)
	if err != nil || !(a.Photos || a.Review) {
		return a, repo.RepairSnapshot{}, repo.ErrRepairAccess
	}
	r, err := repo.ReadRepair(ctx, q.ID, true)
	if err != nil || !(a.Review || a.Work && r.Event.AssigneeID == a.user.Id) {
		return a, r, repo.ErrRepairAccess
	}
	return a, r, nil
}
func showGallery(ctx context.Context, _ *mcp.CallToolRequest, q eventID) (*mcp.CallToolResult, gallery, error) {
	a, r, err := photoAccess(ctx, q)
	if err != nil {
		return nil, gallery{}, err
	}
	g := gallery{q, r.Version, []int64{}, a.Photos && (r.Event.Status == util.Accepted || r.Event.Status == util.Committed)}
	if err = service.SignPhotos(&r.Event); err != nil {
		return nil, gallery{}, errors.New("could not open photos. Refresh the gallery")
	}
	urls := []string{}
	for _, photo := range r.Event.Photos {
		g.PhotoIDs = append(g.PhotoIDs, photo.PhotoId)
		urls = append(urls, photo.Url)
	}
	return &mcp.CallToolResult{Meta: mcp.Meta{"urls": urls}}, g, nil
}
func editPhoto(ctx context.Context, q change, image []byte, id int64) (*mcp.CallToolResult, gallery, error) {
	if !requestPattern.MatchString(q.RequestID) || q.Version <= 0 {
		return nil, gallery{}, errors.New("refresh the gallery before editing")
	}
	a, r, err := photoAccess(ctx, q.eventID)
	if err != nil || !a.Photos {
		return nil, gallery{}, repo.ErrRepairAccess
	}
	info := auth.TokenInfoFromContext(ctx)
	data, _ := json.Marshal([]any{"photo", q, id, sha256.Sum256(image)})
	digest := sha256.Sum256(data)
	c := repo.RepairCommand{Principal: info.Extra["profile"].(connectedProfile).ID, Subject: info.UserID, Number: q.ID, Version: q.Version, RequestID: q.RequestID, Digest: digest[:], PhotoID: id, AllowAssignee: a.Work, AllowAdmin: a.Review}
	if image != nil {
		// Stage outside the ticket lock. Recheck authorization, revision and capacity in the transaction.
		actor := a.user
		if a.Review {
			actor.Role = "admin"
		}
		file := service.PhotoUpload{File: bytes.NewReader(image), Size: int64(len(image))}
		types, err := service.ValidatePhotoUpload(r.Event, actor, []service.PhotoUpload{file})
		if err != nil {
			return nil, gallery{}, err
		}
		c.PhotoKey = util.PhotoKey(q.ID, types[0])
		if err = util.Photos.Put(c.PhotoKey, types[0], file.File); err != nil {
			return nil, gallery{}, errors.New("could not upload photo")
		}
	}
	result, err := repo.ApplyRepair(ctx, c, nil)
	if c.PhotoKey != "" && (result.Replayed || err != nil && !result.CommitAttempted) {
		if cleanupErr := util.Photos.Delete(c.PhotoKey); cleanupErr != nil {
			util.Logger.Warn("photo staging cleanup failed")
		}
	}
	if err != nil {
		if errors.Is(err, repo.ErrConflict) || errors.Is(err, repo.ErrPhotoCapacity) || errors.Is(err, repo.ErrRepairAccess) || errors.Is(err, repo.ErrRequestReuse) {
			return nil, gallery{}, err
		}
		return nil, gallery{}, errors.New("photo change unconfirmed. Refresh the gallery")
	}
	if result.RemovedKey != "" {
		if err := util.Photos.Delete(result.RemovedKey); err != nil {
			util.Logger.Warn("detached photo cleanup failed")
		}
	}
	return showGallery(ctx, nil, q.eventID)
}
