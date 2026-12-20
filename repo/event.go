package repo

import (
	"database/sql"
	"errors"

	"github.com/nbtca/saturday/model"
	"github.com/nbtca/saturday/util"

	"github.com/Masterminds/squirrel"
	"github.com/jmoiron/sqlx"
)

var eventFields = []string{"event_id", "client_id", "model", "phone", "qq", "contact_preference",
	"problem", "member_id", "closed_by", "status", "size", "gmt_create", "gmt_modified", "status", "github_issue_id", "github_issue_number"}

var EventLogFields = []string{"event_log_id", "description", "gmt_create", "member_id", "action"}

func getEventStatement() squirrel.SelectBuilder {
	prefixedMember := util.Prefixer("member", memberFields)
	prefixedAdmin := util.Prefixer("admin", memberFields)
	prefixedEvent := util.Prefixer("event", eventFields)
	// join columns
	fields := append(prefixedMember, append(prefixedAdmin, prefixedEvent...)...)

	// when column prefix is set, table must set with correspond alias(first letter of alias)
	// for example: when column prefix is "member", the table should be aliased to "m".
	return sq.Select(fields...).
		From("event_view as e").
		LeftJoin("member_view as m USING (member_id)").
		LeftJoin("member_view as a ON (e.closed_by=a.member_id)")
}

func getLogStatement() squirrel.SelectBuilder {
	return sq.Select(EventLogFields...).From("event_log_view")
}

func getPhotoStatement() squirrel.SelectBuilder {
	return sq.Select("photo_id", "event_id", "object_key", "member_id", "gmt_create").From("event_photo").OrderBy("photo_id")
}

/*
when a struct contains sub struct, the struct's field has the db tag of "struct'dbTag.subStruct.dbTag"
for example: the db tag here for event is event, the db tag for mode.Event has field "EventId" with db tag "event_id"
therefore the JoinEvent.Event.EventId has db tag of event.event_id.
*/
type JoinEvent struct {
	Event  model.Event      `db:"event"`
	Member model.NullMember `db:"member"`
	Admin  model.NullMember `db:"admin"`
}

// TODO this need to be refactored...
func (je JoinEvent) ToEvent() model.Event {
	event := je.Event
	event.Member = je.Member.PublicMember()
	event.ClosedByMember = je.Admin.PublicMember()
	return event
}

func GetEventById(id int64) (model.Event, error) {
	getEventSql, getEventArgs, _ := getEventStatement().Where(squirrel.Eq{"event_id": id}).ToSql()
	getLogSql, getLogArgs, _ := getLogStatement().Where(squirrel.Eq{"event_id": id}).ToSql()
	conn, err := db.Beginx()
	if err != nil {
		return model.Event{}, err
	}
	defer conn.Rollback()
	joinEvent := JoinEvent{}
	if err := conn.Get(&joinEvent, getEventSql, getEventArgs...); err != nil {
		return model.Event{}, err
	}

	event := joinEvent.ToEvent()
	if err = conn.Select(&event.Logs, getLogSql, getLogArgs...); err != nil {
		return model.Event{}, err
	}
	if err = conn.Commit(); err != nil {
		return model.Event{}, err
	}
	return event, nil
}

func GetEventByIssueId(issueId int64) (model.Event, error) {
	getEventSql, getEventArgs, _ := getEventStatement().Where(squirrel.Eq{"github_issue_id": issueId}).ToSql()
	conn, err := db.Beginx()
	if err != nil {
		return model.Event{}, err
	}
	joinEvent := JoinEvent{}
	if err := conn.Get(&joinEvent, getEventSql, getEventArgs...); err != nil {
		if err == sql.ErrNoRows {
			return model.Event{}, nil
		}
		conn.Rollback()
		return model.Event{}, err
	}
	getLogSql, getLogArgs, _ := getLogStatement().Where(squirrel.Eq{"event_id": joinEvent.Event.EventId}).ToSql()
	defer conn.Rollback()
	event := joinEvent.ToEvent()
	if err = conn.Select(&event.Logs, getLogSql, getLogArgs...); err != nil {
		return model.Event{}, err
	}
	if err = conn.Commit(); err != nil {
		return model.Event{}, err
	}
	return event, nil
}

type EventFilter struct {
	Offset   uint64
	Limit    uint64
	Status   []string
	Order    string
	MemberId string
}

func filterEvents(stat squirrel.SelectBuilder, f EventFilter, conditions ...squirrel.Eq) squirrel.SelectBuilder {
	if len(f.Status) > 0 {
		stat = stat.Where(squirrel.Eq{"e.status": f.Status})
	}
	if f.MemberId != "" {
		stat = stat.Where(squirrel.Eq{"e.member_id": f.MemberId})
	}
	for _, condition := range conditions {
		stat = stat.Where(condition)
	}
	return stat
}

func getJoinEvents(f EventFilter, conditions ...squirrel.Eq) ([]JoinEvent, error) {
	stat := filterEvents(getEventStatement(), f, conditions...)
	getEventSql, getEventArgs, _ := stat.OrderBy("e.event_id " + f.Order).Offset(f.Offset).Limit(f.Limit).ToSql()
	joinEvent := []JoinEvent{}
	err := db.Select(&joinEvent, getEventSql, getEventArgs...)
	return joinEvent, err
}

func getEvents(f EventFilter, conditions ...squirrel.Eq) ([]model.Event, error) {
	joinEvent, err := getJoinEvents(f, conditions...)
	if err != nil {
		return []model.Event{}, err
	}
	events := make([]model.Event, len(joinEvent))
	for i, v := range joinEvent {
		events[i] = v.ToEvent()
	}
	return events, nil
}

func GetEvents(f EventFilter) ([]model.Event, error) {
	return getEvents(f)
}

func GetMemberEvents(f EventFilter, memberId string) ([]model.Event, error) {
	return getEvents(f, squirrel.Eq{"e.member_id": memberId})
}

func GetClientEvents(f EventFilter, clientId int64) ([]model.Event, error) {
	return getEvents(f, squirrel.Eq{"e.client_id": clientId})
}

func countEvents(f EventFilter, conditions ...squirrel.Eq) (int64, error) {
	stat := filterEvents(sq.Select("COUNT(*)").From("event_view as e"), f, conditions...)
	sql, args, _ := stat.ToSql()
	var count int64
	err := db.Get(&count, sql, args...)
	return count, err
}

func CountEvents(f EventFilter) (int64, error) {
	return countEvents(f)
}

func CountMemberEvents(f EventFilter, memberId string) (int64, error) {
	return countEvents(f, squirrel.Eq{"e.member_id": memberId})
}

func CountClientEvents(f EventFilter, clientId int64) (int64, error) {
	return countEvents(f, squirrel.Eq{"e.client_id": clientId})
}

func GetClosedEventsByTimeRange(f EventFilter, startTime, endTime string) ([]JoinEvent, error) {
	stat := getEventStatement().
		Where("e.gmt_create >= DATE(?)", startTime).
		Where("e.gmt_create < DATE(?) + INTERVAL '1 day'", endTime).
		Where("e.status = ?", util.Closed).
		Where("e.closed_by != ''")
	getEventSql, getEventArgs, _ := stat.Offset(f.Offset).Limit(f.Limit).ToSql()
	joinEvent := []JoinEvent{}
	err := db.Select(&joinEvent, getEventSql, getEventArgs...)
	return joinEvent, err
}

func UpdateEventSize(eventId int64, size string) error {
	builder := sq.Update("event").
		Set("size", size).
		Where(squirrel.Eq{"event_id": eventId})
	sql, args, _ := builder.ToSql()
	_, err := db.Exec(sql, args...)
	return err
}

func UpdateEvent(event *model.Event, eventLog *model.EventLog, actor model.Identity) error {
	builder := sq.Update("event").
		Set("model", event.Model).
		Set("phone", event.Phone).
		Set("qq", event.QQ).
		Set("contact_preference", event.ContactPreference).
		Set("problem", event.Problem).
		Set("size", event.Size).
		Set("assignee_id", squirrel.Expr("member_uuid(?)", event.MemberId)).
		Set("closer_id", squirrel.Expr("member_uuid(?)", event.ClosedBy))
	if event.GithubIssueId.Valid {
		builder = builder.Set("github_issue_id", event.GithubIssueId.Int64)
	}
	if event.GithubIssueNumber.Valid {
		builder = builder.Set("github_issue_number", event.GithubIssueNumber.Int64)
	}

	sql, args, _ := builder.Where(squirrel.Eq{"event_id": event.EventId}).ToSql()
	conn, err := db.Beginx()
	if err != nil {
		return err
	}
	defer conn.Rollback()
	if _, err = conn.Exec(sql, args...); err != nil {
		return err
	}
	if _, err = SetEventStatus(event.EventId, event.Status, conn); err != nil {
		return err
	}
	if err = CreateEventLog(eventLog, actor, conn); err != nil {
		return err
	}
	if err = conn.Commit(); err != nil {
		return err
	}
	return nil
}

func CreateEvent(event *model.Event) error {
	event.GmtCreate = util.GetDate()
	event.GmtModified = util.GetDate()
	createEventSql, args, _ := sq.Insert("event").Columns(
		"requester_id", "model", "phone", "qq",
		"contact_preference", "problem", "assignee_id", "closer_id",
		"gmt_create", "gmt_modified").Values(
		squirrel.Expr("(SELECT user_id FROM client_profile WHERE client_id=?)", event.ClientId), event.Model, event.Phone, event.QQ,
		event.ContactPreference, event.Problem, squirrel.Expr("member_uuid(?)", event.MemberId), squirrel.Expr("member_uuid(?)", event.ClosedBy),
		event.GmtCreate, event.GmtModified).ToSql()
	conn, err := db.Beginx()
	if err != nil {
		return err
	}
	defer conn.Rollback()
	var id int64
	err = conn.QueryRow(createEventSql+"RETURNING event_id", args...).Scan(&id)
	// res, err := conn.Exec(createEventSql, args...)
	if err != nil {
		return err
	}
	event.EventId = id
	if err = conn.Commit(); err != nil {
		return err

	}
	return nil
}

func CreateEventLog(eventLog *model.EventLog, actor model.Identity, conn *sqlx.Tx) error {
	// The old log field can be empty or numeric in either namespace.
	// Use the authenticated actor, never guess from the string.
	var member, client any
	if actor.Role == "member" || actor.Role == "admin" {
		member = squirrel.Expr("member_uuid(?)", actor.Id)
	} else if actor.ClientId != 0 {
		client = squirrel.Expr("(SELECT user_id FROM client_profile WHERE client_id=?)", actor.ClientId)
	}
	sql, args, _ := sq.Insert("event_log").Columns("event_id", "description", "member_id", "gmt_create", "actor_member_id", "actor_client_id").
		Values(eventLog.EventId, eventLog.Description, eventLog.MemberId, util.GetDate(), member, client).ToSql()
	var eventLogId int64
	err := conn.QueryRow(sql+"RETURNING event_log_id", args...).Scan(&eventLogId)
	if err != nil {
		return err
	}
	eventLog.EventLogId = eventLogId
	err = SetEventAction(eventLogId, eventLog.Action, conn)
	if err != nil {
		return err
	}
	return nil
}

func ExistEventAction(action string) (bool, error) {
	var count int
	sql, args, _ := sq.Select("count(*) as count").From("event_action").Where(squirrel.Eq{"action": action}).ToSql()
	err := db.Get(&count, sql, args...)
	if err != nil {
		return false, err
	}
	if count == 0 {
		return false, nil
	}
	return true, nil
}

func SetEventAction(eventLogId int64, action string, conn *sqlx.Tx) error {
	sql := `INSERT INTO event_event_action_relation VALUES (?,(
		SELECT event_action_id FROM event_action WHERE action=?))
		ON DUPLICATE KEY UPDATE event_action_id=(
		SELECT event_action_id FROM event_action WHERE action= ? )`
	if db.DriverName() == "pqHooked" || db.DriverName() == "postgres" {
		sql = `INSERT INTO event_event_action_relation VALUES ($1,(
		SELECT event_action_id FROM event_action WHERE action=$2))
		ON CONFLICT (event_log_id) DO UPDATE SET event_action_id=(
		SELECT event_action_id FROM event_action WHERE action=$3 )`
	}
	_, err := conn.Exec(db.Rebind(sql), eventLogId, action, action)
	return err
}

func ExistEventStatus(status string) (bool, error) {
	var count int
	err := db.Get(&count, "SELECT count(*) as count FROM event_status where status = ?", status)
	if err != nil {
		return false, err
	}
	if count == 0 {
		return false, nil
	}
	return true, nil
}

func SetEventStatus(eventId int64, status string, conn *sqlx.Tx) (sql.Result, error) {
	sql := `INSERT INTO event_event_status_relation (event_id, event_status_id)
	VALUES (?, (Select event_status_id from event_status where status = ?))
	ON DUPLICATE KEY UPDATE event_status_id=(SELECT event_status_id FROM event_status WHERE status=?)`

	if db.DriverName() == "pqHooked" || db.DriverName() == "postgres" {
		sql = `INSERT INTO event_event_status_relation (event_id, event_status_id)
		VALUES ($1, (Select event_status_id from event_status where status = $2))
		ON CONFLICT (event_id) DO UPDATE SET event_status_id=(SELECT event_status_id FROM event_status WHERE status=$3)`
	}

	return conn.Exec(db.Rebind(sql), eventId, status, status)
}

func GetEventClientId(eventId int64) (int64, error) {
	var clientId int64
	sql, args, _ := sq.Select("client_id").From("event_view").Where(squirrel.Eq{"event_id": eventId}).ToSql()
	err := db.Get(&clientId, sql, args...)
	if err != nil {
		return 0, err
	}
	return clientId, nil
}

func GetEventPhotos(eventId int64) ([]model.EventPhoto, error) {
	sql, args, _ := getPhotoStatement().Where(squirrel.Eq{"event_id": eventId}).ToSql()
	photos := []model.EventPhoto{}
	err := db.Select(&photos, sql, args...)
	return photos, err
}

func CreateEventPhotos(eventId int64, photos []model.EventPhoto, check func(status string, count int) error) error {
	tx, err := db.Beginx()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.Exec("SELECT 1 FROM event WHERE event_id = $1 FOR UPDATE", eventId); err != nil {
		return err
	}
	var current struct {
		Status string `db:"status"`
		Count  int    `db:"count"`
	}
	if err := tx.Get(&current, "SELECT status, (SELECT count(*) FROM event_photo WHERE event_id = $1) AS count FROM event_view WHERE event_id = $1", eventId); err != nil {
		return err
	}
	if err := check(current.Status, current.Count); err != nil {
		return err
	}
	insert := sq.Insert("event_photo").Columns("event_id", "object_key", "member_id", "gmt_create", "uploader_id")
	for _, p := range photos {
		insert = insert.Values(eventId, p.ObjectKey, p.MemberId, p.GmtCreate, squirrel.Expr("member_uuid(?)", p.MemberId))
	}
	sql, args, err := insert.ToSql()
	if err != nil {
		return err
	}
	if _, err := tx.Exec(sql, args...); err != nil {
		return err
	}
	return tx.Commit()
}

var ErrPhotoNotFound = errors.New("photo not found")

func DeleteEventPhoto(eventId, photoId int64, check func(status string) error) (string, error) {
	tx, err := db.Beginx()
	if err != nil {
		return "", err
	}
	defer tx.Rollback()
	if _, err := tx.Exec("SELECT 1 FROM event WHERE event_id = $1 FOR UPDATE", eventId); err != nil {
		return "", err
	}
	var status string
	if err := tx.Get(&status, "SELECT status FROM event_view WHERE event_id = $1", eventId); err != nil {
		return "", err
	}
	if err := check(status); err != nil {
		return "", err
	}
	var key string
	err = tx.Get(&key, "DELETE FROM event_photo WHERE photo_id = $1 AND event_id = $2 RETURNING object_key", photoId, eventId)
	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrPhotoNotFound
	}
	if err != nil {
		return "", err
	}
	return key, tx.Commit()
}
