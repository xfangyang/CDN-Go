package data

import (
	"context"
	"sync"
	"time"

	"cdn-go/app/admin/service/internal/data/ent/cdnsetting"
	"cdn-go/pkg/esx"
)

// esMaintainer is what keeping the search store in step needs from the client.
type esMaintainer interface {
	EnsureNodeLogStreams(context.Context) error
	SyncRetention(context.Context, esx.Retention) error
}

// ESMaintenance brings the log streams up to the current fields after an upgrade and applies the
// 数据清理 retention settings to every stream. / M8-01
type ESMaintenance struct {
	system *SystemRepo
	es     esMaintainer
	mu     sync.Mutex
	next   time.Time
}

const esMaintenanceInterval = time.Minute

func NewESMaintenance(system *SystemRepo, client *esx.Client) *ESMaintenance {
	m := &ESMaintenance{system: system}
	if client != nil {
		m.es = client
	}
	return m
}

// Run is called on every dispatch tick and does its work at most once a minute.
func (m *ESMaintenance) Run(ctx context.Context) error {
	if m.es == nil {
		return nil
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	now := m.system.Now()
	if now.Before(m.next) {
		return nil
	}
	m.next = now.Add(esMaintenanceInterval)
	row, err := m.system.client.CDNSetting.Query().Where(cdnsetting.SectionEQ("retention"), cdnsetting.KeyEQ("default")).Only(ctx)
	if err != nil {
		return err
	}
	if err = m.es.EnsureNodeLogStreams(ctx); err != nil {
		return err
	}
	return m.es.SyncRetention(ctx, esx.RetentionFromSettings(row.ValueJSON))
}
