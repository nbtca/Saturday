package repo

import (
	"context"
	"time"
)

type RepairCreated struct {
	Position   int64
	EventID    int64     `db:"event_id"`
	OccurredAt time.Time `db:"occurred_at"`
}

func LatestRepairPosition(ctx context.Context) (int64, error) {
	var pos int64
	err := db.GetContext(ctx, &pos, "SELECT COALESCE(MAX(position), 0) FROM repair_created")
	return pos, err
}

func RepairCreations(ctx context.Context, after, through int64, limit int) ([]RepairCreated, error) {
	var rows []RepairCreated
	err := db.SelectContext(ctx, &rows, `SELECT position, event_id, occurred_at FROM repair_created
 WHERE position > $1 AND position <= $2 ORDER BY position LIMIT $3`, after, through, limit)
	return rows, err
}
