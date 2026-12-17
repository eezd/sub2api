-- 无限画布、媒体对象存储、逐用户容量覆盖与变更审计。
ALTER TABLE image_workbench_assets
    ADD COLUMN storage_backend VARCHAR(16) NOT NULL DEFAULT 'local' CHECK (storage_backend IN ('local','s3')),
    ADD COLUMN object_key TEXT NOT NULL DEFAULT '';

CREATE TABLE image_workbench_canvases (
    id UUID PRIMARY KEY,
    user_id BIGINT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    revision BIGINT NOT NULL CHECK (revision > 0),
    name VARCHAR(100) NOT NULL,
    nodes JSONB NOT NULL,
    logical_bytes BIGINT NOT NULL CHECK (logical_bytes > 0),
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE INDEX idx_image_workbench_canvases_user ON image_workbench_canvases(user_id, updated_at DESC, id);

CREATE TABLE image_workbench_quotas (
    user_id BIGINT PRIMARY KEY REFERENCES users(id) ON DELETE CASCADE,
    storage_bytes BIGINT NOT NULL CHECK (storage_bytes BETWEEN 0 AND 1099511627776),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE TABLE image_workbench_quota_audits (
    id BIGSERIAL PRIMARY KEY,
    -- 审计保留事件发生时的主体 ID，不阻断用户注销，也不级联清除历史。
    actor_user_id BIGINT NOT NULL,
    target_user_id BIGINT NOT NULL,
    previous_storage_bytes BIGINT NOT NULL,
    storage_bytes BIGINT NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE INDEX idx_image_workbench_quota_audits_target ON image_workbench_quota_audits(target_user_id, created_at DESC);

-- 元数据按序列化逻辑字节计量；旧记录使用 PostgreSQL JSON 序列化回填。
ALTER TABLE image_workbench_assets ADD COLUMN metadata_bytes BIGINT NOT NULL DEFAULT 0 CHECK (metadata_bytes >= 0);
UPDATE image_workbench_assets SET metadata_bytes=octet_length(json_build_object('id',id,'filename',filename,'mime_type',mime_type,'size',size,'width',width,'height',height,'draft',draft)::text);
ALTER TABLE image_workbench_jobs ADD COLUMN metadata_bytes BIGINT NOT NULL DEFAULT 0 CHECK (metadata_bytes >= 0);
UPDATE image_workbench_jobs SET metadata_bytes=octet_length(input::text);
