-- 删除意图先于对象删除提交；仅在清理成功后释放容量。
ALTER TABLE image_workbench_assets ADD COLUMN deleting BOOLEAN NOT NULL DEFAULT FALSE;
