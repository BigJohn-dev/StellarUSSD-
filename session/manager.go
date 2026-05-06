package session

import (
	"context"
	"time"

	"github.com/redis/go-redis/v9"
)

type Manager struct {
	client *redis.Client
}

func NewManager(redisURL string) (*Manager, error) {
	opts, err := redis.ParseURL(redisURL)
	if err != nil {
		return nil, err
	}
	client := redis.NewClient(opts)
	
	// Test connection
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := client.Ping(ctx).Err(); err != nil {
		return nil, err
	}

	return &Manager{client: client}, nil
}

// SetState saves the user's current menu state
func (m *Manager) SetState(ctx context.Context, sessionID, state string) error {
	return m.client.Set(ctx, "session:"+sessionID+":state", state, 5*time.Minute).Err()
}

// GetState retrieves the user's current menu state
func (m *Manager) GetState(ctx context.Context, sessionID string) (string, error) {
	state, err := m.client.Get(ctx, "session:"+sessionID+":state").Result()
	if err == redis.Nil {
		return "", nil // Session expired or not found
	}
	return state, err
}

// SetData stores arbitrary data in the session
func (m *Manager) SetData(ctx context.Context, sessionID, key, value string) error {
	return m.client.HSet(ctx, "session:"+sessionID+":data", key, value).Err()
}

// GetData retrieves data from the session
func (m *Manager) GetData(ctx context.Context, sessionID, key string) (string, error) {
	val, err := m.client.HGet(ctx, "session:"+sessionID+":data", key).Result()
	if err == redis.Nil {
		return "", nil
	}
	return val, err
}

// ClearSession removes the session data
func (m *Manager) ClearSession(ctx context.Context, sessionID string) error {
	return m.client.Del(ctx, "session:"+sessionID+":state", "session:"+sessionID+":data").Err()
}
