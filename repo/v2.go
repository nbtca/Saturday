package repo

import "context"

// LegacyMemberID accepts previously bookmarked student numbers as well as
// opaque member IDs. Callers still apply the directory visibility policy.
func LegacyMemberID(ctx context.Context, key string) (string, error) {
	if IsUserID(key) {
		return key, nil
	}
	var id string
	err := db.GetContext(ctx, &id, "SELECT user_id FROM member_profile WHERE student_id=$1 AND deleted_at IS NULL", key)
	return id, err
}

func LegacyClientID(ctx context.Context, user string) (int64, error) {
	var n int64
	err := db.GetContext(ctx, &n, "SELECT client_id FROM v2_client WHERE user_id=$1", user)
	return n, err
}
