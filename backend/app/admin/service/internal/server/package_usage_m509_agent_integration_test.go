//go:build integration

package server

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"strconv"
	"testing"
	"time"

	agentpb "cdn-go/api/gen/go/cdn/agent/service/v1"
	"cdn-go/app/admin/service/internal/biz"
	"cdn-go/app/admin/service/internal/data/ent"
	"cdn-go/app/admin/service/internal/data/ent/node"
	"cdn-go/app/admin/service/internal/data/ent/nodeagent"
	"cdn-go/app/admin/service/internal/data/ent/nodeconfigversion"
	"cdn-go/pkg/agentproto"
	"cdn-go/pkg/configbundle"
	"cdn-go/pkg/crypto"
	"cdn-go/pkg/l2policy"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"
)

const m509UsageConfigVersion = 1

type m509UsagePlacement struct {
	ingress  []*ent.Node
	upstream *ent.Node
	l2       *ent.L2Config
	packages []*ent.UserPackage
}

// Persist test-owned signed policy as pending. The real Agent routes download
// it, verify it against the test master's signer, and confirm application.
func (p m509UsagePlacement) publish(t *testing.T, ctx context.Context, tx *ent.Tx, keys *crypto.Keyring, signer ed25519.PrivateKey, now time.Time) {
	t.Helper()
	l2ID, upstreamID := strconv.FormatUint(p.l2.ID, 10), strconv.FormatUint(p.upstream.ID, 10)
	l2 := &configbundle.L2Snapshot{
		Configs: []configbundle.L2Config{{
			ID: l2ID, Mode: string(p.l2.Mode), LoadMethod: string(p.l2.LoadMethod),
			Members: []l2policy.Member{{NodeID: upstreamID, Weight: 1}},
		}},
		Nodes: []configbundle.L2Node{{ID: upstreamID, MainIP: p.upstream.MainIP, ProbePort: 80, Available: true}},
	}
	trusted := make([]configbundle.L1Peer, 0, len(p.ingress))
	for _, n := range p.ingress {
		trusted = append(trusted, configbundle.L1Peer{ID: strconv.FormatUint(n.ID, 10), IPs: []string{n.MainIP}})
	}
	for _, n := range append(p.ingress, p.upstream) {
		nodeID, areaID := strconv.FormatUint(n.ID, 10), strconv.FormatUint(n.AreaID, 10)
		nodeType := string(*n.Type)
		key := make([]byte, 32)
		_, err := rand.Read(key)
		require.NoError(t, err)
		bundle := configbundle.Empty(configbundle.Node{ID: nodeID, Type: nodeType, AreaID: areaID, Name: n.Name, IPs: []string{n.MainIP}},
			configbundle.Keys{Day: now.Format("2006-01-02"), Current: base64.RawURLEncoding.EncodeToString(key)})
		clear(key)
		bundle.SchemaVersion = configbundle.L2SchemaVersion
		bundle.Node.L2Policy = &configbundle.L2NodePolicy{
			Context:   l2policy.Context{AreaID: areaID, Labels: []string{}},
			TrustedL1: []configbundle.L1Peer{},
		}
		if *n.Type == node.TypeL1 {
			bundle.L2 = l2
		} else {
			bundle.Node.L2Policy.TrustedL1 = trusted
		}
		for _, pkg := range p.packages {
			id := strconv.FormatUint(pkg.ID, 10)
			site := configbundle.HTTPSitePolicy{
				SitePolicy: configbundle.SitePolicy{
					ID: id, UserID: strconv.FormatUint(pkg.UserID, 10), UserPackageID: id,
					Hosts: []string{"site-" + id + ".m509-usage.invalid"}, HTTPPorts: []int{80}, HTTPSPorts: []int{},
					DisableReasons: []string{}, LogOptions: configbundle.LogOptions{RequestBodyLimitKiB: 4},
				},
				Origin: configbundle.OriginPolicy{
					Address: "192.0.2.250", Protocol: "HTTP", HTTPPort: 80, HTTPSPort: 443, HostMode: "REQUEST_HOST",
				},
				Cache: configbundle.CachePolicy{Rules: []configbundle.CacheRule{}},
			}
			if *n.Type == node.TypeL1 {
				site.L2ConfigID = l2ID
			}
			raw, err := json.Marshal(site)
			require.NoError(t, err)
			bundle.Sites = append(bundle.Sites, raw)
		}
		m509UsagePublishNode(t, ctx, tx, keys, signer, n, bundle, now)
	}
}

func m509UsagePublishNode(t *testing.T, ctx context.Context, tx *ent.Tx, keys *crypto.Keyring, signer ed25519.PrivateKey, n *ent.Node, bundle configbundle.Bundle, now time.Time) {
	t.Helper()
	credential := make([]byte, agentproto.CredentialBytes)
	defer clear(credential)
	_, err := rand.Read(credential)
	require.NoError(t, err)
	sealed, err := keys.Seal(biz.NodeAgentCredentialAAD(n.ID), credential)
	require.NoError(t, err)
	require.NoError(t, tx.NodeAgent.Create().SetNodeID(n.ID).SetInstallationID(uuid.NewString()).SetRegistrationRequestID(uuid.NewString()).
		SetCredentialHash(agentproto.CredentialHash(credential)).SetCredentialCiphertext(sealed).SetReportedIps([]string{n.MainIP}).
		SetAgentVersion("TEST ONLY M509").SetOpenrestyVersion("TEST ONLY M509").SetOs("linux").SetArch("amd64").
		SetSupportedSchemaVersions([]uint32{1, 2}).SetCapabilities(configbundle.RequiredCapabilities(bundle)).Exec(ctx))
	raw, err := configbundle.Encode(bundle)
	require.NoError(t, err)
	defer clear(raw)
	meta := configbundle.Metadata{
		NodeID: n.ID, Version: m509UsageConfigVersion, Schema: bundle.SchemaVersion,
		SHA256: configbundle.SHA256(raw), Size: int64(len(raw)),
	}
	signature, err := configbundle.Sign(signer, meta)
	require.NoError(t, err)
	ciphertext, err := keys.Seal(biz.ConfigBlobAAD(meta.SHA256), raw)
	require.NoError(t, err)
	require.NoError(t, tx.ConfigBlob.Create().SetID(meta.SHA256).SetSize(meta.Size).SetContentCiphertext(ciphertext).Exec(ctx))
	// A synthetic publication has one generation and follows the normal
	// download/result transition before any monitored sample is accepted.
	event := tx.ChangeOutbox.Create().SetResourceType("node").SetResourceID(strconv.FormatUint(n.ID, 10)).
		SetReason("TEST_ONLY_M509_BROWSER_USAGE").SetNodeIds([]uint64{n.ID}).SetCreatedAt(now).SaveX(ctx)
	require.NoError(t, tx.ConfigState.Create().SetNodeID(n.ID).SetDesiredVersion(meta.Version).
		SetRequestedGeneration(event.ID).SetBuiltGeneration(event.ID).Exec(ctx))
	require.NoError(t, tx.NodeConfigVersion.Create().SetNodeID(n.ID).SetVersion(meta.Version).SetGeneration(event.ID).
		SetBlobSha256(meta.SHA256).SetSchemaVersion(meta.Schema).SetSignature(signature).SetCreatedAt(now).Exec(ctx))
}

type m509UsageMachine struct {
	client *http.Client
	base   string
	keys   *crypto.Keyring
}

type m509UsageIdentity struct {
	nodeID     uint64
	version    uint64
	digest     string
	credential []byte
}

func (m m509UsageMachine) identity(t *testing.T, ctx context.Context, client *ent.Client, name string) m509UsageIdentity {
	t.Helper()
	n := client.Node.Query().Where(node.NameEQ(name)).OnlyX(ctx)
	record := client.NodeAgent.Query().Where(nodeagent.NodeIDEQ(n.ID)).OnlyX(ctx)
	version := client.NodeConfigVersion.Query().
		Where(nodeconfigversion.NodeIDEQ(n.ID), nodeconfigversion.VersionEQ(m509UsageConfigVersion)).OnlyX(ctx)
	key, err := m.keys.Open(biz.NodeAgentCredentialAAD(n.ID), record.CredentialCiphertext)
	require.NoError(t, err)
	return m509UsageIdentity{nodeID: n.ID, version: version.Version, digest: version.BlobSha256, credential: key}
}

func (m m509UsageMachine) send(t *testing.T, ctx context.Context, identity m509UsageIdentity, method, path string, message proto.Message) ([]byte, http.Header) {
	t.Helper()
	var body []byte
	if message != nil {
		var err error
		body, err = agentproto.Encode(message)
		require.NoError(t, err)
		defer clear(body)
	}
	nonce, err := agentproto.NewNonce()
	require.NoError(t, err)
	stamp := strconv.FormatInt(time.Now().Unix(), 10)
	signature, err := agentproto.Sign(agentproto.Request{
		NodeID: identity.nodeID, Method: method, Path: path, Timestamp: stamp, Nonce: nonce, Body: body,
	}, identity.credential)
	require.NoError(t, err)
	request, err := http.NewRequestWithContext(ctx, method, m.base+path, bytes.NewReader(body))
	require.NoError(t, err)
	request.Header.Set(agentproto.HeaderNodeID, strconv.FormatUint(identity.nodeID, 10))
	request.Header.Set(agentproto.HeaderTimestamp, stamp)
	request.Header.Set(agentproto.HeaderNonce, nonce)
	request.Header.Set(agentproto.HeaderSignature, signature)
	if message != nil {
		request.Header.Set("Content-Type", "application/json")
	}
	response, err := m.client.Do(request)
	require.NoError(t, err)
	defer func() { require.NoError(t, response.Body.Close()) }()
	if response.StatusCode != http.StatusOK {
		// The real route gives a bounded reason without echoing the signed request.
		var failure struct{ Reason string }
		_ = json.NewDecoder(io.LimitReader(response.Body, 4096)).Decode(&failure)
		t.Fatalf("%s %s returned %d (%s)", method, path, response.StatusCode, failure.Reason)
	}
	limit := int64(agentproto.MaxBodyBytes)
	if method == http.MethodGet {
		limit = configbundle.MaxCompressedBytes
	}
	raw, err := io.ReadAll(io.LimitReader(response.Body, limit+1))
	require.NoError(t, err)
	require.LessOrEqual(t, int64(len(raw)), limit)
	return raw, response.Header
}

func (m m509UsageMachine) apply(t *testing.T, ctx context.Context, client *ent.Client, fixture m509UsageBrowserFixture, signingKey ed25519.PrivateKey) {
	t.Helper()
	public := signingKey.Public().(ed25519.PublicKey)
	for _, name := range []string{m509UsageL1Sampled, m509UsageL1Peer, m509UsageL2} {
		id := m.identity(t, ctx, client, name)
		defer clear(id.credential)
		path := "/agent/v1/configs/" + strconv.FormatUint(id.version, 10)
		wire, headers := m.send(t, ctx, id, http.MethodGet, path, nil)
		defer clear(wire)
		require.Equal(t, id.digest, headers.Get(configbundle.HeaderSHA256))
		schema, err := strconv.ParseUint(headers.Get(configbundle.HeaderSchema), 10, 32)
		require.NoError(t, err)
		meta := configbundle.Metadata{NodeID: id.nodeID, Version: id.version, Schema: uint32(schema),
			SHA256: id.digest, Size: int64(len(wire)), Signature: headers.Get(configbundle.HeaderSignature)}
		require.NoError(t, configbundle.Verify(public, meta, wire))
		bundle, err := configbundle.Decode(wire)
		require.NoError(t, err)
		require.Len(t, bundle.Sites, 2)
		for i, pkg := range []m509UsageBrowserPackage{fixture.ZeroPackage, fixture.PartialPackage} {
			site, err := configbundle.ParseV2Site(bundle.Sites[i])
			require.NoError(t, err)
			require.Equal(t, pkg.ID, site.UserPackageID)
		}
		m.send(t, ctx, id, http.MethodPost, path+"/result", &agentpb.ConfigResultRequest{Version: id.version, Status: "APPLIED"})
	}
}

func (m m509UsageMachine) refresh(t *testing.T, ctx context.Context, client *ent.Client, fixture m509UsageBrowserFixture) {
	t.Helper()
	zeroID, err := agentproto.ParseID(fixture.ZeroPackage.ID)
	require.NoError(t, err)
	partialID, err := agentproto.ParseID(fixture.PartialPackage.ID)
	require.NoError(t, err)
	require.Equal(t, m509UsageZero, client.UserPackage.GetX(ctx, zeroID).Name)
	require.Equal(t, m509UsagePartial, client.UserPackage.GetX(ctx, partialID).Name)
	now := time.Now().UTC()
	minute := now.Truncate(time.Minute).Add(-time.Minute)
	for _, name := range []string{m509UsageL1Sampled, m509UsageL1Peer, m509UsageL2} {
		id := m.identity(t, ctx, client, name)
		defer clear(id.credential)
		request := &agentpb.HeartbeatRequest{
			AppliedVersion: id.version, AgentVersion: "TEST ONLY M509", OpenrestyVersion: "TEST ONLY M509",
			SupportedSchemaVersions: []uint32{1, 2}, Capabilities: []string{configbundle.L2Capability}, Metrics: &agentpb.Metrics{},
		}
		if name != m509UsageL2 {
			activity := &agentpb.PackageActivity{
				ConfigVersion: id.version, ConfigSha256: id.digest, SampledAt: timestamppb.New(now),
			}
			add := func(packageID, connections, sent uint64) {
				activity.Connections = append(activity.Connections, &agentpb.PackageConnectionSample{
					UserPackageId: packageID, Connections: proto.Uint64(connections),
				})
				activity.TrafficMinutes = append(activity.TrafficMinutes, &agentpb.PackageTrafficMinute{
					UserPackageId: packageID, Minute: timestamppb.New(minute), BytesOut: proto.Uint64(sent),
				})
			}
			add(zeroID, 0, 0)
			if name == m509UsageL1Sampled {
				add(partialID, 7, 900)
			}
			request.PackageActivity = activity
		}
		m.send(t, ctx, id, http.MethodPost, "/agent/v1/heartbeat", request)
		if name == m509UsageL2 {
			_, err := client.NodePackageActivity.Get(ctx, id.nodeID)
			require.True(t, ent.IsNotFound(err), "internal L2 remains online without visitor evidence")
			continue
		}
		stored := client.NodePackageActivity.GetX(ctx, id.nodeID)
		require.Equal(t, id.version, stored.ConfigVersion)
		require.Equal(t, id.digest, stored.ConfigSha256)
		connections := map[uint64]uint64{zeroID: 0}
		if name == m509UsageL1Sampled {
			connections[partialID] = 7
			require.Contains(t, stored.TrafficMinutes[partialID], minute.Unix())
			require.EqualValues(t, 900, stored.TrafficMinutes[partialID][minute.Unix()])
		} else {
			require.NotContains(t, stored.TrafficMinutes, partialID)
		}
		require.Equal(t, connections, stored.Connections)
		require.Contains(t, stored.TrafficMinutes[zeroID], minute.Unix())
		require.Zero(t, stored.TrafficMinutes[zeroID][minute.Unix()])
	}
}
