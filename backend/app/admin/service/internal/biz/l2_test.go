package biz

import (
	"testing"

	pb "cdn-go/api/gen/go/cdn/service/v1"
	"github.com/stretchr/testify/require"
	"github.com/tx7do/go-utils/trans"
)

func TestM406U065L2ValidationAndWeights(t *testing.T) {
	config := &pb.L2Config{Name: trans.Ptr(" FAKE_M406 config "), AreaId: trans.Ptr(uint64(1)), Mode: trans.Ptr(pb.L2Mode_L2_MODE_CACHE_ONLY), LoadMethod: trans.Ptr(pb.L2LoadMethod_L2_LOAD_METHOD_URL_HASH)}
	require.NoError(t, ValidateL2Config(config))
	require.Equal(t, "FAKE_M406 config", config.GetName())
	config.Mode = nil
	require.Error(t, ValidateL2Config(config))
	config.Mode = trans.Ptr(pb.L2Mode_L2_MODE_GLOBAL)
	config.LoadMethod = trans.Ptr(pb.L2LoadMethod(99))
	require.Error(t, ValidateL2Config(config))
	for _, raw := range []string{`{}`, `{"version":1,"match":{}}`, `{"version":1,"match":{"lua":"return true"}}`, `{"version":1,"match":{"is_overseas":null}}`} {
		require.Error(t, ValidateL2Condition(&pb.L2Condition{Name: trans.Ptr("FAKE_M406 invalid"), ExpressionJson: &raw}))
	}
	condition := &pb.L2Condition{Name: trans.Ptr(" FAKE_M406 condition "), ExpressionJson: trans.Ptr(`{ "version": 1, "match": { "labels": { "any": ["Overseas"] } } }`)}
	require.NoError(t, ValidateL2Condition(condition))
	require.Equal(t, "FAKE_M406 condition", condition.GetName())
	inputs, e := NormalizeL2Members([]*pb.L2MemberInput{{NodeId: 1}, {NodeId: 1, ConditionId: 2}})
	require.NoError(t, e)
	require.Equal(t, uint32(1), inputs[0].GetWeight())
	for _, members := range [][]*pb.L2MemberInput{{nil}, {{NodeId: 0}}, {{NodeId: 1, Weight: trans.Ptr(uint32(0))}}, {{NodeId: 1, Weight: trans.Ptr(uint32(101))}}, {{NodeId: 1}, {NodeId: 1}}, {{NodeId: 1, Weight: trans.Ptr(uint32(2))}, {NodeId: 1, ConditionId: 2, Weight: trans.Ptr(uint32(1))}}} {
		_, e = NormalizeL2Members(members)
		require.Error(t, e)
	}
}

func TestM406U065LabelsExplicitCaseSensitive(t *testing.T) {
	d := &pb.Node{Name: trans.Ptr("FAKE_M406 node"), AreaId: trans.Ptr(uint64(1)), Labels: []string{" Overseas ", "Overseas", "overseas"}}
	require.NoError(t, ValidateNode(d))
	require.Equal(t, []string{"Overseas", "overseas"}, d.Labels)
	d.Labels = []string{" "}
	require.Error(t, ValidateNode(d))
}
