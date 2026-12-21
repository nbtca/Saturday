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
