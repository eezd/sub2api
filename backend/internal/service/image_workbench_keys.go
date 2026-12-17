package service

import "context"

type WorkbenchKey struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
}

func (s *ImageWorkbenchService) WorkbenchKeys(ctx context.Context, uid int64) ([]WorkbenchKey, error) {
	return s.repo.WorkbenchKeys(ctx, uid)
}
func (s *ImageWorkbenchService) AssetInfo(ctx context.Context, uid int64, id string) (WorkbenchAsset, error) {
	return s.repo.Asset(ctx, uid, id)
}
