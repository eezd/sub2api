-- 删除画布文档，不清理素材记录、任务、配额或任何 S3 对象。
DROP TABLE image_workbench_canvases;

-- 既有附件保持本地读取；新附件由服务显式登记为私有 S3。
ALTER TABLE chat_attachments
    ADD COLUMN storage_backend VARCHAR(16) NOT NULL DEFAULT 'local' CHECK (storage_backend IN ('local','s3')),
    ADD COLUMN object_key TEXT NOT NULL DEFAULT '';
