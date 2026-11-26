//go:build integration

package repositories

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestLogoSetReplaceListAndDelete(t *testing.T) {
	store := newTestStore(t)
	repo := NewLogoRepository(store)
	ctx := context.Background()

	_, err := repo.Get(ctx, "safran")
	assert.ErrorIs(t, err, ErrNotFound)

	first, err := repo.Set(ctx, "safran", "Safran", []byte("one"), "11111111-1111-4111-8111-111111111111")
	require.NoError(t, err)
	second, err := repo.Set(ctx, "safran", "SAFRAN", []byte("two"), "")
	require.NoError(t, err)
	assert.Equal(t, "SAFRAN", second.Company, "a new logo replaces the old one, with the name last typed")
	assert.False(t, second.UpdatedAt.Before(first.UpdatedAt))

	data, err := repo.Get(ctx, "safran")
	require.NoError(t, err)
	assert.Equal(t, []byte("two"), data)

	list, err := repo.List(ctx)
	require.NoError(t, err)
	require.Len(t, list, 1)
	assert.Equal(t, "safran", list[0].CompanyKey)

	require.NoError(t, repo.Delete(ctx, "safran"))
	require.NoError(t, repo.Delete(ctx, "safran"), "deleting a logo that is not there is not an error")
	_, err = repo.Get(ctx, "safran")
	assert.ErrorIs(t, err, ErrNotFound)
}
