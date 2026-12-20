package repo

import (
	"context"
	"database/sql"
	"errors"
	"time"
)

type Subscription struct {
	RepairFilter
	ID           string
	OwnerID      string    `db:"owner_id"`
	EndpointHash string    `db:"endpoint_hash"`
	VerifiedAt   time.Time `db:"verified_at"`
	Credentials  []byte
	Position     int64
	ExpiresAt    time.Time `db:"expires_at"`
	Attempts     int
	Lease        string
}

func CallbackVerifiedAt(ctx context.Context, owner, endpoint string) (time.Time, error) {
	var verified time.Time
	err := db.GetContext(ctx, &verified, `SELECT verified_at FROM repair_subscription
 WHERE owner_id=$1 AND endpoint_hash=$2 AND expires_at>now() ORDER BY verified_at DESC LIMIT 1`, owner, endpoint)
	if errors.Is(err, sql.ErrNoRows) {
		return time.Time{}, nil
	}
	return verified, err
}

var ErrSubscriptionLimit = errors.New("subscription limit reached")

// Serialize changes for one owner across replicas. Only local key rotation
// runs under the lock. A refresh cannot skip a pending or leased event.
func SaveSubscription(ctx context.Context, s *Subscription, seal func([]byte) ([]byte, error)) error {
	tx, err := db.BeginTxx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err = tx.ExecContext(ctx, "SELECT pg_advisory_xact_lock(hashtextextended($1, 0))", s.OwnerID); err != nil {
		return err
	}
	var old Subscription
	err = tx.GetContext(ctx, &old, `SELECT credentials,position FROM repair_subscription WHERE id=$1 AND owner_id=$2 AND expires_at>now() FOR UPDATE`, s.ID, s.OwnerID)
	switch {
	case err == nil:
		s.Position = old.Position
	case errors.Is(err, sql.ErrNoRows):
		var count int
		if err = tx.GetContext(ctx, &count, "SELECT count(*) FROM repair_subscription WHERE owner_id=$1 AND expires_at>now()", s.OwnerID); err != nil {
			return err
		}
		if count >= 50 {
			return ErrSubscriptionLimit
		}
	default:
		return err
	}
	encrypted, err := seal(old.Credentials)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO repair_subscription
 (id,owner_id,endpoint_hash,verified_at,credentials,name,event_id,member_id,status,position,expires_at,recipient)
 VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12)
 ON CONFLICT(id) DO UPDATE SET recipient=EXCLUDED.recipient,credentials=EXCLUDED.credentials, verified_at=EXCLUDED.verified_at,
 expires_at=EXCLUDED.expires_at,position=EXCLUDED.position,
 next_attempt=CASE WHEN repair_subscription.expires_at<=now() THEN now() ELSE repair_subscription.next_attempt END,
 attempts=CASE WHEN repair_subscription.expires_at<=now() THEN 0 ELSE repair_subscription.attempts END,
 lease=CASE WHEN repair_subscription.expires_at<=now() THEN '' ELSE repair_subscription.lease END`,
		s.ID, s.OwnerID, s.EndpointHash, s.VerifiedAt, encrypted, s.Name, s.EventID, s.MemberID, s.Status, s.Position, s.ExpiresAt, s.Recipient)
	if err != nil {
		return err
	}
	return tx.Commit()
}

func RemoveSubscription(ctx context.Context, id, owner string) error {
	_, err := db.ExecContext(ctx, "DELETE FROM repair_subscription WHERE id=$1 AND owner_id=$2", id, owner)
	return err
}

// Claim one due subscription. A crashed process loses its lease after 30s.
// Never hold a database transaction open during outbound HTTP.
func ClaimSubscription(ctx context.Context, lease string) (*Subscription, error) {
	var s Subscription
	err := db.GetContext(ctx, &s, `UPDATE repair_subscription SET next_attempt=now()+interval '30 seconds',lease=$1
 WHERE id=(SELECT id FROM repair_subscription
 WHERE expires_at>now() AND next_attempt<=now()
 AND position<(SELECT COALESCE(max(position),0) FROM repair_journal)
 ORDER BY next_attempt FOR UPDATE SKIP LOCKED LIMIT 1)
 RETURNING id,name,recipient,event_id,member_id,status,position,credentials,expires_at,attempts,lease`, lease)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	return &s, err
}

func FinishDelivery(ctx context.Context, s *Subscription, delay time.Duration) error {
	_, err := db.ExecContext(ctx, `UPDATE repair_subscription SET position=$3,attempts=$4,
 next_attempt=now()+$5::bigint*interval '1 second',lease='' WHERE id=$1 AND lease=$2`,
		s.ID, s.Lease, s.Position, s.Attempts, int64(delay/time.Second))
	return err
}

func DeleteExpiredSubscriptions(ctx context.Context) error {
	_, err := db.ExecContext(ctx, "DELETE FROM repair_subscription WHERE expires_at<=now()")
	return err
}

func DropDelivery(ctx context.Context, s *Subscription) error {
	_, err := db.ExecContext(ctx, "DELETE FROM repair_subscription WHERE id=$1 AND lease=$2", s.ID, s.Lease)
	return err
}
