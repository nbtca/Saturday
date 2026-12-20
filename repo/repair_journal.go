package repo

import (
	"context"
	"time"
)

type RepairFilter struct {
	Name     string
	EventID  int64  `db:"event_id"`
	MemberID string `db:"member_id"`
	Status   string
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
	err := db.SelectContext(ctx, &rows, `SELECT position, name, event_number AS event_id, member_id, status, occurred_at FROM repair_journal j
 WHERE EXISTS (SELECT FROM event_view e WHERE e.id=j.event_id) AND name=$1 AND position>$2 AND position<=$3
 AND ($4::bigint=0 OR event_number=$4) AND ($5::text='' OR member_id=$5) AND ($6::text='' OR status=$6)
 ORDER BY position LIMIT $7`, f.Name, after, through, f.EventID, f.MemberID, f.Status, limit)
	return rows, err
}

func RepairReplayFloor(ctx context.Context, after, head int64, floor time.Time) (int64, error) {
	var position int64
	err := db.GetContext(ctx, &position, `SELECT COALESCE(max(position),$1) FROM repair_journal
 WHERE position>$1 AND position<=$2 AND occurred_at<$3`, after, head, floor)
	return position, err
}
