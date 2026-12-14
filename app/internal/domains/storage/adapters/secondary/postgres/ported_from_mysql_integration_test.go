//go:build integration

package postgres

import (
	"testing"
	"time"

	"github.com/Anthony-Bible/password-exchange/app/internal/domains/storage/domain"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Contracts that were pinned only by the removed MySQL adapter's tests (#570).

func TestIntegration_DeleteUploadSession_RemovesOnlyThatSessionAndUnknownIsNoOp(t *testing.T) {
	_, repo := startAdapter(t)
	require.NoError(t, repo.CreateUploadSession(ctx, validSession("s1", "f1")))
	require.NoError(t, repo.CreateUploadSession(ctx, validSession("s2", "f2")))

	require.NoError(t, repo.DeleteUploadSession(ctx, "s1"))

	_, err := repo.GetUploadSession(ctx, "s1")
	assert.ErrorIs(t, err, domain.ErrUploadSessionNotFound)
	_, err = repo.GetUploadSession(ctx, "s2")
	assert.NoError(t, err, "other sessions must survive")

	assert.NoError(t, repo.DeleteUploadSession(ctx, "s1"), "deleting again is a no-op")
	assert.NoError(t, repo.DeleteUploadSession(ctx, "never-existed"), "deleting an unknown session is a no-op")
}

func TestIntegration_SelectMessageByUniqueID_ReturnsStoredMessageWithoutCountingAView(t *testing.T) {
	_, repo := startAdapter(t)
	exp := time.Now().Add(24 * time.Hour)
	m := validMessage("sel-1")
	m.RecipientEmail = "to@example.com"
	m.ExpiresAt = &exp
	require.NoError(t, repo.InsertMessage(m))

	for i := 0; i < 2; i++ {
		got, err := repo.SelectMessageByUniqueID("sel-1")
		require.NoError(t, err)
		assert.Equal(t, m.Content, got.Content)
		assert.Equal(t, "to@example.com", got.RecipientEmail)
		assert.Equal(t, 0, got.ViewCount, "select must not count a view")
		require.NotNil(t, got.ExpiresAt)
		assert.True(t, got.ExpiresAt.Equal(exp.Truncate(time.Microsecond)))
	}

	_, err := repo.SelectMessageByUniqueID("missing")
	assert.ErrorIs(t, err, domain.ErrMessageNotFound)
}
