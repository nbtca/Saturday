package util

import (
	"net/http"

	"github.com/nbtca/saturday/model"
	"github.com/sirupsen/logrus"
)

const (
	Open      string = "open"
	Cancelled string = "cancelled"
	Accepted  string = "accepted"
	Committed string = "committed"
	Closed    string = "closed"
)

type Action string

const (
	Create      Action = "create"
	Accept      Action = "accept"
	Cancel      Action = "cancel"
	Drop        Action = "drop"
	Commit      Action = "commit"
	AlterCommit Action = "alterCommit"
	Reject      Action = "reject"
	Close       Action = "close"
	Update      Action = "update"
)

type customLogFunc func(*eventActionHandler) model.EventLog

type eventActionHandler struct {
	event       *model.Event
	actor       model.Identity
	action      Action
	role        []string
	prevStatus  string
	nextStatus  string
	Description string
	customLog   customLogFunc
}

var idLog customLogFunc = func(eh *eventActionHandler) model.EventLog {
	return eh.createEventLog(createEventLogArgs{
		Id: eh.actor.Id,
	})
}

var idAndDescriptionLog customLogFunc = func(eh *eventActionHandler) model.EventLog {
	return eh.createEventLog(createEventLogArgs{
		Id:          eh.actor.Id,
		Description: eh.Description,
	})
}

var eventActionMap map[Action]eventActionHandler = map[Action]eventActionHandler{
	Create: {
		action:     Create,
		role:       []string{"client"},
		prevStatus: "",
		nextStatus: Open,
	},
	Accept: {
		action:     Accept,
		role:       []string{"member", "admin"},
		prevStatus: Open,
		nextStatus: Accepted,
		customLog: func(eh *eventActionHandler) model.EventLog {
			eh.event.AssigneeID = eh.actor.Id
			return eh.createEventLog(createEventLogArgs{
				Id: eh.actor.Id,
			})
		},
	},
	Cancel: {
		action:     Cancel,
		role:       []string{"client_current"},
		prevStatus: Open,
		nextStatus: Cancelled,
	},
	Drop: {
		action:     Drop,
		role:       []string{"member_current"},
		prevStatus: Accepted,
		nextStatus: Open,
		customLog: func(eh *eventActionHandler) model.EventLog {
			eh.event.AssigneeID = ""
			return eh.createEventLog(createEventLogArgs{
				Id: eh.actor.Id,
			})
		},
	},
	Commit: {
		action:     Commit,
		role:       []string{"member_current"},
		prevStatus: Accepted,
		nextStatus: Committed,
		customLog:  idAndDescriptionLog,
	},
	AlterCommit: {
		action:     AlterCommit,
		role:       []string{"member_current"},
		prevStatus: Committed,
		nextStatus: Committed,
		customLog:  idAndDescriptionLog,
	},
	Reject: {
		action:     Reject,
		role:       []string{"admin"},
		prevStatus: Committed,
		nextStatus: Accepted,
		customLog:  idLog,
	},
	Close: {
		action:     Close,
		role:       []string{"admin"},
		prevStatus: Committed,
		nextStatus: Closed,
		customLog: func(eh *eventActionHandler) model.EventLog {
			eh.event.CloserID = eh.actor.Id
			return eh.createEventLog(createEventLogArgs{
				Id: eh.actor.Id,
			})
		},
	},
	Update: {
		action:     Update,
		prevStatus: Open,
		nextStatus: Open,
		role:       []string{"admin", "client_current"},
		customLog:  idLog,
	},
}

func MakeEventActionHandler(action Action, event *model.Event, identity model.Identity) *eventActionHandler {
	ans := &eventActionHandler{
		action:     eventActionMap[action].action,
		role:       eventActionMap[action].role,
		prevStatus: eventActionMap[action].prevStatus,
		nextStatus: eventActionMap[action].nextStatus,
		customLog:  eventActionMap[action].customLog,
		event:      event,
		actor:      identity,
	}
	return ans
}

// check if the action is valid
func (eh *eventActionHandler) ValidateAction() error {
	roles := []string{eh.actor.Role}
	if eh.actor.Id != "" && (eh.actor.Role == "admin" || eh.actor.Role == "member") && eh.actor.Id == eh.event.AssigneeID {
		roles = append(roles, "member_current")
	}
	if eh.actor.ClientUserID != "" && eh.actor.ClientUserID == eh.event.RequesterID {
		roles = append(roles, "client_current")
	}
	if len(eh.role) != 0 {
		exist := false
		for _, role := range roles {
			for _, r := range eh.role {
				if role == r {
					exist = true
					break
				}
			}
		}
		if !exist {
			Logger.Debugf("event action role not match, %s != %s", eh.actor.Role, eh.role)
			return MakeServiceError(http.StatusUnprocessableEntity).
				SetMessage("invalid role")
		}
	}
	if eh.prevStatus != eh.event.Status {
		Logger.Debugf("event status not match, %s != %s", eh.prevStatus, eh.event.Status)
		return MakeServiceError(http.StatusUnprocessableEntity).
			SetMessage("action not allowed")
	}
	return nil
}

type createEventLogArgs struct {
	Id          string
	Description string
}

func (eh *eventActionHandler) createEventLog(args createEventLogArgs) model.EventLog {
	return model.EventLog{
		EventId:     eh.event.EventId,
		FromStatus:  eh.prevStatus,
		ToStatus:    eh.nextStatus,
		Actor:       eh.actor,
		Action:      string(eh.action),
		ActorID:     args.Id,
		Description: args.Description,
		GmtCreate:   GetDate(),
	}
}

func (eh *eventActionHandler) Handle() model.EventLog {
	// set the next status
	eh.event.Status = eh.nextStatus
	var eventLog model.EventLog
	// create log
	if eh.customLog != nil {
		eventLog = eh.customLog(eh)
	} else {
		eventLog = eh.createEventLog(createEventLogArgs{})
	}

	Logger.WithFields(logrus.Fields{
		"event_id":   eventLog.EventId,
		"action":     eventLog.Action,
		"gmt_create": eventLog.GmtCreate,
	}).Info("new event action")

	return eventLog
}
