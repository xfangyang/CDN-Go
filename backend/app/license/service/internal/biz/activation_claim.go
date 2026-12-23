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
	ClaimLicenseActivation(context.Context, StoreIdentity, uint64, bool, string, time.Time, time.Duration) (*pb.ClaimActivationResponse, error)
}

// ActivationIssueRepository lets the seller hand out a code for a licence,
// including one created by hand that has no order behind it.
// 销售方发码：手工建立、没有订单的授权也能拿到激活码。
type ActivationIssueRepository interface {
	IssueActivation(context.Context, uint64, uint64, uint64, string, string, time.Time, time.Duration) (*pb.ClaimActivationResponse, error)
}

// ClaimActivation hands a customer the code of an approved order.
func ClaimActivation(ctx context.Context, r ClaimRepository, who StoreIdentity, request *pb.ClaimActivationRequest, now time.Time, ttl time.Duration) (*pb.ClaimActivationResponse, error) {
	return claim(who, request, ttl, func(hash string) (*pb.ClaimActivationResponse, error) {
		return r.ClaimActivation(ctx, who, request.Id, request.Reclaim, hash, now, ttl)
	})
}

// ClaimLicenseActivation hands a customer the code of one of their licences.
// 客户按授权领取：覆盖销售方手工建立、没有订单的授权。
func ClaimLicenseActivation(ctx context.Context, r ClaimRepository, who StoreIdentity, request *pb.ClaimActivationRequest, now time.Time, ttl time.Duration) (*pb.ClaimActivationResponse, error) {
	return claim(who, request, ttl, func(hash string) (*pb.ClaimActivationResponse, error) {
		return r.ClaimLicenseActivation(ctx, who, request.Id, request.Reclaim, hash, now, ttl)
	})
}

func claim(who StoreIdentity, request *pb.ClaimActivationRequest, ttl time.Duration, save func(string) (*pb.ClaimActivationResponse, error)) (*pb.ClaimActivationResponse, error) {
	if request == nil || request.Id == 0 || who.CustomerID == 0 || who.AccountID == 0 || ttl <= 0 {
		return nil, AdminError("INVALID_REQUEST")
	}
	return issueCode(save)
}

// IssueActivation creates a code for the seller and voids any code still open.
// The plaintext is returned once. / 明文只返回一次，旧码立即作废。
func IssueActivation(ctx context.Context, r ActivationIssueRepository, actor uint64, request *pb.LicenseActionRequest, now time.Time, ttl time.Duration) (*pb.ClaimActivationResponse, error) {
	if request == nil || request.Id == 0 || actor == 0 || request.Revision == 0 || request.Reason == "" || len(request.Reason) > 1000 || request.Days != 0 || request.NodeLimit != 0 || ttl <= 0 {
		return nil, AdminError("INVALID_REQUEST")
	}
	return issueCode(func(hash string) (*pb.ClaimActivationResponse, error) {
		return r.IssueActivation(ctx, actor, request.Id, request.Revision, request.Reason, hash, now, ttl)
	})
}

// issueCode keeps the plaintext in this call: storage only ever sees the hash.
func issueCode(save func(string) (*pb.ClaimActivationResponse, error)) (*pb.ClaimActivationResponse, error) {
	var raw [15]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return nil, err
	}
	code := base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(raw[:])
	clear(raw[:])
	response, err := save(digest([]byte(code)))
	if err != nil {
		return nil, err
	}
	response.ActivationCode = code
	return response, nil
}
