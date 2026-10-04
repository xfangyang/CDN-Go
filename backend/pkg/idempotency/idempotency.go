// Package idempotency 提供业务事务内的幂等规则。 / Package idempotency implements idempotency inside caller-owned business transactions.
package idempotency

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"fmt"
	"time"

	"google.golang.org/protobuf/proto"
)

const Retention = 24 * time.Hour

var (
	ErrConflict   = errors.New("idempotency key conflicts with another request")
	ErrInProgress = errors.New("idempotent request is in progress")
	ErrInvalid    = errors.New("invalid idempotency request")
)

// Identity 只能来自已验证的身份，类型区分同号的不同身份。 / Identity comes from verified authentication; Kind separates identity namespaces.
type Identity struct {
	Kind string
	ID   uint64
}

// Scope 在同一服务的所有动作间共享键。 / Scope shares a key across all actions in one service.
type Scope struct {
	Service  string
	Identity Identity
	Key      string
}

// Request.Normalized 由业务完成默认值及语义规范化。 / The business normalizes defaults and semantics before setting Normalized.
type Request struct {
	Identity    Identity
	Key, Action string
	Normalized  []byte
}

// Record 仅表示已提交结果，不能返回其他事务的未提交内容。 / Record represents only committed results, never another transaction's uncommitted data.
type Record struct {
	Fingerprint string
	Result      []byte
	ExpiresAt   time.Time
}

// Repository 必须绑定调用方事务，不得自行提交或另开事务。 / Repository binds to the caller's transaction and never opens or commits one.
type Repository interface {
	// Claim 原子取得当前请求执行权或读取已提交结果。 / Claim atomically acquires execution or returns a committed result.
	Claim(context.Context, Scope, string, time.Time) (*Record, error)
	// Save 与业务变更使用同一事务，最终由调用方提交。 / Save shares the business transaction, which the caller commits.
	Save(context.Context, Scope, string, []byte, time.Time, time.Time) error
}

// Executor 只对构造时显式登记的动作启用幂等。 / Executor enables idempotency only for explicitly registered actions.
type Executor struct {
	service string
	actions map[string]struct{}
	now     func() time.Time
}

type Outcome struct {
	Result   []byte
	Replayed bool
}

func New(service string, actions ...string) (*Executor, error) {
	if service == "" {
		return nil, fmt.Errorf("%w: service is required", ErrInvalid)
	}
	executor := &Executor{service: service, actions: make(map[string]struct{}, len(actions)), now: time.Now}
	for _, action := range actions {
		if action == "" {
			return nil, fmt.Errorf("%w: action is required", ErrInvalid)
		}
		if _, exists := executor.actions[action]; exists {
			return nil, fmt.Errorf("%w: duplicate action", ErrInvalid)
		}
		executor.actions[action] = struct{}{}
	}
	return executor, nil
}

// Execute 必须在业务事务内调用，任何错误均由调用方回滚。 / Call Execute inside the business transaction and roll it back on any error.
// 每次都重新认证授权；结果不能在事务成功提交前发送。 / Recheck authentication and authorization each time; send results only after commit.
func (e *Executor) Execute(ctx context.Context, repo Repository, request Request, authorize func(context.Context) error, work func(context.Context) ([]byte, error)) (Outcome, error) {
	if e == nil || authorize == nil || work == nil || request.Identity.Kind == "" || request.Identity.ID == 0 {
		return Outcome{}, fmt.Errorf("%w: verified identity and callbacks are required", ErrInvalid)
	}
	if err := authorize(ctx); err != nil {
		return Outcome{}, err
	}
	if err := ctx.Err(); err != nil {
		return Outcome{}, err
	}
	if request.Key == "" {
		result, err := work(ctx)
		return Outcome{Result: result}, err
	}
	if err := ValidateKey(request.Key); err != nil {
		return Outcome{}, err
	}
	if _, registered := e.actions[request.Action]; !registered || repo == nil {
		return Outcome{}, fmt.Errorf("%w: registered action and transaction repository are required", ErrInvalid)
	}
	scope := Scope{Service: e.service, Identity: request.Identity, Key: request.Key}
	fingerprint := Fingerprint(request.Action, request.Normalized)
	record, err := repo.Claim(ctx, scope, fingerprint, e.now().UTC())
	if err != nil {
		return Outcome{}, err
	}
	if record != nil {
		if record.Fingerprint != fingerprint {
			return Outcome{}, ErrConflict
		}
		return Outcome{Result: append([]byte(nil), record.Result...), Replayed: true}, nil
	}
	result, err := work(ctx)
	if err != nil {
		return Outcome{}, err
	}
	if result == nil {
		result = []byte{}
	}
	completed := e.now().UTC()
	if err = repo.Save(ctx, scope, fingerprint, result, completed, completed.Add(Retention)); err != nil {
		return Outcome{}, err
	}
	return Outcome{Result: result}, nil
}

// Fingerprint 对动作及规范化请求分段编码，避免拼接歧义。 / Fingerprint length-prefixes action and normalized request to avoid ambiguous concatenation.
func Fingerprint(action string, normalized []byte) string {
	input := binary.BigEndian.AppendUint64(nil, uint64(len(action)))
	input = append(input, action...)
	input = append(input, normalized...)
	hash := sha256.Sum256(input)
	return "v1:" + base64.RawURLEncoding.EncodeToString(hash[:])
}

// NormalizeProto 对已完成业务规范化的消息稳定编码。 / NormalizeProto deterministically encodes a business-normalized message.
func NormalizeProto(message proto.Message) ([]byte, error) {
	if message == nil || !message.ProtoReflect().IsValid() {
		return nil, fmt.Errorf("%w: request is required", ErrInvalid)
	}
	return (proto.MarshalOptions{Deterministic: true}).Marshal(message)
}

// ValidateKey 限制为 1 至 128 字节的可见 ASCII，空白与控制字符均拒绝。 / Require 1–128 visible ASCII bytes.
func ValidateKey(key string) error {
	if len(key) < 1 || len(key) > 128 {
		return ErrInvalid
	}
	for _, b := range []byte(key) {
		if b < 0x21 || b > 0x7e {
			return ErrInvalid
		}
	}
	return nil
}
