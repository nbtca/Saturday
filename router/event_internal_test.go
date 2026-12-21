package router

import (
	"testing"

	"github.com/nbtca/saturday/middleware"
	"github.com/nbtca/saturday/model"
)

func TestCanViewEvent(t *testing.T) {
	assigned := model.Event{AssigneeID: "2333333333", RequesterID: "owner"}
	open := model.Event{AssigneeID: "", RequesterID: "owner"}
	tests := []struct {
		name         string
		event        model.Event
		auth         middleware.AuthContext
		clientUserID string
		want         bool
	}{
		{"assigned member", assigned, middleware.AuthContext{ID: "2333333333", Role: "member"}, "other", true},
		{"other member", assigned, middleware.AuthContext{ID: "1111111111", Role: "member"}, "other", false},
		{"admin", assigned, middleware.AuthContext{ID: "1111111111", Role: "admin"}, "other", true},
		{"owning client", assigned, middleware.AuthContext{}, "owner", true},
		{"other client on open event", open, middleware.AuthContext{}, "other", false},
		{"other client on assigned event", assigned, middleware.AuthContext{}, "other", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := canViewEvent(tt.event, &tt.auth, tt.clientUserID); got != tt.want {
				t.Errorf("canViewEvent() = %v, want %v", got, tt.want)
			}
		})
	}
}
