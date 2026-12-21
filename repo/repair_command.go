package repo

import (
	"bytes"
	"context"
	"database/sql"
	"errors"

	"github.com/nbtca/saturday/model"
	"github.com/nbtca/saturday/util"
)

// RepairSnapshot loads a coherent revision, including the work reviewed at that revision.
type RepairSnapshot struct {
	Event    model.Event
	Version  int64
	Feedback map[int64]string
}

func ReadRepair(ctx context.Context, number int64, work bool) (RepairSnapshot, error) {
	var r RepairSnapshot
	tx, err := db.BeginTxx(ctx, &sql.TxOptions{Isolation: sql.LevelRepeatableRead, ReadOnly: true})
	if err != nil {
		return r, err
	}
	defer tx.Rollback()
	if err = tx.Get(&r.Version, "SELECT revision FROM event WHERE number=$1 AND deleted_at IS NULL", number); err != nil {
		return r, err
	}
	query, args, _ := sq.Select(eventFields...).From("event_view").Where("number=?", number).ToSql()
	if err = tx.Get(&r.Event, query, args...); err != nil {
		return r, err
	}
	r.Event.EventId = number
	query, args, _ = getLogStatement().Where("event_id=?", r.Event.ID).ToSql()
	if err = tx.Select(&r.Event.Logs, query, args...); err != nil {
		return r, err
	}
	if work {
		var notes []struct {
			LogID  int64 `db:"log_id"`
			Reason string
		}
		if err = tx.Select(&notes, "SELECT log_id,reason FROM repair_feedback JOIN event_log ON event_log_id=log_id WHERE event_id=$1", r.Event.ID); err != nil {
			return r, err
		}
		r.Feedback = map[int64]string{}
		for _, n := range notes {
			r.Feedback[n.LogID] = n.Reason
		}
		query, args, _ = getPhotoStatement().Where("e.number=?", number).ToSql()
		if err = tx.Select(&r.Event.Photos, query, args...); err != nil {
			return r, err
		}
	}
	return r, tx.Commit()
}

var ErrPhotoCapacity = errors.New("this repair already has 20 photos")
var ErrConflict = errors.New("repair changed, refresh with get_event and review the current state")
var ErrRequestReuse = errors.New("requestId already used for different inputs")
var ErrRepairAccess = errors.New("repair unavailable or action not permitted for this account")

type RepairCommand struct {
	Principal, Subject, RequestID string
	Digest                        []byte
	Number, Version               int64
	Action                        util.Action
	Reason                        string
	PhotoKey                      string
	PhotoID                       int64
	AllowAssignee, AllowAdmin     bool
}
type RepairChange struct {
	Event           model.Event
	Log             model.EventLog
	Replayed        bool
	RemovedKey      string
	CommitAttempted bool
}

// ApplyRepair serializes duplicate requests before resolving account links. The receipt,
// state transition and private feedback commit together or all roll back.
func ApplyRepair(ctx context.Context, c RepairCommand, prepare func(*model.Event, model.Identity) (model.EventLog, error)) (RepairChange, error) {
	var result RepairChange
	tx, err := db.BeginTxx(ctx, nil)
	if err != nil {
		return result, err
	}
	defer tx.Rollback()
	if _, err = tx.Exec("SELECT pg_advisory_xact_lock(hashtextextended($1,1))", c.Principal+c.RequestID); err != nil {
		return result, err
	}
	var digest []byte
	err = tx.QueryRow("SELECT digest,number FROM repair_receipt JOIN event ON ticket=id WHERE principal=$1 AND request_id=$2", c.Principal, c.RequestID).Scan(&digest, &result.Event.EventId)
	if err == nil {
		if !bytes.Equal(digest, c.Digest) {
			return result, ErrRequestReuse
		}
		result.Replayed = true
		return result, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return result, err
	}
	actor := model.Identity{Role: "client"}
	switch c.Action {
	case util.Create:
		err = tx.QueryRow(`INSERT INTO client_profile(user_id,gmt_create,gmt_modified) VALUES(account_for($1),now(),now())
 ON CONFLICT(user_id) DO UPDATE SET user_id=excluded.user_id RETURNING client_id`, c.Subject).Scan(&actor.ClientId)
		result.Event.ClientId = actor.ClientId
	case util.Cancel, util.Update:
		err = tx.QueryRow("SELECT client_id FROM client_profile c JOIN users u ON u.id=c.user_id WHERE u.logto_id=$1 FOR SHARE", c.Subject).Scan(&actor.ClientId)
	default:
		err = tx.QueryRow(`SELECT p.student_id,u.alias,r.role FROM users u JOIN member_profile p ON u.id=p.user_id JOIN user_role ur USING(user_id) JOIN role r USING(role_id)
 WHERE u.logto_id=$1 AND p.deleted_at IS NULL AND r.role IN ('admin','member') FOR SHARE`, c.Subject).Scan(&actor.Id, &actor.Member.Alias, &actor.Role)
	}
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return result, ErrRepairAccess
		}
		return result, err
	}
	if c.Action != util.Create {
		var version int64
		if err = tx.Get(&version, "SELECT revision FROM event WHERE number=$1 AND deleted_at IS NULL FOR UPDATE", c.Number); err != nil {
			return result, ErrRepairAccess
		}
		if version != c.Version {
			return result, ErrConflict
		}
		query, args, _ := sq.Select(eventFields...).From("event_view").Where("number=?", c.Number).ToSql()
		if err = tx.Get(&result.Event, query, args...); err != nil {
			return result, err
		}
		result.Event.EventId = c.Number
	}
	if c.PhotoKey != "" || c.PhotoID > 0 {
		e := result.Event
		if !(c.AllowAdmin && actor.Role == "admin" || c.AllowAssignee && actor.Id != "" && e.MemberId == actor.Id) || e.Status != util.Accepted && e.Status != util.Committed {
			return result, ErrRepairAccess
		}
		if c.PhotoKey != "" {
			var count int
			if err = tx.Get(&count, "SELECT COUNT(*) FROM event_photo WHERE event_id=$1", e.ID); err != nil {
				return result, err
			}
			if count >= 20 {
				return result, ErrPhotoCapacity
			}
			_, err = tx.Exec("INSERT INTO event_photo(event_id,object_key,member_id,gmt_create,uploader_id) VALUES($1,$2,$3,now(),member_uuid($3))", e.ID, c.PhotoKey, actor.Id)
		} else {
			err = tx.Get(&result.RemovedKey, "DELETE FROM event_photo WHERE photo_id=$1 AND event_id=$2 RETURNING object_key", c.PhotoID, e.ID)
			if errors.Is(err, sql.ErrNoRows) {
				return result, ErrRepairAccess
			}
		}
		if err != nil {
			return result, err
		}
	} else {
		result.Log, err = prepare(&result.Event, actor)
		if err != nil {
			return result, err
		}
		if c.Action == util.Create {
			err = createEventTx(tx, &result.Event, &result.Log)
		} else {
			err = updateEventTx(tx, &result.Event, &result.Log)
		}
		if err != nil {
			return result, err
		}
	}
	if c.Reason != "" {
		if _, err = tx.Exec("INSERT INTO repair_feedback(log_id,reason) VALUES($1,$2)", result.Log.EventLogId, c.Reason); err != nil {
			return result, err
		}
	}
	if _, err = tx.Exec("INSERT INTO repair_receipt VALUES($1,$2,$3,$4)", c.Principal, c.RequestID, c.Digest, result.Event.ID); err != nil {
		return result, err
	}
	result.CommitAttempted = true
	return result, tx.Commit()
}

func LinkRepairIssue(e model.Event) error {
	_, err := db.Exec("UPDATE event SET github_issue_id=$1,github_issue_number=$2 WHERE id=$3 AND github_issue_id IS NULL", e.GithubIssueId, e.GithubIssueNumber, e.ID)
	return err
}
