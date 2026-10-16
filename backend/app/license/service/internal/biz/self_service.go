package biz

import (
	pb "cdn-go/api/gen/go/license/service/v1"
	"cdn-go/pkg/idempotency"
	"context"
	"math"
	"net/netip"
	"time"

	"google.golang.org/protobuf/proto"
)

const (
	BindingChangeLimit  = uint32(3)
	BindingChangeWindow = 30 * 24 * time.Hour
	ChangeIPAction      = "binding:change-ip"
	ClearMachineAction  = "binding:clear-machine"
)

type BindingChangeState struct {
	License                  *pb.License
	Binding                  *BindingState
	IPChanges, MachineResets uint32
}
type BindingChangeTx interface {
	Idempotency() idempotency.Repository
	Load(context.Context, StoreIdentity, uint64) (*BindingChangeState, error)
	Usage(context.Context, uint64, time.Time) (uint32, uint32, error)
	Save(context.Context, StoreIdentity, *BindingChangeState, string, time.Time) error
}
type BindingChangeRepository interface {
	WithBindingChange(context.Context, func(BindingChangeTx) error) error
}
type SelfService struct {
	repo BindingChangeRepository
	idem *idempotency.Executor
	now  func() time.Time
}

func NewSelfService(repo BindingChangeRepository, now func() time.Time) (*SelfService, error) {
	if repo == nil || now == nil {
		return nil, AdminError("INVALID_REQUEST")
	}
	e, err := idempotency.New("license", ChangeIPAction, ClearMachineAction)
	if err != nil {
		return nil, err
	}
	return &SelfService{repo, e, now}, nil
}

// R-LIC-07/U-017: self-service eligibility is separate from instance authentication.
// 自助写入只允许正常期/宽限期的 ACTIVE 绑定，不变更状态、时间或实例凭据。
func ValidateBindingChange(s *BindingChangeState, now time.Time) error {
	if s == nil || s.License == nil || s.License.Status != pb.LicenseStatus_LICENSE_STATUS_ACTIVE || s.License.ValidFrom == nil || s.License.ExpiresAt == nil || s.Binding == nil || s.Binding.Released {
		return AdminError("LICENSE_STATE_INVALID")
	}
	l, b := s.License, s.Binding
	if !now.Before(l.ExpiresAt.AsTime().AddDate(0, 0, int(l.GraceDays))) {
		return AdminError("LICENSE_STATE_INVALID")
	}
	if b.LicenseID != l.Id || b.Generation != l.BindingGeneration || b.Generation == 0 || b.Generation >= math.MaxInt64 || l.Revision >= math.MaxInt64 || b.Ciphertext == "" || b.CredentialHash == "" {
		return AdminError("UNAVAILABLE")
	}
	return nil
}
func NormalizeBindingIP(raw string) (string, error) {
	a, err := netip.ParseAddr(raw)
	if err != nil || a.Zone() != "" {
		return "", AdminError("INVALID_REQUEST")
	}
	a = a.Unmap()
	if !a.IsGlobalUnicast() || a.IsPrivate() {
		return "", AdminError("INVALID_REQUEST")
	}
	return a.String(), nil
}
func bindingSummary(s *BindingChangeState, now time.Time) *pb.SelfServiceBinding {
	r := &pb.SelfServiceBinding{LicenseId: s.License.Id, Generation: s.License.BindingGeneration, Limit: BindingChangeLimit, WindowDays: 30,
		IpChangesRemaining: BindingChangeLimit - min(s.IPChanges, BindingChangeLimit), MachineResetsRemaining: BindingChangeLimit - min(s.MachineResets, BindingChangeLimit)}
	if b := s.Binding; b != nil && !b.Released {
		r.Bound, r.BoundIp, r.PendingIp, r.MachineRecorded = true, b.IP, b.PendingIP, b.MachineHash != ""
	}
	if err := ValidateBindingChange(s, now); err != nil {
		r.UnavailableReason = reason(err)
	} else {
		r.CanChangeIp = r.IpChangesRemaining > 0
		r.CanClearMachine = r.MachineResetsRemaining > 0 && r.MachineRecorded
	}
	return r
}
func (s *SelfService) load(ctx context.Context, tx BindingChangeTx, who StoreIdentity, id uint64) (*BindingChangeState, time.Time, error) {
	state, err := tx.Load(ctx, who, id)
	if err != nil {
		return nil, time.Time{}, err
	}
	now := s.now().UTC()
	state.IPChanges, state.MachineResets, err = tx.Usage(ctx, id, now)
	return state, now, err
}
func (s *SelfService) GetBinding(ctx context.Context, who StoreIdentity, r *pb.GetSelfServiceRequest) (*pb.SelfServiceBinding, error) {
	if r == nil || r.Id == 0 || who.AccountID == 0 || who.CustomerID == 0 {
		return nil, AdminError("INVALID_REQUEST")
	}
	var result *pb.SelfServiceBinding
	err := s.repo.WithBindingChange(ctx, func(tx BindingChangeTx) error {
		state, now, err := s.load(ctx, tx, who, r.Id)
		if err != nil {
			return err
		}
		result = bindingSummary(state, now)
		return nil
	})
	if err != nil {
		return nil, err
	}
	return result, nil
}
func (s *SelfService) ChangeIP(ctx context.Context, who StoreIdentity, key string, r *pb.ChangeLicenseIPRequest) (*pb.SelfServiceBinding, error) {
	if r == nil {
		return nil, AdminError("INVALID_REQUEST")
	}
	request := proto.Clone(r).(*pb.ChangeLicenseIPRequest)
	var err error
	request.TargetIp, err = NormalizeBindingIP(request.TargetIp)
	if err != nil {
		return nil, err
	}
	return s.change(ctx, who, key, request.Id, ChangeIPAction, request.TargetIp, request)
}
func (s *SelfService) ClearMachine(ctx context.Context, who StoreIdentity, key string, r *pb.GetSelfServiceRequest) (*pb.SelfServiceBinding, error) {
	if r == nil {
		return nil, AdminError("INVALID_REQUEST")
	}
	return s.change(ctx, who, key, r.Id, ClearMachineAction, "", r)
}
func (s *SelfService) change(ctx context.Context, who StoreIdentity, key string, id uint64, action, target string, request proto.Message) (*pb.SelfServiceBinding, error) {
	if id == 0 || who.AccountID == 0 || who.CustomerID == 0 {
		return nil, AdminError("INVALID_REQUEST")
	}
	normalized, err := idempotency.NormalizeProto(request)
	if err != nil {
		return nil, err
	}
	var result pb.SelfServiceBinding
	err = s.repo.WithBindingChange(ctx, func(tx BindingChangeTx) error {
		var state *BindingChangeState
		var now time.Time
		out, err := s.idem.Execute(ctx, tx.Idempotency(), idempotency.Request{Identity: idempotency.Identity{Kind: "account", ID: who.AccountID}, Key: key, Action: action, Normalized: normalized}, func(context.Context) error {
			var e error
			state, now, e = s.load(ctx, tx, who, id)
			return e
		}, func(context.Context) ([]byte, error) {
			if err := applyBindingChange(state, now, action, target); err != nil {
				return nil, err
			}
			if err := tx.Save(ctx, who, state, action, now); err != nil {
				return nil, err
			}
			return proto.Marshal(bindingSummary(state, now))
		})
		if err != nil {
			return err
		}
		return proto.Unmarshal(out.Result, &result)
	})
	if err != nil {
		return nil, err
	}
	return &result, nil
}
func applyBindingChange(s *BindingChangeState, now time.Time, action, target string) error {
	if err := ValidateBindingChange(s, now); err != nil {
		return err
	}
	b := s.Binding
	if action == ChangeIPAction {
		current := b.PendingIP
		if current == "" {
			current = b.IP
		}
		if target == current {
			return AdminError("BINDING_CHANGE_NOOP")
		}
		if s.IPChanges >= BindingChangeLimit {
			return AdminError("BINDING_CHANGE_LIMIT")
		}
		b.PendingIP = target
		s.IPChanges++
	} else {
		if b.MachineHash == "" {
			return AdminError("BINDING_CHANGE_NOOP")
		}
		if s.MachineResets >= BindingChangeLimit {
			return AdminError("BINDING_CHANGE_LIMIT")
		}
		b.MachineHash = ""
		s.MachineResets++
	}
	b.Generation++
	s.License.BindingGeneration = b.Generation
	s.License.Revision++
	return nil
}
