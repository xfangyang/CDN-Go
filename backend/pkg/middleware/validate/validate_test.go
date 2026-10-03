package validate

import (
	"context"
	"errors"
	"testing"

	kratoserrors "github.com/go-kratos/kratos/v2/errors"
	"github.com/stretchr/testify/require"
)

type testRequest struct {
	err   error
	calls int
}

func (r *testRequest) Validate() error {
	r.calls++
	return r.err
}

// M0-02: Preserve validation, error shape, and handler pass-through behavior.
func TestValidatorM002(t *testing.T) {
	failure := errors.New("fake invalid request")
	for _, tc := range []struct {
		name string
		req  any
		err  error
	}{
		{name: "valid", req: &testRequest{}},
		{name: "invalid", req: &testRequest{err: failure}, err: failure},
		{name: "no validator", req: struct{}{}},
		{name: "nil request", req: nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := context.Background()
			called := false
			handler := Validator()(func(gotCtx context.Context, gotReq any) (any, error) {
				called = true
				require.Equal(t, ctx, gotCtx)
				require.Equal(t, tc.req, gotReq)
				return "response", nil
			})
			reply, err := handler(ctx, tc.req)
			if req, ok := tc.req.(*testRequest); ok {
				require.Equal(t, 1, req.calls)
			}
			if tc.err != nil {
				require.False(t, called)
				require.Nil(t, reply)
				require.ErrorIs(t, err, tc.err)
				converted := kratoserrors.FromError(err)
				require.EqualValues(t, 400, converted.Code)
				require.Equal(t, "VALIDATOR", converted.Reason)
				require.Equal(t, tc.err.Error(), converted.Message)
				return
			}
			require.True(t, called)
			require.NoError(t, err)
			require.Equal(t, "response", reply)
		})
	}

	t.Run("handler error preserved", func(t *testing.T) {
		handler := Validator()(func(context.Context, any) (any, error) {
			return "partial response", failure
		})
		reply, err := handler(context.Background(), &testRequest{})
		require.Equal(t, "partial response", reply)
		require.ErrorIs(t, err, failure)
	})
}
