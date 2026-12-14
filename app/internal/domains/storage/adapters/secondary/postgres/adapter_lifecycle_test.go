package postgres

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/Anthony-Bible/password-exchange/app/internal/domains/storage/domain"
	"github.com/Anthony-Bible/password-exchange/app/internal/domains/storage/ports/contracts"
	"github.com/Anthony-Bible/password-exchange/app/internal/shared/logging/logtest"
	"github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Lifecycle and transaction-rollback contracts that used to be pinned only by
// the removed MySQL adapter's unit tests (#570).

func TestPostgresAdapter_CloseIsIdempotent(t *testing.T) {
	t.Parallel()
	a, mock := newAdapterForTest(t)
	mock.ExpectClose()

	require.NoError(t, a.Close())
	assert.NoError(t, a.Close(), "second Close must be a no-op")
	assert.NoError(t, mock.ExpectationsWereMet())
}

func TestPostgresAdapter_Ping(t *testing.T) {
	t.Parallel()
	boom := errors.New("connection refused")

	tests := []struct {
		name    string
		pingErr error
		wantErr error
	}{
		{name: "reachable database returns nil"},
		{name: "driver error is a connection error", pingErr: boom, wantErr: domain.ErrDatabaseConnection},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			db, mock, err := sqlmock.New(sqlmock.MonitorPingsOption(true))
			require.NoError(t, err)
			t.Cleanup(func() { _ = db.Close() })
			a := &PostgresAdapter{db: db, logger: logtest.NewNoop(), validator: noopValidator{}}
			mock.ExpectPing().WillReturnError(tc.pingErr)

			err = a.Ping(context.Background())

			if tc.wantErr == nil {
				assert.NoError(t, err)
			} else {
				assert.ErrorIs(t, err, tc.wantErr)
			}
			assert.NoError(t, mock.ExpectationsWereMet())
		})
	}
}

func TestPostgresAdapter_PingAfterCloseIsRepositoryClosed(t *testing.T) {
	t.Parallel()
	a, mock := newAdapterForTest(t)
	mock.ExpectClose()
	require.NoError(t, a.Close())

	assert.ErrorIs(t, a.Ping(context.Background()), domain.ErrRepositoryClosed)
}

func TestAddCompletedPart_RollsBackWhenAStatementFails(t *testing.T) {
	t.Parallel()
	cols := []string{
		"session_id", "file_id", "message_id", "upload_id", "filename", "content_type",
		"total_size", "total_chunks", "status", "encryption_key", "completed_parts", "created_at", "expires_at",
	}
	now := time.Now().UTC()
	part := contracts.UploadSessionPart{PartNumber: 1, ETag: "etag-abc"}

	tests := []struct {
		name   string
		expect func(sqlmock.Sqlmock)
	}{
		{
			name: "select for update fails",
			expect: func(mock sqlmock.Sqlmock) {
				mock.ExpectQuery(`SELECT .+ FROM file_upload_sessions\s+WHERE .+ FOR UPDATE`).
					WithArgs("sess-1").WillReturnError(errSimulatedDB)
			},
		},
		{
			name: "update fails",
			expect: func(mock sqlmock.Sqlmock) {
				mock.ExpectQuery(`SELECT .+ FROM file_upload_sessions\s+WHERE .+ FOR UPDATE`).
					WithArgs("sess-1").
					WillReturnRows(sqlmock.NewRows(cols).AddRow(
						"sess-1", "file-1", "msg-1", "up-1", "f.bin", "application/octet-stream",
						int64(10), 1, "pending", nil, "[]", now, now.Add(time.Hour)))
				mock.ExpectExec(`UPDATE file_upload_sessions SET completed_parts`).
					WithArgs(`[{"PartNumber":1,"ETag":"etag-abc"}]`, "sess-1").
					WillReturnError(errSimulatedDB)
			},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			a, mock := newAdapterForTest(t)
			mock.ExpectBegin()
			tc.expect(mock)
			mock.ExpectRollback()

			err := a.AddCompletedPart(context.Background(), "sess-1", part)

			assert.ErrorIs(t, err, errSimulatedDB)
			assert.NoError(t, mock.ExpectationsWereMet(), "transaction must be rolled back, not committed")
		})
	}
}
