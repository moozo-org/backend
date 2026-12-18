package mongodb

import (
	"context"
	"strconv"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo/options"

	"moozo/moozo"
)

const RateLimitsCollectionName = "rate_limits"

var _ moozo.RateLimiter = (*Repository)(nil)

// rateLimitDocument counts the events of one key in one window; its fields
// must match schemas/rate_limits.json. Counting in MongoDB rather than in
// memory makes the limits hold across API instances.
type rateLimitDocument struct {
	ID        string    `bson:"_id"`
	Count     int       `bson:"count"`
	ExpiresAt time.Time `bson:"expires_at"`
}

// Allow increments the window's counter with an upsert, which is atomic and
// which the server retries on a duplicate-key race between two first events.
func (r *Repository) Allow(ctx context.Context, key string, limit int, window time.Duration) (bool, time.Duration, error) {
	now := time.Now()
	start := now.Truncate(window)
	end := start.Add(window)

	var d rateLimitDocument
	err := r.rateLimits.FindOneAndUpdate(ctx,
		bson.D{{Key: "_id", Value: key + "@" + strconv.FormatInt(start.Unix(), 10)}},
		bson.D{
			{Key: "$inc", Value: bson.D{{Key: "count", Value: 1}}},
			// The TTL index deletes the counter once its window is over.
			{Key: "$setOnInsert", Value: bson.D{{Key: "expires_at", Value: end}}},
		},
		options.FindOneAndUpdate().SetUpsert(true).SetReturnDocument(options.After),
	).Decode(&d)
	if err != nil {
		return false, 0, err
	}
	if d.Count > limit {
		return false, end.Sub(now), nil
	}
	return true, 0, nil
}
