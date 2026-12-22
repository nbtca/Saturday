package repo

import (
	"context"
	"database/sql"
	"time"
)

type RepairFilter struct {
	Recipient  string `json:"-"`
	Name       string
	EventID    int64  `db:"event_id"`
	AssigneeID string `db:"assignee_id" json:"MemberID"` // Keep the internal digest format for existing private cursors.
	Status     string
}

type RepairOccurrence struct {
	RepairFilter
	Position   int64
	OccurredAt time.Time `db:"occurred_at"`
}

func LatestRepairPosition(ctx context.Context) (int64, error) {
	var pos int64
	err := db.GetContext(ctx, &pos, "SELECT COALESCE(MAX(position),0) FROM repair_journal")
	return pos, err
}

func RepairOccurrences(ctx context.Context, f RepairFilter, after, through int64, limit int) ([]RepairOccurrence, error) {
	var rows []RepairOccurrence
	if f.Recipient != "" {
		err := db.SelectContext(ctx, &rows, `SELECT j.position,j.name,j.event_number AS event_id,coalesce(j.assignee_id::text,'') AS assignee_id,j.status,j.occurred_at
 FROM repair_journal j JOIN event e ON j.event_id=e.id
 JOIN users u ON u.id=split_part($1,':',1)::uuid
 LEFT JOIN member_profile p ON p.user_id=u.id AND p.deleted_at IS NULL
 LEFT JOIN user_role ur ON ur.user_id=p.user_id LEFT JOIN role r USING(role_id)
 WHERE e.deleted_at IS NULL AND j.name=$2 AND j.position>$3 AND j.position<=$4
 AND ($5::bigint=0 OR j.event_number=$5) AND ($6::text='' OR j.status=$6)
 AND encode(sha256(convert_to(u.logto_id,'UTF8')),'hex')=split_part($1,':',2)
 AND CASE j.name
 WHEN 'repair.review_ready' THEN r.role='admin'
 WHEN 'repair.request_updated' THEN j.recipient=u.id AND e.requester_id=u.id
 WHEN 'repair.reviewed' THEN j.recipient=u.id AND r.role IN ('member','admin') AND e.assignee_id=u.id
 WHEN 'repair.assignment_changed' THEN j.recipient=u.id AND r.role IN ('member','admin') AND (j.status='lost' OR e.assignee_id=u.id)
 ELSE false END
 ORDER BY j.position LIMIT $7`, f.Recipient, f.Name, after, through, f.EventID, f.Status, limit)
		return rows, err
	}
	if f.Name != "repair.created" && f.Name != "repair.assigned" && f.Name != "repair.status_changed" {
		return nil, sql.ErrNoRows
	}
	err := db.SelectContext(ctx, &rows, `SELECT position, name, event_number AS event_id, coalesce(assignee_id::text,'') AS assignee_id, status, occurred_at FROM repair_journal j
 WHERE EXISTS (SELECT FROM event_view e WHERE e.id=j.event_id) AND name=$1 AND position>$2 AND position<=$3
 AND ($4::bigint=0 OR event_number=$4) AND ($5::text='' OR assignee_id=nullif($5,'')::uuid)
 AND (name<>'repair.assigned' OR EXISTS (SELECT FROM member_view m WHERE m.user_id=j.assignee_id AND m.visibility='public' AND m.deleted_at IS NULL AND m.role IN ('member','admin'))) AND ($6::text='' OR status=$6)
 ORDER BY position LIMIT $7`, f.Name, after, through, f.EventID, f.AssigneeID, f.Status, limit)
	return rows, err
}

func RepairReplayFloor(ctx context.Context, after, head int64, floor time.Time) (int64, error) {
	var position int64
	err := db.GetContext(ctx, &position, `SELECT COALESCE(max(position),$1) FROM repair_journal
 WHERE position>$1 AND position<=$2 AND occurred_at<$3`, after, head, floor)
	return position, err
}

// FeedRecipient binds durable delivery to both local identity and the current account link.
func FeedRecipient(ctx context.Context, subject string) (string, error) {
	var key string
	err := db.GetContext(ctx, &key, "SELECT id::text||':'||encode(sha256(convert_to(logto_id,'UTF8')),'hex') FROM users WHERE logto_id=$1", subject)
	return key, err
}
