package data

import (
	"bytes"
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"cdn-go/app/admin/service/internal/data/enttest"
)

type failingArchiveFile struct {
	bytes.Buffer
	syncErr  error
	closeErr error
	closed   bool
}

func (f *failingArchiveFile) Sync() error { return f.syncErr }

func (f *failingArchiveFile) Close() error {
	f.closed = true
	return f.closeErr
}

// M0-02: Sync or Close failure must be observable and keep all database rows.
func TestAuditLogArchiveM002_DurabilityFailureKeepsRows(t *testing.T) {
	syncFailure := errors.New("fake archive sync failure")
	closeFailure := errors.New("fake archive close failure")
	for _, tc := range []struct {
		name     string
		syncErr  error
		closeErr error
	}{
		{name: "sync", syncErr: syncFailure},
		{name: "close", closeErr: closeFailure},
		{name: "sync and close", syncErr: syncFailure, closeErr: closeFailure},
	} {
		t.Run(tc.name, func(t *testing.T) {
			repo := newAuditLogArchiveRepoSqlite(t)
			ctx := enttest.NewSystemViewerCtx(context.Background())
			seedOneRowPerAuditTable(t, repo.client, ctx, "failure")
			before := auditTableCounts(t, repo.client, ctx)
			var files []*failingArchiveFile
			repo.openFile = func(string) (archiveFile, error) {
				f := &failingArchiveFile{syncErr: tc.syncErr, closeErr: tc.closeErr}
				files = append(files, f)
				return f, nil
			}

			results, err := repo.ArchiveExpired(ctx, time.Now().Add(time.Hour), t.TempDir())
			require.Error(t, err)
			if tc.syncErr != nil {
				require.ErrorIs(t, err, tc.syncErr)
			}
			if tc.closeErr != nil {
				require.ErrorIs(t, err, tc.closeErr)
			}
			require.Empty(t, results)
			require.Equal(t, before, auditTableCounts(t, repo.client, ctx))
			require.Len(t, files, 6, "one failed table must not skip the other tables")
			for _, f := range files {
				require.True(t, f.closed, "close must also run after a sync failure")
				require.NotZero(t, f.Len())
			}
		})
	}
}

// M0-02: Do not lose the write error when closing the file also fails.
func TestWriteArchiveRowsM002_PreservesEncodeAndCloseErrors(t *testing.T) {
	closeFailure := errors.New("fake archive close failure")
	f := &failingArchiveFile{closeErr: closeFailure}
	err := writeArchiveRows(f, []any{make(chan int)})
	require.ErrorContains(t, err, "unsupported type")
	require.ErrorIs(t, err, closeFailure)
	require.True(t, f.closed)
}
