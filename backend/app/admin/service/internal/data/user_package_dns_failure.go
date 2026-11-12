package data

import (
	"context"
	"time"

	pb "cdn-go/api/gen/go/cdn/service/v1"
	"cdn-go/app/admin/service/internal/biz"
	"cdn-go/app/admin/service/internal/data/ent"
	"cdn-go/app/admin/service/internal/data/ent/outbox"
	"cdn-go/app/admin/service/internal/data/ent/userpackage"
)

func packageDNSRetryAllowed(p *ent.UserPackage, intent packageDNSIntent, now time.Time) bool {
	if p.DNSEpoch != intent.Epoch {
		return false
	}
	if p.Status == userpackage.StatusDELETED {
		return p.DeletedAt != nil && intent.Action == packageDNSCleanup
	}
	if intent.Action == packageDNSCleanup {
		return !now.Before(p.CnameDeleteAfter)
	}
	return now.Before(p.ExpiresAt) && p.CnameEpoch != p.DNSEpoch
}

func (r *DNSRepo) describePackageDNSFailure(ctx context.Context, failure *pb.DNSFailure) error {
	task := failure.Task
	intent, ok := parsePackageDNSKey(task.IdempotencyKey)
	if !ok {
		return biz.DNSError("TARGET_CHANGED")
	}
	c := r.Nodes.client
	p, err := readUserPackage(ctx, c, intent.ID, 0)
	if err != nil {
		return err
	}
	failure.Fqdn, failure.RootDomainId = p.CnameFqdn, p.RootDomainID
	failure.Operation = "UPSERT"
	if intent.Action == packageDNSCleanup {
		failure.Operation = "DELETE"
	}
	if !packageDNSRetryAllowed(p, intent, r.Nodes.Now()) {
		return nil
	}
	successor, err := c.Outbox.Query().Where(outbox.EventKeyEQ(packageDNSRetryKey(intent, task.Id))).Exist(ctx)
	if err == nil {
		failure.Retryable = !successor
	}
	return err
}

func (r *DNSRepo) retryPackageDNSFailureTx(ctx context.Context, tx *ent.Tx, job *ent.Outbox, revision uint64) (uint64, error) {
	if job.Revision != revision || job.Status != outbox.StatusRETRY && job.Status != outbox.StatusFAILED {
		return 0, biz.DNSError("CONFLICT_REVISION")
	}
	intent, ok := parsePackageDNSKey(job.EventKey)
	if !ok || r.PackageDNS == nil {
		return 0, biz.DNSError("TARGET_CHANGED")
	}
	p, err := readUserPackage(ctx, tx.Client(), intent.ID, 0)
	if err != nil {
		return 0, err
	}
	now := r.Nodes.Now()
	if !packageDNSRetryAllowed(p, intent, now) {
		return 0, biz.DNSError("TARGET_CHANGED")
	}
	if job.Status == outbox.StatusRETRY {
		return job.ID, tx.Outbox.UpdateOne(job).SetNextAttemptAt(now).AddRevision(1).Exec(ctx)
	}
	successor, err := tx.Outbox.Query().Where(outbox.EventKeyEQ(packageDNSRetryKey(intent, job.ID))).Exist(ctx)
	if err != nil {
		return 0, err
	}
	if successor {
		return 0, biz.DNSError("CONFLICT_REVISION")
	}
	return r.PackageDNS.queueDNSAttempt(ctx, tx, intent, now, job.ID)
}
