package service

import (
	"errors"

	"github.com/nbtca/saturday/model"
	"github.com/nbtca/saturday/repo"
)

// CanViewEvent controls access to details beyond the public event projection.
func CanViewEvent(event model.Event, viewer model.Identity) bool {
	return viewer.Role == "admin" ||
		(viewer.Role == "member" && viewer.Id != "" && viewer.Id == event.AssigneeID) ||
		(viewer.ClientUserID != "" && viewer.ClientUserID == event.RequesterID)
}

// LookupViewer resolves existing links only. A member can also own client requests.
func LookupViewer(subject string) (model.Identity, error) {
	memberID, clientID, err := repo.FindAccountLinks(subject)
	if err != nil {
		return model.Identity{}, errors.New("account links unavailable")
	}
	// Local membership only confers assignment access, even for admins.
	viewer := model.Identity{Id: memberID, Role: "client", ClientUserID: clientID}
	if memberID != "" {
		viewer.Role = "member"
	}
	return viewer, nil
}

// CanContactAssignee checks the technician's current assignment. A reviewer
// without that assignment never receives a callback address.
func CanContactAssignee(e model.Event, viewer model.Identity) bool {
	return (viewer.Role == "member" || viewer.Role == "admin") && viewer.Id != "" && viewer.Id == e.AssigneeID &&
		(e.Status == "accepted" || e.Status == "committed")
}

type RepairContact struct {
	Channel string `json:"channel"`
	Value   string `json:"value"`
}

func PreferredContact(e model.Event) RepairContact {
	if e.QQ != "" && (e.ContactPreference == "qq" || e.Phone == "") {
		return RepairContact{"qq", e.QQ}
	}
	return RepairContact{"phone", e.Phone}
}

// RepairSummary exposes decisions without requiring clients to see hidden IDs.
func RepairSummary(e model.Event, viewer model.Identity) model.PublicEvent {
	result := model.CreatePublicEvent(e)
	result.IsOwner = viewer.ClientUserID != "" && viewer.ClientUserID == e.RequesterID
	worker := viewer.Id != "" && (viewer.Role == "member" || viewer.Role == "admin")
	result.IsAssignee = worker && viewer.Id == e.AssigneeID
	result.AvailableActions = []string{}
	add := func(actions ...string) { result.AvailableActions = append(result.AvailableActions, actions...) }
	switch e.Status {
	case "open":
		if worker {
			add("accept")
		}
		if result.IsOwner {
			add("update", "cancel")
		}
	case "accepted":
		if result.IsAssignee {
			add("commit", "drop")
		}
	case "committed":
		if result.IsAssignee {
			add("alterCommit")
		}
		if viewer.Role == "admin" {
			add("reject", "close")
		}
	}
	if e.Status == "accepted" || e.Status == "committed" {
		if result.IsAssignee || viewer.Role == "admin" {
			add("managePhotos")
		}
	}
	if result.IsOwner || CanContactAssignee(e, viewer) {
		add("viewContact")
	}
	if CanViewEvent(e, viewer) {
		add("viewDetail")
	}
	return result
}
