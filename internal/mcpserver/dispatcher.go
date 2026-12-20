package mcpserver

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"log"
	"net/http"
	"strconv"
	"sync"
	"time"

	"github.com/nbtca/saturday/repo"
)

// Run drains the durable journal in order per subscription. Separate
// replicas can process different subscriptions concurrently.
func (h *Webhooks) Run(ctx context.Context) {
	// A slow receiver should not stall unrelated subscriptions.
	var workers sync.WaitGroup
	for range 4 {
		workers.Go(func() { h.runWorker(ctx) })
	}
	defer workers.Wait()
	ticker := time.NewTicker(time.Minute)
	defer ticker.Stop()
	for ctx.Err() == nil {
		if err := repo.DeleteExpiredSubscriptions(ctx); err != nil {
			log.Print("MCP subscription cleanup failed")
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func (h *Webhooks) runWorker(ctx context.Context) {
	for ctx.Err() == nil {
		worked, err := h.dispatch(ctx)
		if err != nil {
			log.Print("MCP webhook dispatch failed, check database and encryption key")
		}
		if worked && err == nil {
			continue
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(2 * time.Second):
		}
	}
}

func (h *Webhooks) dispatch(ctx context.Context) (bool, error) {
	// Bound all work, including database waits, to less than the claim lease.
	ctx, cancelAttempt := context.WithTimeout(ctx, 20*time.Second)
	defer cancelAttempt()
	s, err := repo.ClaimSubscription(ctx, rand.Text())
	if err != nil || s == nil {
		return false, err
	}
	head, err := repo.LatestRepairPosition(ctx)
	if err != nil {
		return false, err
	}
	rows, err := repo.RepairOccurrences(ctx, s.RepairFilter, s.Position, head, 1)
	if err != nil {
		return false, err
	}
	if len(rows) == 0 {
		s.Position = head
		return true, repo.FinishDelivery(ctx, s, 0)
	}
	d, err := h.open(s.ID, s.Credentials)
	if err != nil {
		return false, err
	}
	event := occurrenceFor(rows[0])
	// Only prior, acknowledged occurrences are safe to persist before this POST.
	event.Cursor = strconv.FormatInt(s.Position, 10)
	body, err := json.Marshal(event)
	if err != nil {
		return false, err
	}
	deadline, cancel := context.WithDeadline(ctx, s.ExpiresAt)
	defer cancel()
	code, reason := h.post(deadline, d, s.ID, event.ID, body, "")
	if ctx.Err() != nil {
		return false, ctx.Err()
	}
	if code == http.StatusGone {
		return true, repo.DropDelivery(ctx, s)
	}
	if reason != "" {
		transient := code == 0 || code == 408 || code == 429 || code >= 500
		if transient && s.Attempts < 5 {
			s.Attempts++
			return true, repo.FinishDelivery(ctx, s, time.Second<<s.Attempts)
		}
		log.Printf("MCP webhook abandoned after %d attempts (%s)", s.Attempts+1, reason)
	}
	s.Attempts = 0
	s.Position = rows[0].Position
	return true, repo.FinishDelivery(ctx, s, 0)
}
