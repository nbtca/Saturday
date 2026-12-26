package repo

import (
	"database/sql"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"github.com/nbtca/saturday/model"
	"github.com/nbtca/saturday/util"

	"github.com/Masterminds/squirrel"
	"github.com/jmoiron/sqlx"
)

var eventFields = []string{"id", "number", "requester_id", "model", "phone", "qq", "contact_preference",
	"problem", "status", "size", "gmt_create", "gmt_modified", "github_issue_id", "github_issue_number"}

func repairSelect() squirrel.SelectBuilder {
	return sq.Select(eventFields...).Columns("coalesce(assignee_id::text,'') AS assignee_id", "coalesce(closer_id::text,'') AS closer_id").From("event_view")
}

var EventLogFields = []string{"event_log_id", "description", "gmt_create", "coalesce(actor_id::text,'') AS actor_id", "actor_role", "COALESCE(action::text,'') AS action"}

func getEventStatement() squirrel.SelectBuilder {
	prefixedMember := util.Prefixer("member", memberFields)
	prefixedAdmin := util.Prefixer("admin", memberFields)
	prefixedEvent := util.Prefixer("event", eventFields)
	// join columns
	fields := append(prefixedMember, append(prefixedAdmin, prefixedEvent...)...)
	fields = append(fields, `coalesce(e.assignee_id::text,'') AS "event.assignee_id"`, `coalesce(e.closer_id::text,'') AS "event.closer_id"`)

	// when column prefix is set, table must set with correspond alias(first letter of alias)
	// for example: when column prefix is "member", the table should be aliased to "m".
	return sq.Select(fields...).
		From("event_view as e").
		LeftJoin("member_view as m ON e.assignee_id=m.user_id").
		LeftJoin("member_view as a ON (e.closer_id=a.user_id)")
}

func getLogStatement() squirrel.SelectBuilder {
	return sq.Select(EventLogFields...).From("event_log_view").OrderBy("event_log_id")
}

func getPhotoStatement() squirrel.SelectBuilder {
	return sq.Select("p.photo_id", "e.number AS event_id", "p.object_key", "coalesce(p.uploader_id::text,'') AS uploader_id", "p.gmt_create").From("event_photo p").Join("event_view e ON e.id=p.event_id").OrderBy("photo_id")
}

type JoinEvent struct {
	Event  model.Event      `db:"event"`
	Member model.NullMember `db:"member"`
	Admin  model.NullMember `db:"admin"`
}

// TODO this need to be refactored...
func (je JoinEvent) ToEvent() model.Event {
	event := je.Event
	event.EventId = event.Number
	event.Member = je.Member.PublicMember()
	event.ClosedByMember = je.Admin.PublicMember()
	return event
}

var uuidPattern = regexp.MustCompile(`(?i)^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)

func eventKey(key string) (squirrel.Eq, error) {
	if number, err := strconv.ParseInt(key, 10, 64); err == nil {
		return squirrel.Eq{"number": number}, nil
	}
	if uuidPattern.MatchString(key) {
		return squirrel.Eq{"id": key}, nil
	}
	return nil, errors.New("expected a ticket number or UUID")
}

func GetEventByKey(key string) (model.Event, error) {
	condition, err := eventKey(key)
	if err != nil {
		return model.Event{}, err
	}
	return getEvent(condition)
}

func GetEventById(number int64) (model.Event, error) {
	return getEvent(squirrel.Eq{"number": number})
}

func GetEventByIssueId(issueId int64) (model.Event, error) {
	event, err := getEvent(squirrel.Eq{"github_issue_id": issueId})
	if errors.Is(err, sql.ErrNoRows) {
		return model.Event{}, nil
	}
	return event, err
}

func getEvent(condition squirrel.Eq) (model.Event, error) {
	query, args, _ := getEventStatement().Where(condition).ToSql()
	tx, err := db.Beginx()
	if err != nil {
		return model.Event{}, err
	}
	defer tx.Rollback()
	var row JoinEvent
	if err = tx.Get(&row, query, args...); err != nil {
		return model.Event{}, err
	}
	event := row.ToEvent()
	query, args, _ = getLogStatement().Where(squirrel.Eq{"event_id": event.ID}).ToSql()
	if err = tx.Select(&event.Logs, query, args...); err != nil {
		return model.Event{}, err
	}
	return event, tx.Commit()
}

type EventFilter struct {
	AssigneeID   string
	Viewer       model.Identity
	Query        string
	UpdatedSince string
	Offset       uint64
	Limit        uint64
	Status       []string
	Order        string
}

func filterEvents(stat squirrel.SelectBuilder, f EventFilter, conditions ...squirrel.Eq) squirrel.SelectBuilder {
	if f.Query != "" {
		stat = stat.Where("(strpos(lower(e.model),lower(?))>0 OR strpos(lower(e.problem),lower(?))>0)", f.Query, f.Query)
	}
	if f.UpdatedSince != "" {
		stat = stat.Where("e.gmt_modified >= ?::timestamptz", f.UpdatedSince)
	}
	if len(f.Status) > 0 {
		stat = stat.Where(squirrel.Eq{"e.status": f.Status})
	}
	if f.AssigneeID != "" {
		// Apply the same visibility policy to totals as to directory results.
		visible := directoryStatement(squirrel.Select("user_id").From("member_view"), f.Viewer)
		keys, params, _ := visible.ToSql()
		stat = stat.Where("e.assignee_id IN ("+keys+")", params...)
		stat = stat.Where(squirrel.Eq{"e.assignee_id": f.AssigneeID})
	}
	for _, condition := range conditions {
		stat = stat.Where(condition)
	}
	return stat
}

func getJoinEvents(f EventFilter, conditions ...squirrel.Eq) ([]JoinEvent, error) {
	stat := filterEvents(getEventStatement(), f, conditions...)
	order := "ASC"
	if strings.EqualFold(f.Order, "desc") {
		order = "DESC"
	} else if f.Order != "" && !strings.EqualFold(f.Order, "asc") {
		return nil, errors.New("invalid repair order")
	}
	getEventSql, getEventArgs, _ := stat.OrderBy("e.number " + order).Offset(f.Offset).Limit(f.Limit).ToSql()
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

func GetMemberEvents(f EventFilter, userID string) ([]model.Event, error) {
	return getEvents(f, squirrel.Eq{"e.assignee_id": userID})
}

func GetClientEvents(f EventFilter, clientUserID string) ([]model.Event, error) {
	return getEvents(f, squirrel.Eq{"e.requester_id": clientUserID})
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

func CountMemberEvents(f EventFilter, userID string) (int64, error) {
	return countEvents(f, squirrel.Eq{"e.assignee_id": userID})
}

func CountClientEvents(f EventFilter, clientUserID string) (int64, error) {
	return countEvents(f, squirrel.Eq{"e.requester_id": clientUserID})
}

func GetClosedEventsByTimeRange(f EventFilter, startTime, endTime string) ([]JoinEvent, error) {
	stat := getEventStatement().
		Where("e.gmt_create >= DATE(?)", startTime).
		Where("e.gmt_create < DATE(?) + INTERVAL '1 day'", endTime).
		Where("e.status = ?", util.Closed).
		Where("e.closer_id IS NOT NULL")
	getEventSql, getEventArgs, _ := stat.Offset(f.Offset).Limit(f.Limit).ToSql()
	joinEvent := []JoinEvent{}
	err := db.Select(&joinEvent, getEventSql, getEventArgs...)
	return joinEvent, err
}

func UpdateEventSize(eventId int64, size string) error {
	builder := sq.Update("event").Where("deleted_at IS NULL").
		Set("size", size).
		Where(squirrel.Eq{"number": eventId})
	sql, args, _ := builder.ToSql()
	_, err := db.Exec(sql, args...)
	return err
}

func UpdateEvent(event *model.Event, eventLog *model.EventLog) error {
	tx, err := db.Beginx()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err = updateEventTx(tx, event, eventLog); err != nil {
		return err
	}
	return tx.Commit()
}

func updateEventTx(tx *sqlx.Tx, event *model.Event, eventLog *model.EventLog) error {
	builder := sq.Update("event").
		Set("status", event.Status).
		Set("gmt_modified", squirrel.Expr("now()")).
		Set("model", event.Model).
		Set("phone", event.Phone).
		Set("qq", event.QQ).
		Set("contact_preference", event.ContactPreference).
		Set("problem", event.Problem).
		Set("size", event.Size).
		Set("assignee_id", squirrel.Expr("nullif(?,'')::uuid", event.AssigneeID)).
		Set("closer_id", squirrel.Expr("nullif(?,'')::uuid", event.CloserID))
	if event.GithubIssueId.Valid {
		builder = builder.Set("github_issue_id", event.GithubIssueId.Int64)
	}
	if event.GithubIssueNumber.Valid {
		builder = builder.Set("github_issue_number", event.GithubIssueNumber.Int64)
	}

	query, args, err := builder.Where(squirrel.Eq{"id": event.ID, "deleted_at": nil, "status": eventLog.FromStatus}).Suffix("RETURNING gmt_modified").ToSql()
	if err != nil {
		return err
	}
	if err = tx.QueryRow(query, args...).Scan(&event.GmtModified); err != nil {
		return err
	}
	if err = insertEventLog(tx, event, eventLog); err != nil {
		return err
	}
	return nil
}

func CreateEvent(event *model.Event, log *model.EventLog) error {
	tx, err := db.Beginx()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err = createEventTx(tx, event, log); err != nil {
		return err
	}
	return tx.Commit()
}

func createEventTx(tx *sqlx.Tx, event *model.Event, log *model.EventLog) error {
	err := tx.QueryRow(`INSERT INTO event(requester_id,model,phone,qq,contact_preference,problem,assignee_id,closer_id,status,gmt_create,gmt_modified)
 VALUES($1,$2,$3,$4,$5,$6,nullif($7,'')::uuid,nullif($8,'')::uuid,$9,now(),now()) RETURNING id,number,gmt_create,gmt_modified`,
		event.RequesterID, event.Model, event.Phone, event.QQ, event.ContactPreference, event.Problem, event.AssigneeID, event.CloserID, event.Status).
		Scan(&event.ID, &event.Number, &event.GmtCreate, &event.GmtModified)
	if err != nil {
		return err
	}
	event.EventId = event.Number
	if err = insertEventLog(tx, event, log); err != nil {
		return err
	}
	return nil
}

func insertEventLog(tx *sqlx.Tx, event *model.Event, log *model.EventLog) error {
	log.EventId = event.Number
	// Record the capacity used for this action even for dual-role accounts.
	actor := log.Actor
	switch {
	case (log.Action == "create" || log.Action == "cancel" || log.Action == "update") && actor.ClientUserID != "" && actor.ClientUserID == event.RequesterID:
		log.ActorID, log.ActorRole = actor.ClientUserID, "client"
	case actor.Role == "admin" || actor.Role == "member":
		log.ActorID, log.ActorRole = actor.Id, actor.Role
	case actor.Role == "system":
		log.ActorID, log.ActorRole = "", "system"
	default:
		return fmt.Errorf("missing event actor")
	}
	return tx.QueryRow(`INSERT INTO event_log(event_id,action,description,gmt_create,from_status,to_status,actor_id,actor_role)
 VALUES($1,$2,$3,now(),NULLIF($4,'')::event_status_type,NULLIF($5,'')::event_status_type,
 NULLIF($6,'')::uuid,$7) RETURNING event_log_id,gmt_create`,
		event.ID, log.Action, log.Description, log.FromStatus, log.ToStatus, log.ActorID, log.ActorRole).
		Scan(&log.EventLogId, &log.GmtCreate)
}

// SetEventDeleted changes visibility without changing the repair lifecycle.
func SetEventDeleted(key, adminID string, deleted bool) error {
	condition, err := eventKey(key)
	if err != nil {
		return err
	}
	builder := sq.Update("event").Where(condition)
	action := "restore"
	if deleted {
		action = "delete"
		builder = builder.Set("deleted_at", squirrel.Expr("now()")).Where("deleted_at IS NULL")
	} else {
		builder = builder.Set("deleted_at", nil).Where("deleted_at IS NOT NULL")
	}
	query, args, err := builder.Suffix("RETURNING id,number,coalesce(status::text,'')").ToSql()
	if err != nil {
		return err
	}
	tx, err := db.Beginx()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var event model.Event
	if err = tx.QueryRow(query, args...).Scan(&event.ID, &event.Number, &event.Status); err != nil {
		return err
	}
	log := model.EventLog{
		Action: action, Actor: model.Identity{Role: "admin", Id: adminID},
		FromStatus: event.Status, ToStatus: event.Status,
	}
	if err = insertEventLog(tx, &event, &log); err != nil {
		return err
	}
	return tx.Commit()
}

func GetEventPhotos(eventId int64) ([]model.EventPhoto, error) {
	sql, args, _ := getPhotoStatement().Where(squirrel.Eq{"number": eventId}).ToSql()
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
	if _, err := tx.Exec("SELECT 1 FROM event WHERE number = $1 AND deleted_at IS NULL FOR UPDATE", eventId); err != nil {
		return err
	}
	var current struct {
		ID     string `db:"id"`
		Status string `db:"status"`
		Count  int    `db:"count"`
	}
	if err := tx.Get(&current, "SELECT id,status, (SELECT count(*) FROM event_photo WHERE event_id = e.id) AS count FROM event_view e WHERE number = $1", eventId); err != nil {
		return err
	}
	if err := check(current.Status, current.Count); err != nil {
		return err
	}
	insert := sq.Insert("event_photo").Columns("event_id", "object_key", "gmt_create", "uploader_id")
	for _, p := range photos {
		insert = insert.Values(current.ID, p.ObjectKey, p.GmtCreate, squirrel.Expr("nullif(?,'')::uuid", p.UploaderID))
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
	if _, err := tx.Exec("SELECT 1 FROM event WHERE number = $1 AND deleted_at IS NULL FOR UPDATE", eventId); err != nil {
		return "", err
	}
	var status string
	if err := tx.Get(&status, "SELECT status FROM event_view WHERE number = $1", eventId); err != nil {
		return "", err
	}
	if err := check(status); err != nil {
		return "", err
	}
	var key string
	err = tx.Get(&key, "DELETE FROM event_photo WHERE photo_id = $1 AND event_id = (SELECT id FROM event_view WHERE number=$2) RETURNING object_key", photoId, eventId)
	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrPhotoNotFound
	}
	if err != nil {
		return "", err
	}
	return key, tx.Commit()
}
