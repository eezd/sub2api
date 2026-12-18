//go:build integration

package repository

import (
	"errors"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

func TestWorkbenchImageGalleryAndDeletion(t *testing.T) {
	ctx, _, uid, other, key := chatFixture(t)
	r := NewImageWorkbenchRepository(integrationDB)
	in := workbenchRepoInput(key)
	in.Count = 2
	job, _, err := r.Create(ctx, uid, in)
	require.NoError(t, err)
	first, second := workbenchRepoAsset(250), workbenchRepoAsset(500)
	first.Draft, second.Draft = false, false
	for i, a := range []service.WorkbenchAsset{first, second} {
		require.NoError(t, r.SaveItem(ctx, uid, job.ID, service.WorkbenchItem{Position: i, AssetID: &a.ID, Status: "complete"}, &a, func() error { return nil }))
	}
	unexpected := func(service.WorkbenchAsset) error { t.Fatal("unexpected file deletion"); return nil }
	_, err = r.DeleteResult(ctx, uid, job.ID, first.ID, unexpected)
	require.ErrorIs(t, err, service.ErrWorkbenchBusy)
	require.NoError(t, r.Finish(ctx, uid, job.ID, "complete"))
	_, err = r.DeleteResult(ctx, other, job.ID, first.ID, unexpected)
	require.ErrorIs(t, err, service.ErrWorkbenchNotFound)
	jobs, err := r.List(ctx, uid, 1)
	require.NoError(t, err)
	require.Len(t, jobs, 1)
	require.Len(t, jobs[0].Assets, 2)
	require.Equal(t, second.ID, *jobs[0].Items[1].AssetID)
	u, err := r.Usage(ctx, uid)
	require.NoError(t, err)
	failure := errors.New("storage unavailable")
	_, err = r.DeleteResult(ctx, uid, job.ID, first.ID, func(service.WorkbenchAsset) error { return failure })
	require.ErrorIs(t, err, failure)
	unchanged, err := r.Usage(ctx, uid)
	require.NoError(t, err)
	require.Equal(t, u, unchanged)
	jobs, err = r.List(ctx, uid, 1)
	require.NoError(t, err)
	detail, err := r.Get(ctx, uid, job.ID)
	require.NoError(t, err)
	for _, snapshot := range []service.WorkbenchJob{jobs[0], detail} {
		require.Len(t, snapshot.Assets, 2)
		for _, a := range snapshot.Assets {
			require.Equal(t, a.ID == first.ID, a.Deleting)
		}
	}
	ref := workbenchRepoInput(key)
	ref.ReferenceIDs = []string{first.ID}
	_, _, err = r.Create(ctx, uid, ref)
	require.Error(t, err)
	retained, err := r.DeleteResult(ctx, uid, job.ID, first.ID, func(a service.WorkbenchAsset) error { require.Equal(t, first.ID, a.ID); return nil })
	require.NoError(t, err)
	require.False(t, retained)
	after, err := r.Usage(ctx, uid)
	require.NoError(t, err)
	require.Equal(t, first.Size+workbenchAssetMetadataBytes(first), u.UsedBytes-after.UsedBytes)
	ref.ReferenceIDs = []string{second.ID}
	_, _, err = r.Create(ctx, uid, ref)
	require.NoError(t, err)
	owner, err := r.AdminImageOwner(ctx, second.ID)
	require.NoError(t, err)
	require.Equal(t, uid, owner)
	for _, kind := range []string{"", "generated", "reference"} {
		images, err := r.AdminImages(ctx, uid, kind, nil)
		require.NoError(t, err)
		require.Len(t, images, 1)
		require.Equal(t, second.ID, images[0].ID)
		require.True(t, images[0].Generated && images[0].Reference)
	}
	retained, err = r.DeleteResult(ctx, uid, job.ID, second.ID, unexpected)
	require.NoError(t, err)
	require.True(t, retained)
	_, err = r.Asset(ctx, uid, second.ID)
	require.NoError(t, err)
	remaining, err := r.Get(ctx, uid, job.ID)
	require.NoError(t, err)
	require.Empty(t, remaining.Items)
}

func TestWorkbenchAdminImageCursor(t *testing.T) {
	ctx, _, uid, _, _ := chatFixture(t)
	r := NewImageWorkbenchRepository(integrationDB)
	remaining := make(map[string]bool)
	for range 32 {
		a := workbenchRepoAsset(10)
		require.NoError(t, r.AddAsset(ctx, uid, a, func() error { return nil }))
		remaining[a.ID] = true
	}
	// 同一时间戳下仍应按 ID 正确翻页，即使游标所指的图片已删除。
	_, err := integrationDB.ExecContext(ctx, `UPDATE image_workbench_assets SET created_at='2025-01-01T00:00:00.123456Z' WHERE user_id=$1`, uid)
	require.NoError(t, err)
	first, err := r.AdminImages(ctx, uid, "reference", nil)
	require.NoError(t, err)
	require.Len(t, first, 30)
	for _, a := range first {
		delete(remaining, a.ID)
	}
	last := first[len(first)-1]
	cursor := &service.WorkbenchImageCursor{CreatedAt: last.CreatedAt, ID: last.ID}
	for _, id := range []string{first[0].ID, last.ID} {
		require.NoError(t, r.DeleteAsset(ctx, uid, id, func(service.WorkbenchAsset) error { return nil }))
	}
	require.NoError(t, r.AddAsset(ctx, uid, workbenchRepoAsset(10), func() error { return nil }))
	second, err := r.AdminImages(ctx, uid, "reference", cursor)
	require.NoError(t, err)
	require.Len(t, second, 2)
	for _, a := range second {
		require.True(t, remaining[a.ID])
		delete(remaining, a.ID)
	}
	require.Empty(t, remaining)
}
