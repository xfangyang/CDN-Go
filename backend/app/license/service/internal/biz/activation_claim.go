package biz

import (
	pb "cdn-go/api/gen/go/license/service/v1"
	"context"
	"crypto/rand"
	"encoding/base32"
	"time"
)

// ClaimRepository never receives or persists plaintext activation codes.
// 仓储只接收激活码哈希，明文不进入持久化或幂等结果。
type ClaimRepository interface {
	ClaimActivation(context.Context, StoreIdentity, uint64, bool, string, time.Time, time.Duration) (*pb.ClaimActivationResponse, error)
}

func ClaimActivation(ctx context.Context, r ClaimRepository, who StoreIdentity, request *pb.ClaimActivationRequest, now time.Time, ttl time.Duration) (*pb.ClaimActivationResponse, error) {
	if request == nil || request.Id == 0 || who.CustomerID == 0 || who.AccountID == 0 || ttl <= 0 {
		return nil, AdminError("INVALID_REQUEST")
	}
	var raw [15]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return nil, err
	}
	code := base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(raw[:])
	clear(raw[:])
	response, err := r.ClaimActivation(ctx, who, request.Id, request.Reclaim, digest([]byte(code)), now, ttl)
	if err != nil {
		return nil, err
	}
	response.ActivationCode = code
	return response, nil
}
