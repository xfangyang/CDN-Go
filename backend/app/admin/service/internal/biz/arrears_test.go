package biz

import (
	"strings"
	"testing"
	"time"

	pb "cdn-go/api/gen/go/cdn/service/v1"

	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/types/known/timestamppb"
)

func TestM508ReceivableOverdue(t *testing.T) {
	// R-FIN-07. An unsettled receivable becomes overdue when two hours have elapsed.
	dueAt := time.Date(2026, time.November, 12, 23, 30, 0, 0, time.UTC)
	boundary := dueAt.Add(2 * time.Hour)
	settledDuringGrace := dueAt.Add(time.Hour)
	settledAfterGrace := boundary.Add(time.Minute)
	tests := []struct {
		name      string
		now       time.Time
		settledAt *time.Time
		want      bool
	}{
		{"before due", dueAt.Add(-time.Second), nil, false},
		{"at due", dueAt, nil, false},
		{"within grace", boundary.Add(-time.Nanosecond), nil, false},
		{"at grace boundary", boundary, nil, true},
		{"after grace", boundary.Add(time.Nanosecond), nil, true},
		{"settled during grace", boundary, &settledDuringGrace, false},
		{"settled after grace", settledAfterGrace, &settledAfterGrace, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			require.Equal(t, tt.want, ReceivableOverdue(dueAt, tt.settledAt, tt.now))
		})
	}
}

func TestM508ReceivableInputs_U079(t *testing.T) {
	past := time.Date(2000, time.January, 1, 12, 30, 0, 1, time.UTC)
	due, err := ReceivableDueAt(timestamppb.New(past))
	require.NoError(t, err)
	require.Equal(t, past, due)
	for _, invalid := range []*timestamppb.Timestamp{nil, {Nanos: -1}, {Seconds: 253402300800}} {
		_, err = ReceivableDueAt(invalid)
		require.True(t, pb.IsFinanceErrorReasonInvalidRequest(err), "%v", err)
	}

	unicodeRemark := strings.Repeat("注", 512)
	got, err := ReceivableNote(" "+unicodeRemark+"\t", false)
	require.NoError(t, err)
	require.Equal(t, unicodeRemark, got)
	got, err = ReceivableNote("\t", false)
	require.NoError(t, err)
	require.Empty(t, got)
	_, err = ReceivableNote(" \t\u3000", true)
	require.True(t, pb.IsFinanceErrorReasonReasonRequired(err), "%v", err)
	for _, invalid := range []string{unicodeRemark + "释", "说明\x00", "\xff"} {
		_, err = ReceivableNote(invalid, true)
		require.True(t, pb.IsFinanceErrorReasonInvalidRequest(err), "%v", err)
	}
}
