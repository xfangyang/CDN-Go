//go:build integration && m405_review

package esx

import (
	"context"
	"encoding/json"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	wire "cdn-go/api/gen/go/cdn/monitor/service/v1"

	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/require"
)

// M4-05/U-063: reuse the final UI history without inserting, migrating, replaying
// projections, or refreshing a monitor heartbeat. Verify exact PG facts through
// actual TLS ES reads, including the original persisted backing-index identity.
func TestM405MonitorRetainedElasticsearchReadback(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	c, tx, _ := m405RetainedES(t, ctx)
	var pending int
	require.NoError(t, tx.QueryRow(ctx, `SELECT count(*) FROM cdn_monitor_result WHERE es_index=''`).Scan(&pending))
	require.Zero(t, pending, "stop monitor producers and finish existing projections before retaining the final dataset")
	rows, err := tx.Query(ctx, `SELECT r.id,r.es_index,r.received_at,r.result_json,r.point_id,ro.target_version,ro.policy_version,ro.assignment_version,t.node_id,t.node_ip_id,ro.snapshot_json,r.receipt,r.target_id,r.round_id FROM cdn_monitor_result r JOIN cdn_monitor_round ro ON ro.id=r.round_id JOIN cdn_monitor_target t ON t.id=r.target_id ORDER BY r.id`)
	require.NoError(t, err)
	defer rows.Close()
	count := 0
	backing := map[string]bool{}
	for rows.Next() {
		d := m405CommittedESDocument(t, rows)
		expected, err := monitorDocument(d)
		require.NoError(t, err)
		var actual struct {
			Index  string          `json:"_index"`
			ID     string          `json:"_id"`
			Found  bool            `json:"found"`
			Source json.RawMessage `json:"_source"`
		}
		require.NoError(t, c.request(ctx, "GET", "/"+d.Index+"/_doc/"+d.ID, nil, &actual))
		require.True(t, actual.Found)
		require.Equal(t, d.Index, actual.Index)
		require.Equal(t, d.ID, actual.ID)
		require.True(t, monitorJSONEqual(expected, actual.Source), "stored ES result differs from its immutable PG source")
		backing[d.Index] = true
		count++
	}
	require.NoError(t, rows.Err())
	require.Positive(t, count, "the final dataset must contain actual projected monitor results")
	var total struct {
		TimedOut bool                 `json:"timed_out"`
		Shards   struct{ Failed int } `json:"_shards"`
		Hits     struct {
			Total struct{ Value int } `json:"total"`
		} `json:"hits"`
	}
	// The writer acknowledges a realtime GET without forcing a search refresh.
	// Poll only this read until the natural refresh exposes the final facts.
	require.Eventually(t, func() bool {
		err := c.request(ctx, "POST", "/"+monitorStream+"/_search", map[string]any{"size": 0, "track_total_hits": true, "query": map[string]any{"match_all": map[string]any{}}}, &total)
		return err == nil && !total.TimedOut && total.Shards.Failed == 0 && total.Hits.Total.Value == count
	}, 15*time.Second, 200*time.Millisecond, "one immutable ES document per accepted PG result, including late/invalidated detail")
	t.Logf("read-only verified %d exact committed PG monitor results in %d original TLS ES backing indices", count, len(backing))
}

// M4-05/U-063: repeat only an existing committed fact. No new PG fixture,
// migration, heartbeat, or synthetic history is created. Actual ES 9.5.4 checks
// the supported backing-index upsert/noop API, concurrency, and rollover.
func TestM405MonitorImmutableESProjection(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Minute)
	defer cancel()
	c, tx, directory := m405RetainedES(t, ctx)
	marker := filepath.Join(directory, "es", "immutable-projection-success.json")
	_, err := os.Stat(marker)
	require.ErrorIs(t, err, os.ErrNotExist, "do not replay a successful retained-data scenario")
	d := m405CommittedESDocument(t, tx.QueryRow(ctx, `SELECT r.id,r.es_index,r.received_at,r.result_json,r.point_id,ro.target_version,ro.policy_version,ro.assignment_version,t.node_id,t.node_ip_id,ro.snapshot_json,r.receipt,r.target_id,r.round_id FROM cdn_monitor_result r JOIN cdn_monitor_round ro ON ro.id=r.round_id JOIN cdn_monitor_target t ON t.id=r.target_id ORDER BY r.id LIMIT 1`))
	current, err := c.MonitorResultWriteIndex(ctx)
	require.NoError(t, err)
	require.Equal(t, d.Index, current, "this first-run proof rolls over the original write index once")
	require.NoError(t, c.ProjectMonitorResults(ctx, []MonitorResultDocument{d}))
	type storedFact struct {
		Version     uint64          `json:"_version"`
		Sequence    uint64          `json:"_seq_no"`
		PrimaryTerm uint64          `json:"_primary_term"`
		Source      json.RawMessage `json:"_source"`
	}
	read := func() storedFact {
		var fact storedFact
		require.NoError(t, c.request(ctx, "GET", "/"+d.Index+"/_doc/"+d.ID, nil, &fact))
		return fact
	}
	before := read()
	require.NoError(t, c.ProjectMonitorResults(ctx, []MonitorResultDocument{d}))
	conflicting := d
	conflicting.Success = !d.Success
	require.ErrorContains(t, c.ProjectMonitorResults(ctx, []MonitorResultDocument{conflicting}), "MONITOR_ES_DOCUMENT_CONFLICT")
	errors := make(chan error, 4)
	var group sync.WaitGroup
	for range 4 {
		group.Go(func() { errors <- c.ProjectMonitorResults(ctx, []MonitorResultDocument{d}) })
	}
	group.Wait()
	close(errors)
	for err := range errors {
		require.NoError(t, err)
	}
	var rollover struct {
		OldIndex   string `json:"old_index"`
		NewIndex   string `json:"new_index"`
		RolledOver bool   `json:"rolled_over"`
	}
	require.NoError(t, c.request(ctx, "POST", "/"+monitorStream+"/_rollover", map[string]any{}, &rollover))
	require.True(t, rollover.RolledOver)
	require.Equal(t, d.Index, rollover.OldIndex)
	require.NotEqual(t, d.Index, rollover.NewIndex)
	require.NoError(t, c.ProjectMonitorResults(ctx, []MonitorResultDocument{d}))
	after := read()
	require.Equal(t, before.Version, after.Version)
	require.Equal(t, before.Sequence, after.Sequence)
	require.Equal(t, before.PrimaryTerm, after.PrimaryTerm)
	require.True(t, monitorJSONEqual(before.Source, after.Source), "replay, collision and rollover must leave the original immutable source untouched")
	receipt, err := json.MarshalIndent(map[string]any{"originalId": d.ID, "originalIndex": d.Index, "newWriteIndex": rollover.NewIndex, "sameSourceVersionAndSequence": true, "duplicateNoop": true, "conflictingBodyRefused": true, "concurrentReplays": 4, "rolloverReusedOriginalIndex": true, "pgReadOnly": true}, "", "  ")
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(marker, append(receipt, '\n'), 0600))
	t.Log("actual ES 9.5.4: one original PG fact survived duplicate, conflicting body, four concurrent retries and rollover without source/version/sequence change")
}

// M4-05/U-063: PG can fix the old destination before rollover, while the first
// ES attempt has not succeeded. Complete that same legitimate pending fact in
// the old backing index without choosing the new write index or duplicating it.
func TestM405MonitorOriginalIndexFirstWriteAfterRollover(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	c, tx, directory := m405RetainedES(t, ctx)
	marker := filepath.Join(directory, "es", "original-index-first-write-success.json")
	_, err := os.Stat(marker)
	require.ErrorIs(t, err, os.ErrNotExist, "do not replay a successful retained-data scenario")
	_, err = os.Stat(filepath.Join(directory, "es", "immutable-projection-success.json"))
	require.NoError(t, err, "use only the already verified rollover")
	d := m405CommittedESDocument(t, tx.QueryRow(ctx, `SELECT r.id,r.es_index,r.received_at,r.result_json,r.point_id,ro.target_version,ro.policy_version,ro.assignment_version,t.node_id,t.node_ip_id,ro.snapshot_json,r.receipt,r.target_id,r.round_id FROM cdn_monitor_result r JOIN cdn_monitor_round ro ON ro.id=r.round_id JOIN cdn_monitor_target t ON t.id=r.target_id ORDER BY r.id OFFSET 1 LIMIT 1`))
	current, err := c.MonitorResultWriteIndex(ctx)
	require.NoError(t, err)
	require.NotEqual(t, current, d.Index)
	var actual struct {
		Index  string          `json:"_index"`
		ID     string          `json:"_id"`
		Found  bool            `json:"found"`
		Source json.RawMessage `json:"_source"`
	}
	require.True(t, status(c.request(ctx, "GET", "/"+d.Index+"/_doc/"+d.ID, nil, &actual), 404), "the original fact must still be missing before its first successful write")
	require.NoError(t, c.ProjectMonitorResults(ctx, []MonitorResultDocument{d}))
	require.NoError(t, c.request(ctx, "GET", "/"+d.Index+"/_doc/"+d.ID, nil, &actual))
	require.True(t, actual.Found)
	require.Equal(t, d.ID, actual.ID)
	require.Equal(t, d.Index, actual.Index)
	expected, err := monitorDocument(d)
	require.NoError(t, err)
	require.True(t, monitorJSONEqual(expected, actual.Source))
	require.True(t, status(c.request(ctx, "GET", "/"+current+"/_doc/"+d.ID, nil, nil), 404), "the current write index must not receive a second copy")
	receipt, err := json.MarshalIndent(map[string]any{"originalId": d.ID, "originalIndex": d.Index, "currentWriteIndex": current, "missingBeforeFirstSuccessfulWrite": true, "originalSourceReadBack": true, "noCopyInCurrentIndex": true, "pgReadOnly": true}, "", "  ")
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(marker, append(receipt, '\n'), 0600))
	t.Log("actual ES 9.5.4: an existing PG result first projected after rollover into its original persisted backing index, with no copy in the current index")
}

func m405RetainedES(t *testing.T, ctx context.Context) (*Client, pgx.Tx, string) {
	t.Helper()
	path := filepath.Clean(os.Getenv("CDN_M405_ES_READBACK_DEPENDENCIES"))
	require.True(t, filepath.IsAbs(path))
	require.True(t, strings.HasSuffix(path, string(filepath.Separator)+"M4-05-final"+string(filepath.Separator)+"ui-dependencies.json"))
	raw, err := os.ReadFile(path)
	require.NoError(t, err)
	defer clear(raw)
	var deps struct {
		DSN, Database string
		RunID         string `json:"runId"`
		ESConfigFile  string `json:"esConfigFile"`
	}
	require.NoError(t, json.Unmarshal(raw, &deps))
	require.Regexp(t, regexp.MustCompile(`^[a-f0-9]{24}$`), deps.RunID)
	u, err := url.Parse(deps.DSN)
	require.NoError(t, err)
	require.Equal(t, "postgres", u.Scheme)
	require.Equal(t, "127.0.0.1", u.Hostname())
	require.Equal(t, "/cdn_go_m405_ui", u.Path)
	require.Equal(t, "cdn_go_m405_ui", deps.Database)
	require.Equal(t, filepath.Join(filepath.Dir(path), "es", "private.json"), filepath.Clean(deps.ESConfigFile))
	esRaw, err := os.ReadFile(deps.ESConfigFile)
	require.NoError(t, err)
	defer clear(esRaw)
	var es struct {
		RunID, URL, CAFile, Username, Password string
		Container                              string
	}
	require.NoError(t, json.Unmarshal(esRaw, &es))
	require.Equal(t, deps.RunID, es.RunID)
	require.Equal(t, "cdn-go-e2e-"+deps.RunID+"-es", es.Container)
	endpoint, err := url.Parse(es.URL)
	require.NoError(t, err)
	require.Equal(t, "https", endpoint.Scheme)
	require.Equal(t, "127.0.0.1", endpoint.Hostname())
	require.Equal(t, "m405_master", es.Username)
	c, err := New(Config{URL: es.URL, CAFile: es.CAFile, Username: es.Username, Password: es.Password})
	require.NoError(t, err)
	defer c.Close()
	db, err := pgx.Connect(ctx, deps.DSN)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, db.Close(context.Background())) })
	tx, err := db.BeginTx(ctx, pgx.TxOptions{AccessMode: pgx.ReadOnly, IsoLevel: pgx.RepeatableRead})
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, tx.Rollback(context.Background())) })

	return c, tx, filepath.Dir(path)
}

func m405CommittedESDocument(t *testing.T, row pgx.Row) MonitorResultDocument {
	t.Helper()
	var id uint64
	var resultRaw, snapshotRaw []byte
	var d MonitorResultDocument
	require.NoError(t, row.Scan(&id, &d.Index, &d.ReceivedAt, &resultRaw, &d.PointID, &d.TargetVersion, &d.PolicyVersion, &d.AssignmentVersion, &d.NodeID, &d.NodeIPID, &snapshotRaw, &d.Receipt, &d.TargetID, &d.RoundID))
	d.ID = strconv.FormatUint(id, 10)
	var result wire.ProbeResult
	var snapshot struct {
		Assignment *wire.Assignment `json:"assignment"`
	}
	require.NoError(t, json.Unmarshal(resultRaw, &result))
	require.NoError(t, json.Unmarshal(snapshotRaw, &snapshot))
	require.NotNil(t, snapshot.Assignment)
	d.IP, d.Protocol, d.ErrorCode, d.Success, d.LatencyMS, d.CheckedAt = snapshot.Assignment.Ip, snapshot.Assignment.Protocol, result.ErrorCode, result.Success, result.LatencyMs, result.CheckedAt.AsTime()

	return d
}
