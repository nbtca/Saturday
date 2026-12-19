package service

import (
	"errors"

	"github.com/nbtca/saturday/model"
	"github.com/nbtca/saturday/repo"
)

// CanViewEvent controls access to details beyond the public event projection.
func CanViewEvent(event model.Event, viewer model.Identity) bool {
	return viewer.Role == "admin" ||
		(viewer.Role == "member" && viewer.Id != "" && viewer.Id == event.MemberId) ||
		(viewer.ClientId > 0 && viewer.ClientId == event.ClientId)
}

// LookupViewer resolves existing links only. A member can also own client requests.
func LookupViewer(subject, role string) (model.Identity, error) {
	memberID, clientID, err := repo.FindAccountLinks(subject)
	if err != nil {
		return model.Identity{}, errors.New("account links unavailable")
	}
	viewer := model.Identity{Role: role, ClientId: clientID}
	if role == "admin" || role == "member" {
		if memberID == "" {
			return model.Identity{}, errors.New("member account unavailable")
		}
		viewer.Id = memberID
	}
	return viewer, nil
}
