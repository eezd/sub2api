//go:build integration

package repository

import (
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

func TestCanvasRepositoryIsolationRevisionQuotaAndReferences(t *testing.T) {
	ctx, _, a, b, key := chatFixture(t)
	r := NewImageWorkbenchRepository(integrationDB).(*imageWorkbenchRepository)
	keys, err := r.WorkbenchKeys(ctx, a)
	require.NoError(t, err)
	require.NotEmpty(t, keys)
	other, err := r.WorkbenchKeys(ctx, b)
	require.NoError(t, err)
	for _, k := range other {
		require.NotEqual(t, key, k.ID)
	}
	asset := workbenchRepoAsset(20)
	require.NoError(t, r.AddAsset(ctx, a, asset, func() error { return nil }))
	text := "hello"
	in := service.WorkbenchCanvasInput{Name: "canvas", Nodes: []service.WorkbenchNode{{Width: 10, Height: 10, Text: &text}, {Width: 10, Height: 10, AssetID: &asset.ID}}}
	c, err := r.SaveCanvas(ctx, a, "", in)
	require.NoError(t, err)
	require.EqualValues(t, 1, c.Revision)
	usage, err := r.Usage(ctx, a)
	require.NoError(t, err)
	canvasSize, err := service.CanvasLogicalBytes(c)
	require.NoError(t, err)
	require.Equal(t, 20+workbenchAssetMetadataBytes(asset)+canvasSize, usage.UsedBytes)
	// The same media in multiple nodes/canvases is counted only once as an object.
	c2, err := r.SaveCanvas(ctx, a, "", in)
	require.NoError(t, err)
	size2, err := service.CanvasLogicalBytes(c2)
	require.NoError(t, err)
	usage, err = r.Usage(ctx, a)
	require.NoError(t, err)
	require.Equal(t, 20+workbenchAssetMetadataBytes(asset)+canvasSize+size2, usage.UsedBytes)
	list, err := r.Canvases(ctx, b, 1)
	require.NoError(t, err)
	require.Empty(t, list)
	in.Revision = c.Revision
	_, err = r.SaveCanvas(ctx, b, c.ID, in)
	require.ErrorIs(t, err, service.ErrWorkbenchNotFound)
	_, err = r.SaveCanvas(ctx, b, "", in)
	require.ErrorIs(t, err, service.ErrWorkbenchNotFound)
	require.ErrorIs(t, r.DeleteCanvas(ctx, b, c.ID, c.Revision), service.ErrWorkbenchNotFound)
	require.ErrorIs(t, r.DeleteAsset(ctx, a, asset.ID, func(service.WorkbenchAsset) error { t.Fatal("must not remove canvas asset"); return nil }), service.ErrWorkbenchBusy)
	updated, err := r.SaveCanvas(ctx, a, c.ID, in)
	require.NoError(t, err)
	_, err = r.SaveCanvas(ctx, a, c.ID, in)
	require.ErrorIs(t, err, service.ErrWorkbenchConflict)
	require.NoError(t, r.SetCanvasQuota(ctx, b, a, 0))
	var actor, target, previous, limit int64
	require.NoError(t, integrationDB.QueryRowContext(ctx, `SELECT actor_user_id,target_user_id,previous_storage_bytes,storage_bytes FROM image_workbench_quota_audits WHERE target_user_id=$1 ORDER BY id DESC LIMIT 1`, a).Scan(&actor, &target, &previous, &limit))
	require.Equal(t, b, actor)
	require.Equal(t, a, target)
	require.Equal(t, service.WorkbenchStorageLimit, previous)
	require.Zero(t, limit)
	in.Revision = updated.Revision
	in.Name = strings.Repeat("larger", 10)
	_, err = r.SaveCanvas(ctx, a, c.ID, in)
	require.ErrorIs(t, err, service.ErrWorkbenchQuota)
	in.Name = "c"
	in.Nodes = []service.WorkbenchNode{}
	emptySaved, err := r.SaveCanvas(ctx, a, c.ID, in)
	require.NoError(t, err)
	_, err = r.SaveCanvas(ctx, a, "", in)
	require.ErrorIs(t, err, service.ErrWorkbenchQuota)
	require.ErrorIs(t, r.DeleteCanvas(ctx, a, c.ID, c.Revision), service.ErrWorkbenchConflict)
	require.NoError(t, r.DeleteCanvas(ctx, a, c.ID, emptySaved.Revision))
	require.NoError(t, r.DeleteCanvas(ctx, a, c2.ID, c2.Revision))
	require.Error(t, r.DeleteAsset(ctx, a, asset.ID, func(service.WorkbenchAsset) error { return errors.New("injected S3 delete failure") }))
	pending, err := r.Asset(ctx, a, asset.ID)
	require.NoError(t, err)
	require.True(t, pending.Deleting)
	usage, err = r.Usage(ctx, a)
	require.NoError(t, err)
	require.Equal(t, asset.Size+workbenchAssetMetadataBytes(asset), usage.UsedBytes)
	require.NoError(t, r.DeleteAsset(ctx, a, asset.ID, func(service.WorkbenchAsset) error { return nil }))
	usage, err = r.Usage(ctx, a)
	require.NoError(t, err)
	require.Zero(t, usage.UsedBytes)
	quotas, err := r.CanvasQuotas(ctx, 1, "")
	require.NoError(t, err)
	require.LessOrEqual(t, len(quotas.Items), 20)
	require.GreaterOrEqual(t, quotas.Total, int64(2))
	raw, err := json.Marshal(keys)
	require.NoError(t, err)
	require.NotContains(t, string(raw), "Key")
	require.NotContains(t, string(raw), "user_id")
}
func TestCanvasConcurrentReservations(t *testing.T) {
	ctx, _, a, b, _ := chatFixture(t)
	r := NewImageWorkbenchRepository(integrationDB).(*imageWorkbenchRepository)
	require.NoError(t, r.SetCanvasQuota(ctx, b, a, 500))
	text := strings.Repeat("x", 220)
	in := service.WorkbenchCanvasInput{Name: "canvas", Nodes: []service.WorkbenchNode{{Width: 1, Height: 1, Text: &text}}}
	var wg sync.WaitGroup
	results := make(chan error, 2)
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func() { defer wg.Done(); _, err := r.SaveCanvas(ctx, a, "", in); results <- err }()
	}
	wg.Wait()
	close(results)
	successes := 0
	for err := range results {
		if err == nil {
			successes++
		} else {
			require.ErrorIs(t, err, service.ErrWorkbenchQuota)
		}
	}
	require.Equal(t, 1, successes)
	u, err := r.Usage(ctx, a)
	require.NoError(t, err)
	require.LessOrEqual(t, u.UsedBytes+u.ReservedBytes, u.StorageBytes)
}
func TestCanvasPreservesGeneratedAssetOnHistoryDeletion(t *testing.T) {
	ctx, _, a, _, key := chatFixture(t)
	r := NewImageWorkbenchRepository(integrationDB).(*imageWorkbenchRepository)
	j, _, err := r.Create(ctx, a, workbenchRepoInput(key))
	require.NoError(t, err)
	asset := workbenchRepoAsset(20)
	asset.Draft = false
	require.NoError(t, r.SaveItem(ctx, a, j.ID, service.WorkbenchItem{Position: 0, Status: "complete", AssetID: &asset.ID}, &asset, func() error { return nil }))
	require.NoError(t, r.Finish(ctx, a, j.ID, "complete"))
	c, err := r.SaveCanvas(ctx, a, "", service.WorkbenchCanvasInput{Name: "keep", Nodes: []service.WorkbenchNode{{Width: 1, Height: 1, AssetID: &asset.ID}}})
	require.NoError(t, err)
	require.NoError(t, r.Delete(ctx, a, j.ID, func(service.WorkbenchAsset) error { t.Fatal("referenced image must remain"); return nil }))
	_, err = r.Asset(ctx, a, asset.ID)
	require.NoError(t, err)
	require.NoError(t, r.DeleteCanvas(ctx, a, c.ID, c.Revision))
	require.NoError(t, r.DeleteAsset(ctx, a, asset.ID, func(service.WorkbenchAsset) error { return nil }))
}
