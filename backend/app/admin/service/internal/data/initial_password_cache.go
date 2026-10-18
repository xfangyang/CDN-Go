package data

import (
	"cdn-go/app/admin/service/internal/biz"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
)

func initialPasswordKey(ticket string) string {
	hash := sha256.Sum256([]byte(ticket))
	return "master:initial-password:" + hex.EncodeToString(hash[:])
}
func (c *MfaChallengeCache) SaveInitialPassword(ctx context.Context, state biz.InitialPasswordTicket) (string, error) {
	ticket := newOperationID()
	if ticket == "" {
		return "", fmt.Errorf("generate initial-password ticket failed")
	}
	raw, err := json.Marshal(state)
	if err != nil {
		return "", err
	}
	if err := c.rdb.Set(ctx, initialPasswordKey(ticket), raw, MfaChallengeTTL).Err(); err != nil {
		return "", fmt.Errorf("store initial-password ticket failed")
	}
	return ticket, nil
}
func (c *MfaChallengeCache) InitialPassword(ctx context.Context, ticket string) (biz.InitialPasswordTicket, error) {
	var state biz.InitialPasswordTicket
	if len(ticket) < 32 || len(ticket) > 512 {
		return state, fmt.Errorf("invalid initial-password ticket")
	}
	raw, err := c.rdb.Get(ctx, initialPasswordKey(ticket)).Bytes()
	if err != nil {
		return state, fmt.Errorf("initial-password ticket unavailable")
	}
	if err := json.Unmarshal(raw, &state); err != nil {
		return state, fmt.Errorf("invalid initial-password state")
	}
	return state, nil
}
func (c *MfaChallengeCache) DeleteInitialPassword(ctx context.Context, ticket string) error {
	return c.rdb.Del(ctx, initialPasswordKey(ticket)).Err()
}
