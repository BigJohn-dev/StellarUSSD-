package session

import (
	"context"
	"time"

	"github.com/redis/go-redis/v9"
)

const sessionTTL = 5 * time.Minute

// Manager handles USSD session state in Redis.
type Manager struct {
	client *redis.Client
}

// NewManager connects to Redis and verifies connectivity.
func NewManager(redisURL string) (*Manager, error) {
	opts, err := redis.ParseURL(redisURL)
	if err != nil {
		return nil, err
	}
	client := redis.NewClient(opts)

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := client.Ping(ctx).Err(); err != nil {
		return nil, err
	}

	return &Manager{client: client}, nil
}

// Ping checks that Redis is reachable.
func (m *Manager) Ping(ctx context.Context) error {
	return m.client.Ping(ctx).Err()
}

// SetState saves the user's current menu state with a rolling TTL.
func (m *Manager) SetState(ctx context.Context, sessionID, state string) error {
	return m.client.Set(ctx, stateKey(sessionID), state, sessionTTL).Err()
}

// GetState retrieves the user's current menu state.
// Returns ("", nil) if the session has expired or does not exist.
func (m *Manager) GetState(ctx context.Context, sessionID string) (string, error) {
	state, err := m.client.Get(ctx, stateKey(sessionID)).Result()
	if err == redis.Nil {
		return "", nil
	}
	return state, err
}

// SetData stores an arbitrary key-value pair in the session hash, refreshing the TTL.
func (m *Manager) SetData(ctx context.Context, sessionID, key, value string) error {
	pipe := m.client.Pipeline()
	pipe.HSet(ctx, dataKey(sessionID), key, value)
	pipe.Expire(ctx, dataKey(sessionID), sessionTTL)
	_, err := pipe.Exec(ctx)
	return err
}

// GetData retrieves a value from the session hash.
func (m *Manager) GetData(ctx context.Context, sessionID, key string) (string, error) {
	val, err := m.client.HGet(ctx, dataKey(sessionID), key).Result()
	if err == redis.Nil {
		return "", nil
	}
	return val, err
}

// ClearSession removes all session keys for the given session ID.
func (m *Manager) ClearSession(ctx context.Context, sessionID string) error {
	return m.client.Del(ctx, stateKey(sessionID), dataKey(sessionID)).Err()
}

// Close releases the Redis client connection pool.
func (m *Manager) Close() error {
	return m.client.Close()
}

func stateKey(sessionID string) string { return "session:" + sessionID + ":state" }
func dataKey(sessionID string) string  { return "session:" + sessionID + ":data" }
