package esx

import (
	"bufio"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

const m405FirstIndex = ".ds-cdn-monitor-result-2026.11.02-000001"
const m405SecondIndex = ".ds-cdn-monitor-result-2026.11.02-000002"

type m405ESFixture struct {
	mu               sync.Mutex
	policy, template map[string]any
	indices          []string
	documents        map[string]json.RawMessage
	creates, puts    int
	failAfterCreate  bool
	wrongIdentity    bool
	concurrentCreate bool
	wrongResult      bool
	deny             bool
}

func m405ESClient(t *testing.T) (*Client, *m405ESFixture) {
	t.Helper()
	f := &m405ESFixture{documents: map[string]json.RawMessage{}}
	client := fakeClient(t, func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		write := func(value any) { require.NoError(t, json.NewEncoder(w).Encode(value)) }
		missing := func() { w.WriteHeader(http.StatusNotFound); write(map[string]any{"status": 404}) }
		if f.deny {
			w.WriteHeader(http.StatusForbidden)
			_, err := io.WriteString(w, "FAKE_M405_REMOTE_CREDENTIAL_MUST_NOT_APPEAR")
			require.NoError(t, err)
			return
		}
		switch {
		case r.URL.Path == "/_ilm/policy/"+monitorPolicy:
			if r.Method == http.MethodPut {
				f.puts++
				var body map[string]any
				require.NoError(t, json.NewDecoder(r.Body).Decode(&body))
				f.policy = body["policy"].(map[string]any)
				write(map[string]bool{"acknowledged": true})
			} else if f.policy == nil {
				missing()
			} else {
				write(map[string]any{monitorPolicy: map[string]any{"policy": f.policy}})
			}
		case r.URL.Path == "/_index_template/"+monitorTemplate:
			if r.Method == http.MethodPut {
				f.puts++
				require.NoError(t, json.NewDecoder(r.Body).Decode(&f.template))
				write(map[string]bool{"acknowledged": true})
			} else if f.template == nil {
				missing()
			} else {
				write(map[string]any{"index_templates": []any{map[string]any{"name": monitorTemplate, "index_template": f.template}}})
			}
		case r.URL.Path == "/_data_stream/"+monitorStream:
			if r.Method == http.MethodPut {
				f.puts++
				f.indices = []string{m405FirstIndex}
				write(map[string]bool{"acknowledged": true})
			} else if len(f.indices) == 0 {
				missing()
			} else {
				indices := make([]map[string]string, 0, len(f.indices))
				for _, index := range f.indices {
					indices = append(indices, map[string]string{"index_name": index})
				}
				write(map[string]any{"data_streams": []any{map[string]any{"name": monitorStream, "template": monitorTemplate, "indices": indices}}})
			}
		case r.URL.Path == "/_bulk":
			require.Equal(t, "application/x-ndjson", r.Header.Get("Content-Type"))
			require.Empty(t, r.URL.Query().Get("refresh"))
			scanner := bufio.NewScanner(r.Body)
			items := []any{}
			for scanner.Scan() {
				var header map[string]map[string]string
				require.NoError(t, json.Unmarshal(scanner.Bytes(), &header))
				require.Len(t, header, 1)
				action, ok := header["update"]
				require.True(t, ok, "ES backing indices reject append-only index/create operations")
				require.Len(t, action, 2)
				require.True(t, scanner.Scan())
				var upsert struct {
					Script         map[string]string `json:"script"`
					ScriptedUpsert bool              `json:"scripted_upsert"`
					Upsert         json.RawMessage   `json:"upsert"`
					Doc            json.RawMessage   `json:"doc"`
				}
				require.NoError(t, json.Unmarshal(scanner.Bytes(), &upsert))
				require.Equal(t, map[string]string{"lang": "painless", "source": "ctx.op = 'noop'"}, upsert.Script)
				require.False(t, upsert.ScriptedUpsert, "new documents must use the exact upsert rather than run the noop")
				require.NotEmpty(t, upsert.Upsert)
				require.Empty(t, upsert.Doc, "existing documents must never receive a partial update")
				index, id := action["_index"], action["_id"]
				key := index + "/" + id
				status := http.StatusCreated
				item := map[string]any{"_index": index, "_id": id, "result": "created"}
				if _, exists := f.documents[key]; exists {
					status = http.StatusOK
					item["result"] = "noop"
					if f.concurrentCreate {
						status = http.StatusConflict
						delete(item, "result")
						item["error"] = map[string]string{"type": "version_conflict_engine_exception"}
					}
				} else {
					f.documents[key] = append(json.RawMessage(nil), upsert.Upsert...)
					f.creates++
				}
				if f.wrongIdentity {
					item["_index"] = ".ds-foreign-000001"
				}
				if f.wrongResult {
					item["result"] = "updated"
				}
				item["status"] = status
				items = append(items, map[string]any{"update": item})
			}
			require.NoError(t, scanner.Err())
			if f.failAfterCreate {
				f.failAfterCreate = false
				w.WriteHeader(http.StatusServiceUnavailable)
				write(map[string]any{"status": 503})
			} else {
				write(map[string]any{"items": items})
			}
		case strings.Contains(r.URL.Path, "/_doc/"):
			parts := strings.Split(strings.TrimPrefix(r.URL.Path, "/"), "/_doc/")
			require.Len(t, parts, 2)
			value, exists := f.documents[parts[0]+"/"+parts[1]]
			if !exists {
				missing()
			} else {
				write(map[string]any{"_index": parts[0], "_id": parts[1], "found": true, "_source": value})
			}
		default:
			t.Errorf("unexpected ES resource: %s %s", r.Method, r.URL.Path)
			missing()
		}
	})
	return client, f
}

func m405ESDocument(index string) MonitorResultDocument {
	now := time.Date(2026, time.November, 2, 1, 2, 3, 123456789, time.UTC)
	return MonitorResultDocument{
		ID: "9007199254741011", Index: index, ReceivedAt: now, CheckedAt: now.Add(-time.Second),
		PointID: 9007199254741001, TargetID: 2, RoundID: 3, TargetVersion: 4, PolicyVersion: 5, AssignmentVersion: 6,
		NodeID: 9007199254741007, IP: "192.0.2.10", Protocol: "HTTP", Receipt: "LATE", ErrorCode: "HTTP_STATUS", LatencyMS: 3,
	}
}

// M4-05/U-063: a lost acknowledgement and rollover must retry the original
// immutable result, keeping bigint identities and original late-receipt detail.
func TestM405ESMonitorProjectionRetainsIndexAcrossLostAckAndRollover(t *testing.T) {
	c, f := m405ESClient(t)
	index, err := c.MonitorResultWriteIndex(t.Context())
	require.NoError(t, err)
	require.Equal(t, m405FirstIndex, index)
	document := m405ESDocument(index)
	f.failAfterCreate = true
	require.Error(t, c.ProjectMonitorResults(t.Context(), []MonitorResultDocument{document}))
	f.indices = append(f.indices, m405SecondIndex)
	require.NoError(t, c.ProjectMonitorResults(t.Context(), []MonitorResultDocument{document}))
	require.Equal(t, 1, f.creates)
	require.Len(t, f.documents, 1)
	var actual map[string]any
	require.NoError(t, json.Unmarshal(f.documents[index+"/"+document.ID], &actual))
	require.Equal(t, document.ID, actual["document_id"])
	require.Equal(t, "9007199254741001", actual["point_id"])
	require.Equal(t, "LATE", actual["receipt"])
	require.Equal(t, document.ReceivedAt.Format(time.RFC3339Nano), actual["@timestamp"])
	newIndex, err := c.MonitorResultWriteIndex(t.Context())
	require.NoError(t, err)
	require.Equal(t, m405SecondIndex, newIndex)
	require.Equal(t, 3, f.puts, "an existing policy/template/stream is not overwritten")
	// The old API remains restricted to its original telemetry resource contract.
	require.Error(t, c.Write(t.Context(), monitorStream, strings.Repeat("a", 64), 1, []byte(`{}`)))
}

func TestM405ESMonitorProjectionRejectsConflictAndMissingOriginalIndex(t *testing.T) {
	c, f := m405ESClient(t)
	index, err := c.MonitorResultWriteIndex(t.Context())
	require.NoError(t, err)
	document := m405ESDocument(index)
	require.NoError(t, c.ProjectMonitorResults(t.Context(), []MonitorResultDocument{document}))
	document.Success = true
	require.ErrorContains(t, c.ProjectMonitorResults(t.Context(), []MonitorResultDocument{document}), "MONITOR_ES_DOCUMENT_CONFLICT")
	require.Equal(t, 1, f.creates)
	var retained map[string]any
	require.NoError(t, json.Unmarshal(f.documents[index+"/"+document.ID], &retained))
	require.Equal(t, false, retained["success"], "a conflicting retry must leave the original fact intact")
	f.indices = []string{m405SecondIndex}
	require.ErrorContains(t, c.ProjectMonitorResults(t.Context(), []MonitorResultDocument{document}), "MONITOR_ES_ORIGINAL_INDEX_UNAVAILABLE")
	require.Equal(t, 1, f.creates)
}

// M4-05/U-063: a concurrent first insert can conflict, but an unexpected
// mutating result must never be accepted as an immutable acknowledgement.
func TestM405ESMonitorProjectionChecksNoopAndConcurrentConflict(t *testing.T) {
	c, f := m405ESClient(t)
	index, err := c.MonitorResultWriteIndex(t.Context())
	require.NoError(t, err)
	document := m405ESDocument(index)
	require.NoError(t, c.ProjectMonitorResults(t.Context(), []MonitorResultDocument{document}))
	f.concurrentCreate = true
	require.NoError(t, c.ProjectMonitorResults(t.Context(), []MonitorResultDocument{document}))
	different := document
	different.Success = true
	require.ErrorContains(t, c.ProjectMonitorResults(t.Context(), []MonitorResultDocument{different}), "MONITOR_ES_DOCUMENT_CONFLICT")
	f.concurrentCreate = false
	f.wrongResult = true
	require.Error(t, c.ProjectMonitorResults(t.Context(), []MonitorResultDocument{document}))
	require.Equal(t, 1, f.creates)
}

func TestM405ESMonitorProjectionValidatesBeforeEffectsAndRejectsFalseSuccess(t *testing.T) {
	c, f := m405ESClient(t)
	document := m405ESDocument("")
	require.ErrorContains(t, c.ProjectMonitorResults(t.Context(), []MonitorResultDocument{document}), "MONITOR_ES_DOCUMENT_INVALID")
	require.Zero(t, f.puts)
	require.Zero(t, f.creates)
	index, err := c.MonitorResultWriteIndex(t.Context())
	require.NoError(t, err)
	document.Index = index
	f.wrongIdentity = true
	require.ErrorContains(t, c.ProjectMonitorResults(t.Context(), []MonitorResultDocument{document}), "MONITOR_ES_BULK_IDENTITY_INVALID")
	f.deny = true
	err = c.ProjectMonitorResults(t.Context(), []MonitorResultDocument{document})
	require.Error(t, err)
	require.NotContains(t, err.Error(), "REMOTE_CREDENTIAL")
}

func TestM405ESMonitorPreparationDoesNotOverwriteDestructiveOrDriftedConfiguration(t *testing.T) {
	t.Run("delete policy", func(t *testing.T) {
		c, f := m405ESClient(t)
		f.policy = map[string]any{"phases": map[string]any{"delete": map[string]any{}}}
		_, err := c.MonitorResultWriteIndex(t.Context())
		require.ErrorContains(t, err, "MONITOR_ES_POLICY_INCOMPATIBLE")
		require.Zero(t, f.puts)
	})
	t.Run("changed template", func(t *testing.T) {
		c, f := m405ESClient(t)
		_, err := c.MonitorResultWriteIndex(t.Context())
		require.NoError(t, err)
		f.template["template"].(map[string]any)["mappings"].(map[string]any)["dynamic"] = "true"
		_, err = c.MonitorResultWriteIndex(t.Context())
		require.ErrorContains(t, err, "MONITOR_ES_TEMPLATE_INCOMPATIBLE")
		require.Equal(t, 3, f.puts)
	})
}
