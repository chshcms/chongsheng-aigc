# 05 · 数据模型

## 1. 建模约定

| 项 | 约定 |
| --- | --- |
| 主键 | `id CHAR(26)`（ULID，字典序即时间序）；外部暴露的可读编码用独立字段 |
| 租户字段 | 所有业务表含 `tenant_id CHAR(26) NOT NULL`，索引前缀为 `(tenant_id, ...)` |
| 平台表 | 前缀 `platform_` 或 `sys_platform_*`，不含 `tenant_id`，仅平台上下文可访问 |
| 时间 | `created_at` / `updated_at`（`timestamptz`），业务时间用独立字段 |
| 软删除 | `deleted_at timestamptz NULL`，GORM 软删除；唯一索引包含 `deleted_at` 或使用部分索引 |
| 状态 | 短字符串枚举（`active`/`disabled`），禁止魔法数字 |
| 金额 | `numeric(18,6)`，单位「元」；Token 成本同样精度 |
| 加密字段 | 列名后缀 `_enc`，AES-256-GCM 密文（Base64），禁止明文落库 |
| JSON | PostgreSQL `jsonb`；MySQL 用 `json`，业务层统一 `map[string]any` |
| 命名 | 蛇形小写；索引 `idx_{表}_{字段}`；唯一 `uk_{表}_{字段}`；外键 `fk_{表}_{ref}`（**不建物理外键**，由应用保证） |
| 字符集 | UTF8MB4（MySQL 必需），排序规则 `utf8mb4_0900_ai_ci` |

> 表结构以 Go 模型为准（`gorm` tag），SQL 迁移由 `csctl` 生成并人工审核；平台库与租户库共用同一套租户域迁移，平台域迁移独立目录。

---

## 2. 表清单

### 2.1 平台与租户

| 表 | 说明 | 关键字段 |
| --- | --- | --- |
| `platform_user` | 平台管理员 | `username` `password_hash` `status` `mfa_secret_enc` `last_login_at` |
| `platform_role` / `platform_permission` | 平台 RBAC | `code` `name` |
| `tenant` | 租户 | `code` `name` `isolation_mode` `db_dsn_enc` `schema_name` `ai_mode`(platform/byok，创建后不可改) `status` `expire_at` `quota_json` `site_config_json`(站点配置，含水印策略) |
| `tenant_domain` | 租户域名 | `tenant_id` `domain` `type`(sub/custom) `verified` |
| `tenant_setting` | 租户配置 | `tenant_id` `group` `key` `value_json` `is_secret` |
| `tenant_app` | 租户应用实例 | `tenant_id` `app_id` `version` `status` `settings_enc` `plan_code` `expire_at` |
| `tenant_quota` | 租户配额与用量 | `tenant_id` `quota_key` `limit_value` `used_value` `period` |

### 2.2 身份与权限

| 表 | 说明 | 关键字段 |
| --- | --- | --- |
| `account` | 全局账号 | `phone` `email` `password_hash` `status` `mfa_enabled` |
| `account_identity` | 第三方绑定 | `account_id` `provider` `open_id` `union_id` |
| `tenant_member` | 租户成员 | `tenant_id` `account_id` `nickname` `avatar` `dept_id` `status` |
| `end_user` | C 端用户 | `tenant_id` `phone` `nickname` `avatar` `level` `tags` `status` `watermark_disabled`(关闭显示水印偏好) |
| `end_user_identity` | C 端第三方绑定 | `tenant_id` `end_user_id` `provider` `open_id` |
| `role` | 角色 | `tenant_id`(平台角色为 0) `code` `name` `data_scope` `builtin` |
| `permission` | 权限码 | `code` `name` `module` `type`(menu/button/api) `parent_id` |
| `role_permission` | 角色权限 | `role_id` `permission_code` |
| `member_role` | 成员角色 | `tenant_id` `member_id` `role_id` |
| `dept` | 部门 | `tenant_id` `parent_id` `name` `path` `sort` |
| `login_log` | 登录日志 | `tenant_id` `subject_type` `subject_id` `ip` `ua` `result` |
| `audit_log` | 操作审计 | `tenant_id` `actor_type` `actor_id` `module` `action` `object` `detail_json` `result` |

### 2.3 AI

| 表 | 说明 | 关键字段 |
| --- | --- | --- |
| `ai_provider_catalog` | 内置厂商目录（只读） | `provider_key` `name` `adapter` `default_base_url` `capabilities_json` `specs_json` `byok_supported` `version` `enabled` |
| `ai_provider` | 厂商密钥实例 | `tenant_id`(平台级为 0) `provider_key` `name` `base_url` `api_key_enc` `capabilities_json` `scope`(platform/byok) `enabled` |
| `ai_model` | 模型 | `provider_id` `model_key` `capability` `context_window` `max_output` `meter_json`(计量单位与规格档) `config_json` |
| `ai_model_route` | 场景路由 | `tenant_id` `scene` `primary_model_id` `fallback_json` `strategy` |
| `ai_conversation` | 会话 | `tenant_id` `user_type` `user_id` `agent_id` `app_id` `title` `model` `settings_json` `message_count` |
| `ai_message` | 消息 | `conversation_id` `role` `content` `reasoning` `tool_calls_json` `citations_json` `tokens_in` `tokens_out` `cost` `status` |
| `ai_generation_task` | 生成任务 | `tenant_id` `capability` `scene` `provider` `model` `params_json` `status` `progress` `upstream_job_id` `result_json` `error_code` `error_msg` `cost` `price_snapshot_json` `request_id` `expires_at` |
| `ai_asset` | 媒体资产 | `tenant_id` `kind` `file_id` `url` `thumb_url` `width` `height` `duration` `size` `mime` `source` `task_id` `moderation_status` `meta_json` `expires_at` |
| `ai_voice` | 音色/声音复刻 | `tenant_id` `name` `provider` `voice_key` `sample_file_id` `status` `scope` |
| `ai_moderation_log` | 内容审核记录 | `tenant_id` `biz_type` `biz_id` `provider` `result` `labels_json` `score` |
| `ai_webhook` | 任务回调 | `tenant_id` `url` `events_json` `secret_enc` `enabled` |
| `ai_knowledge_base` | 知识库 | `tenant_id` `name` `embedding_model` `vector_store` `chunk_size` `overlap` `retrieval_json` `doc_count` |
| `ai_kb_app` | 知识库与应用/Agent 绑定 | `kb_id` `target_type` `target_id` |
| `ai_document` | 文档 | `kb_id` `file_id` `name` `source_type` `status` `chunk_count` `error_msg` |
| `ai_chunk` | 分块 | `doc_id` `kb_id` `seq` `content` `tokens` `vector_id` `meta_json` |
| `ai_agent` | Agent | `tenant_id` `name` `type` `model_config` `system_prompt` `kb_ids_json` `tools_json` `status` |
| `ai_agent_version` | Agent 版本快照 | `agent_id` `version` `snapshot_json` `published_at` |
| `ai_workflow_run` | 工作流运行 | `agent_id` `version` `status` `input_json` `output_json` `cost` `duration_ms` |
| `ai_workflow_node_run` | 节点运行 | `run_id` `node_id` `node_type` `status` `input_json` `output_json` `duration_ms` |
| `ai_tool` | 工具 | `tenant_id` `name` `type` `schema_json` `endpoint` `app_id` `enabled` |
| `ai_mcp_server` | MCP 服务 | `tenant_id` `name` `transport` `endpoint` `auth_enc` `enabled` |
| `ai_prompt_template` | 提示词 | `tenant_id` `key` `version` `content` `variables_json` `status` |
| `ai_usage_log` | 用量明细 | `tenant_id` `capability` `scene` `model` `user_id` `app_id` `quantity` `unit` `tokens_in` `tokens_out` `price_book_version` `unit_price_cost` `unit_price_inbound` `unit_price_retail` `cost_amount` `inbound_amount` `retail_amount` `currency` `request_id` `trace_id` |
| `ai_quota` | 额度 | `tenant_id` `scope_type` `scope_id` `quota_key` `limit_value` `used_value` `period` |
| `ai_memory` | 长期记忆 | `tenant_id` `user_id` `agent_id` `content` `vector_id` `importance` |
| `ai_feedback` | 反馈 | `message_id` `rating` `comment` `labels_json` |
| `ai_billing_snapshot` | 结算快照 | `tenant_id` `period` `cost_amount` `inbound_amount` `retail_amount` `quantity_json` `settled_at` |

### 2.4 应用市场

| 表 | 说明 | 关键字段 |
| --- | --- | --- |
| `app` | 应用 | `app_id` `name` `category` `vendor` `source`(official/private/builtin) `status` `latest_version` `signed_by` |
| `app_version` | 应用版本 | `app_id` `version` `manifest_json` `package_hash` `size` `status` `review_note` |
| `market_source` | 市场来源与站点授权 | `type` `endpoint` `site_id` `license_enc` `sync_cursor` `last_sync_at` `status` |
| `app_sync_log` | 目录同步记录 | `source_id` `started_at` `finished_at` `app_count` `status` `error_msg` |
| `app_install` | 平台安装记录 | `app_id` `version` `status` `installed_at` `error_msg` |
| `app_permission_grant` | 安装授权 | `app_id` `permission` `granted_by` `granted_at` |
| `app_usage_log` | 应用用量 | `tenant_id` `app_id` `metric` `quantity` `request_id` |
| `app_subscription` | 应用订阅 | `tenant_id` `app_id` `plan_code` `status` `start_at` `end_at` |

### 2.5 装修

| 表 | 说明 | 关键字段 |
| --- | --- | --- |
| `page` | 页面 | `tenant_id` `code` `name` `type` `targets_json` `status` `draft_schema`(jsonb) `current_version` |
| `page_version` | 发布版本 | `tenant_id` `page_id` `version` `schema`(jsonb) `checksum` `published_by` `published_at` |
| `page_template` | 模板 | `tenant_id`(平台模板为 0) `name` `category` `cover` `schema` `status` |
| `page_gray` | 灰度规则 | `page_id` `version` `rules_json` `enabled` |
| `page_material` | 物料注册（可选覆盖） | `tenant_id` `type` `source` `definition_json` `enabled` |

### 2.6 计费

| 表 | 说明 | 关键字段 |
| --- | --- | --- |
| `price_book` | 价目表 | `type`(cost/inbound/retail) `tenant_id`(平台默认为 0) `version` `currency` `status` `effective_from` `effective_to` `remark` |
| `price_item` | 价格条目 | `book_id` `capability` `provider_key` `model_key` `unit` `spec_json` `ladder_json` `price` `cost_ref_id` `status` |
| `tenant_price_binding` | 租户进件价绑定 | `tenant_id` `book_id` `price_item_id`(可空，单条覆盖) `override_price` `effective_from` `status` |
| `plan` | 套餐 | `code` `name` `price` `period` `features_json` `quotas_json` `markup_json` `status` |
| `subscription` | 订阅 | `tenant_id` `plan_code` `status` `start_at` `end_at` `auto_renew` |
| `billing_ledger` | 账本流水（双账本） | `account_scope`(platform/tenant) `tenant_id` `type` `amount` `currency` `balance_after` `cost_amount` `retail_amount` `ref_type` `ref_id` `idempotency_key` |
| `billing_invoice` | 账单 | `tenant_id` `period` `amount` `status` `detail_json` |
| `billing_order` | 订单 | `tenant_id` `order_no` `amount` `status` `pay_channel` `paid_at` |
| `payment_record` | 支付记录 | `order_id` `channel` `trade_no` `raw_json` |

### 2.7 系统

| 表 | 说明 | 关键字段 |
| --- | --- | --- |
| `sys_file` | 文件 | `tenant_id` `driver` `bucket` `path` `name` `size` `mime` `hash` `ref_count` |
| `sys_config` | 配置 | `tenant_id` `group` `key` `value_json` `is_secret` |
| `sys_dict` / `sys_dict_item` | 字典 | `tenant_id` `code` `label` `value` `sort` |
| `sys_notice` | 通知/消息 | `tenant_id` `scope` `title` `content` `channel` `status` |
| `sys_task` | 定时任务 | `name` `cron` `handler` `params_json` `status` `last_run_at` |
| `sys_task_log` | 任务日志 | `task_id` `status` `output` `duration_ms` |
| `sys_banner` | 运营位 | `tenant_id` `position` `image` `link` `sort` `enabled` |
| `end_user_favorite` | 收藏 | `tenant_id` `user_id` `target_type` `target_id` |
| `end_user_feedback` | 意见反馈 | `tenant_id` `user_id` `content` `images_json` `status` |
| `schema_migration` | 迁移记录 | `module` `version` `applied_at` `checksum` |

---

## 3. 关键 DDL（PostgreSQL）

### 3.1 租户

```sql
CREATE TABLE tenant (
    id              CHAR(26) PRIMARY KEY,
    code            VARCHAR(32) NOT NULL,
    name            VARCHAR(64) NOT NULL,
    logo            VARCHAR(255),
    isolation_mode  VARCHAR(16) NOT NULL DEFAULT 'shared',   -- shared | schema | database
    ai_mode         VARCHAR(16) NOT NULL DEFAULT 'platform' CHECK (ai_mode IN ('platform','byok')), -- 创建后不可修改
    schema_name     VARCHAR(64),
    db_dsn_enc      TEXT,
    contact_name    VARCHAR(64),
    contact_phone   VARCHAR(32),
    status          VARCHAR(16) NOT NULL DEFAULT 'provisioning',
    plan_code       VARCHAR(32),
    expire_at       TIMESTAMPTZ,
    quota_json      JSONB NOT NULL DEFAULT '{}'::jsonb,
    created_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    deleted_at      TIMESTAMPTZ
);
CREATE UNIQUE INDEX uk_tenant_code ON tenant (code) WHERE deleted_at IS NULL;
CREATE INDEX idx_tenant_status ON tenant (status);

-- ai_mode 创建后不可修改（Service 层校验 + 数据库兜底）
CREATE OR REPLACE FUNCTION trg_tenant_ai_mode_immutable() RETURNS trigger AS $$
BEGIN
    IF NEW.ai_mode <> OLD.ai_mode THEN
        RAISE EXCEPTION 'tenant.ai_mode is immutable';
    END IF;
    RETURN NEW;
END;
$$ LANGUAGE plpgsql;
CREATE TRIGGER tenant_ai_mode_immutable BEFORE UPDATE ON tenant
    FOR EACH ROW EXECUTE FUNCTION trg_tenant_ai_mode_immutable();

CREATE TABLE tenant_domain (
    id          CHAR(26) PRIMARY KEY,
    tenant_id   CHAR(26) NOT NULL,
    domain      VARCHAR(255) NOT NULL,
    type        VARCHAR(16) NOT NULL DEFAULT 'sub',          -- sub | custom
    verified    BOOLEAN NOT NULL DEFAULT false,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX uk_tenant_domain ON tenant_domain (domain);
```

### 3.2 账号 / 成员 / 角色

```sql
CREATE TABLE account (
    id             CHAR(26) PRIMARY KEY,
    phone          VARCHAR(32),
    email          VARCHAR(128),
    password_hash  VARCHAR(255),
    nickname       VARCHAR(64),
    avatar         VARCHAR(255),
    status         VARCHAR(16) NOT NULL DEFAULT 'active',
    mfa_enabled    BOOLEAN NOT NULL DEFAULT false,
    mfa_secret_enc TEXT,
    last_login_at  TIMESTAMPTZ,
    created_at     TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at     TIMESTAMPTZ NOT NULL DEFAULT now(),
    deleted_at     TIMESTAMPTZ
);
CREATE UNIQUE INDEX uk_account_phone ON account (phone) WHERE phone IS NOT NULL AND deleted_at IS NULL;
CREATE UNIQUE INDEX uk_account_email ON account (email) WHERE email IS NOT NULL AND deleted_at IS NULL;

CREATE TABLE tenant_member (
    id          CHAR(26) PRIMARY KEY,
    tenant_id   CHAR(26) NOT NULL,
    account_id  CHAR(26) NOT NULL,
    nickname    VARCHAR(64) NOT NULL,
    avatar      VARCHAR(255),
    dept_id     CHAR(26),
    status      VARCHAR(16) NOT NULL DEFAULT 'active',
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    deleted_at  TIMESTAMPTZ
);
CREATE UNIQUE INDEX uk_member_account ON tenant_member (tenant_id, account_id) WHERE deleted_at IS NULL;
CREATE INDEX idx_member_dept ON tenant_member (tenant_id, dept_id);

CREATE TABLE role (
    id          CHAR(26) PRIMARY KEY,
    tenant_id   CHAR(26) NOT NULL DEFAULT '0',
    code        VARCHAR(64) NOT NULL,
    name        VARCHAR(64) NOT NULL,
    data_scope  VARCHAR(24) NOT NULL DEFAULT 'SELF',
    builtin     BOOLEAN NOT NULL DEFAULT false,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at  TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX uk_role_code ON role (tenant_id, code);
```

### 3.3 AI 会话与用量

```sql
CREATE TABLE ai_conversation (
    id            CHAR(26) PRIMARY KEY,
    tenant_id     CHAR(26) NOT NULL,
    user_type     VARCHAR(16) NOT NULL,          -- member | end_user
    user_id       CHAR(26) NOT NULL,
    agent_id      CHAR(26),
    app_id        VARCHAR(64),
    title         VARCHAR(128),
    model         VARCHAR(64),
    settings_json JSONB NOT NULL DEFAULT '{}'::jsonb,
    message_count INT NOT NULL DEFAULT 0,
    pinned        BOOLEAN NOT NULL DEFAULT false,
    created_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
    deleted_at    TIMESTAMPTZ
);
CREATE INDEX idx_conv_user ON ai_conversation (tenant_id, user_id, updated_at DESC);

CREATE TABLE ai_message (
    id               CHAR(26) PRIMARY KEY,
    tenant_id        CHAR(26) NOT NULL,
    conversation_id  CHAR(26) NOT NULL,
    role             VARCHAR(16) NOT NULL,
    content          TEXT,
    reasoning        TEXT,
    tool_calls_json  JSONB,
    citations_json   JSONB,
    tokens_in        INT NOT NULL DEFAULT 0,
    tokens_out       INT NOT NULL DEFAULT 0,
    cost             NUMERIC(18,6) NOT NULL DEFAULT 0,
    latency_ms       INT,
    status           VARCHAR(16) NOT NULL DEFAULT 'success',
    created_at       TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX idx_msg_conv ON ai_message (tenant_id, conversation_id, created_at);

CREATE TABLE ai_usage_log (
    id                   CHAR(26) PRIMARY KEY,
    tenant_id            CHAR(26) NOT NULL,
    capability           VARCHAR(16) NOT NULL,       -- chat | image | video | tts | asr | music | ...
    scene                VARCHAR(64) NOT NULL,
    provider             VARCHAR(32) NOT NULL,
    model                VARCHAR(64) NOT NULL,
    user_type            VARCHAR(16),
    user_id              CHAR(26),
    app_id               VARCHAR(64),
    quantity             NUMERIC(18,4) NOT NULL DEFAULT 0,  -- 计量值（千Token/张/秒/千字符/分钟）
    unit                 VARCHAR(16) NOT NULL,
    tokens_in            INT NOT NULL DEFAULT 0,
    tokens_out           INT NOT NULL DEFAULT 0,
    price_book_version   VARCHAR(64),                -- 如 inbound@2026-11-01
    price_item_id        CHAR(26),
    unit_price_cost      NUMERIC(18,6) NOT NULL DEFAULT 0,
    unit_price_inbound   NUMERIC(18,6) NOT NULL DEFAULT 0,
    unit_price_retail    NUMERIC(18,6) NOT NULL DEFAULT 0,
    cost_amount          NUMERIC(18,6) NOT NULL DEFAULT 0,  -- 厂商成本
    inbound_amount       NUMERIC(18,6) NOT NULL DEFAULT 0,  -- 平台向租户结算
    retail_amount        NUMERIC(18,6) NOT NULL DEFAULT 0,   -- 租户向用户收费
    currency             VARCHAR(8) NOT NULL DEFAULT 'CNY',
    latency_ms           INT,
    request_id           VARCHAR(64) NOT NULL,
    trace_id             VARCHAR(64),
    created_at           TIMESTAMPTZ NOT NULL DEFAULT now()
) PARTITION BY RANGE (created_at);
-- 按月分区：ai_usage_log_2026_11 ...
CREATE UNIQUE INDEX uk_usage_request ON ai_usage_log (request_id, created_at);
CREATE INDEX idx_usage_tenant_time ON ai_usage_log (tenant_id, created_at DESC);
CREATE INDEX idx_usage_tenant_cap ON ai_usage_log (tenant_id, capability, created_at DESC);
```

> MySQL 模式不分区，按 `created_at` 索引 + 定期归档到 `ai_usage_log_archive`。

### 3.4 生成任务与媒体资产

```sql
CREATE TABLE ai_generation_task (
    id              CHAR(26) PRIMARY KEY,
    tenant_id       CHAR(26) NOT NULL,
    capability      VARCHAR(16) NOT NULL,          -- image | video | tts | asr | music
    scene           VARCHAR(64) NOT NULL,
    provider        VARCHAR(32) NOT NULL,
    model           VARCHAR(64) NOT NULL,
    params_json     JSONB NOT NULL DEFAULT '{}'::jsonb,
    status          VARCHAR(16) NOT NULL DEFAULT 'queued',
    progress        SMALLINT NOT NULL DEFAULT 0,
    upstream_job_id VARCHAR(128),
    result_json     JSONB,
    error_code      VARCHAR(32),
    error_msg       TEXT,
    cost            NUMERIC(18,6) NOT NULL DEFAULT 0,
    price_snapshot_json JSONB,                     -- 三层单价、规格档、阶梯命中、价目表版本
    request_id      VARCHAR(64) NOT NULL,
    expires_at      TIMESTAMPTZ,
    created_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at      TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX uk_task_request ON ai_generation_task (tenant_id, request_id);
CREATE INDEX idx_task_tenant_status ON ai_generation_task (tenant_id, status, created_at DESC);
CREATE INDEX idx_task_upstream ON ai_generation_task (upstream_job_id);

CREATE TABLE ai_asset (
    id                CHAR(26) PRIMARY KEY,
    tenant_id         CHAR(26) NOT NULL,
    kind              VARCHAR(16) NOT NULL,        -- image | video | audio
    file_id           CHAR(26) NOT NULL,
    url               VARCHAR(512) NOT NULL,
    thumb_url         VARCHAR(512),
    width             INT,
    height            INT,
    duration_ms       INT,
    size_bytes        BIGINT NOT NULL DEFAULT 0,
    mime              VARCHAR(64) NOT NULL,
    source            VARCHAR(16) NOT NULL DEFAULT 'generated',
    task_id           CHAR(26),
    moderation_status VARCHAR(16) NOT NULL DEFAULT 'pending',
    meta_json         JSONB NOT NULL DEFAULT '{}'::jsonb,
    expires_at        TIMESTAMPTZ,
    created_at        TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX idx_asset_tenant_kind ON ai_asset (tenant_id, kind, created_at DESC);
CREATE INDEX idx_asset_task ON ai_asset (task_id);
```

### 3.5 应用与装修

```sql
CREATE TABLE app_version (
    id            CHAR(26) PRIMARY KEY,
    app_id        VARCHAR(64) NOT NULL,
    version       VARCHAR(32) NOT NULL,
    manifest_json JSONB NOT NULL,
    package_hash  VARCHAR(64) NOT NULL,
    size_bytes    BIGINT NOT NULL DEFAULT 0,
    status        VARCHAR(24) NOT NULL DEFAULT 'uploaded',
    review_note   TEXT,
    created_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
    published_at  TIMESTAMPTZ
);
CREATE UNIQUE INDEX uk_app_version ON app_version (app_id, version);

CREATE TABLE tenant_app (
    id           CHAR(26) PRIMARY KEY,
    tenant_id    CHAR(26) NOT NULL,
    app_id       VARCHAR(64) NOT NULL,
    version      VARCHAR(32) NOT NULL,
    status       VARCHAR(16) NOT NULL DEFAULT 'enabling',
    settings_enc TEXT,
    plan_code    VARCHAR(32),
    expire_at    TIMESTAMPTZ,
    created_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at   TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX uk_tenant_app ON tenant_app (tenant_id, app_id);

CREATE TABLE page (
    id              CHAR(26) PRIMARY KEY,
    tenant_id       CHAR(26) NOT NULL,
    code            VARCHAR(64) NOT NULL,
    name            VARCHAR(64) NOT NULL,
    type            VARCHAR(24) NOT NULL DEFAULT 'custom',
    targets_json    JSONB NOT NULL DEFAULT '[]'::jsonb,
    status          VARCHAR(16) NOT NULL DEFAULT 'draft',
    draft_schema    JSONB,
    current_version INT NOT NULL DEFAULT 0,
    created_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    deleted_at      TIMESTAMPTZ
);
CREATE UNIQUE INDEX uk_page_code ON page (tenant_id, code) WHERE deleted_at IS NULL;

CREATE TABLE page_version (
    id           CHAR(26) PRIMARY KEY,
    tenant_id    CHAR(26) NOT NULL,
    page_id      CHAR(26) NOT NULL,
    version      INT NOT NULL,
    schema       JSONB NOT NULL,
    checksum     VARCHAR(64) NOT NULL,
    published_by CHAR(26),
    published_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX uk_page_version ON page_version (page_id, version);
```

### 3.6 厂商目录与价格体系

```sql
CREATE TABLE ai_provider_catalog (
    id                CHAR(26) PRIMARY KEY,
    provider_key      VARCHAR(32) NOT NULL,          -- dashscope | volcengine | openai | kling ...
    name              VARCHAR(64) NOT NULL,
    adapter           VARCHAR(32) NOT NULL,
    default_base_url  VARCHAR(255),
    capabilities_json JSONB NOT NULL,                -- ["chat","image","video"]
    specs_json        JSONB NOT NULL DEFAULT '{}'::jsonb,
    byok_supported    BOOLEAN NOT NULL DEFAULT true,
    catalog_version   VARCHAR(32) NOT NULL,
    enabled           BOOLEAN NOT NULL DEFAULT true,
    created_at        TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at        TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX uk_catalog_provider ON ai_provider_catalog (provider_key);

CREATE TABLE price_book (
    id             CHAR(26) PRIMARY KEY,
    type           VARCHAR(16) NOT NULL,             -- cost | inbound | retail
    tenant_id      CHAR(26) NOT NULL DEFAULT '0',    -- cost / 默认 inbound 为 0；租户价目表为租户 ID
    name           VARCHAR(64) NOT NULL,
    version        VARCHAR(32) NOT NULL,             -- 如 2026-11-01，发布后只读
    currency       VARCHAR(8) NOT NULL DEFAULT 'CNY',
    status         VARCHAR(16) NOT NULL DEFAULT 'draft', -- draft | active | archived
    effective_from TIMESTAMPTZ NOT NULL DEFAULT now(),
    effective_to   TIMESTAMPTZ,
    markup_json    JSONB,                            -- 默认加价率（按能力/模型）
    remark         VARCHAR(255),
    created_at     TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at     TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX uk_price_book ON price_book (type, tenant_id, version);
CREATE INDEX idx_price_book_active ON price_book (type, tenant_id, status, effective_from DESC);

CREATE TABLE price_item (
    id           CHAR(26) PRIMARY KEY,
    book_id      CHAR(26) NOT NULL,
    capability   VARCHAR(16) NOT NULL,
    provider_key VARCHAR(32) NOT NULL,
    model_key    VARCHAR(64) NOT NULL,
    unit         VARCHAR(16) NOT NULL,               -- ktoken | image | second | kchar | minute | track
    spec_json    JSONB NOT NULL DEFAULT '{}'::jsonb, -- 分辨率/时长/音色档
    ladder_json  JSONB,                              -- [{"gte":0,"price":0.03},{"gte":1000,"price":0.025}]
    price        NUMERIC(18,6) NOT NULL DEFAULT 0,
    status       VARCHAR(16) NOT NULL DEFAULT 'active',
    created_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at   TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX idx_price_item_lookup ON price_item (book_id, capability, provider_key, model_key);

CREATE TABLE tenant_price_binding (
    id             CHAR(26) PRIMARY KEY,
    tenant_id      CHAR(26) NOT NULL,
    book_id        CHAR(26),                          -- 绑定整本进件价目表
    price_item_id  CHAR(26),                          -- 或仅覆盖单条价格
    override_price NUMERIC(18,6),
    effective_from TIMESTAMPTZ NOT NULL DEFAULT now(),
    status         VARCHAR(16) NOT NULL DEFAULT 'active',
    created_at     TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX uk_binding_tenant_book ON tenant_price_binding (tenant_id, book_id) WHERE book_id IS NOT NULL;
CREATE UNIQUE INDEX uk_binding_tenant_item ON tenant_price_binding (tenant_id, price_item_id) WHERE price_item_id IS NOT NULL;
```

> 价格表发布（`status=active`）后整本只读，修改须新建 `version`；`ai_usage_log` 与 `ai_generation_task.price_snapshot_json` 保存 `price_book_version`，历史用量不受后续调价影响。MySQL 不支持部分唯一索引，改为 `(tenant_id, book_id)` / `(tenant_id, price_item_id)` 普通唯一索引 + 应用层校验空值。

---

## 4. 索引与性能

| 场景 | 策略 |
| --- | --- |
| 多租户列表查询 | 复合索引首列 `tenant_id`，次列按排序字段（如 `updated_at DESC`） |
| 软删除唯一 | 部分唯一索引 `WHERE deleted_at IS NULL`（PG）；MySQL 用 `deleted_at` 默认 0 参与唯一键 |
| 大表 | `ai_usage_log`、`ai_message`、`audit_log` 按月分区/归档；保留期可配 |
| 模糊搜索 | PG `pg_trgm` GIN 索引；MySQL 前缀索引或独立搜索服务（v1.1） |
| 向量检索 | `ai_chunk` 向量存于独立表/集合（pgvector HNSW，`m=16, ef_construction=64`） |
| 统计 | 日汇总表 `stat_daily`（预聚合，避免实时大范围扫描） |
| 连接池 | 单实例 `max_open=50`、`max_idle=10`、`conn_max_lifetime=30m`；独立库租户按 LRU 上限管理 |

---

## 5. Redis 键规范

| 键 | 类型 | TTL | 用途 |
| --- | --- | --- | --- |
| `t:{tenant}:sess:{sid}` | string | 14d | 会话与刷新令牌 |
| `t:{tenant}:token:blacklist:{jti}` | string | 剩余有效期 | 令牌撤销 |
| `t:{tenant}:perm:{roleId}` | hash | 30m | 权限缓存 |
| `t:{tenant}:menu:{userId}` | string | 10m | 菜单树缓存 |
| `t:{tenant}:page:{code}:v{n}` | string | 1h | 页面 Schema |
| `t:{tenant}:rl:{dim}:{key}` | string | 窗口 | 限流计数 |
| `t:{tenant}:ai:quota:{scope}` | hash | 周期 | 实时额度 |
| `t:{tenant}:ai:price:{type}:active` | string | 10m | 生效价目表版本与条目（cost/inbound/retail 分键） |
| `t:{tenant}:ai:catalog` | string | 30m | 厂商能力目录快照（按角色裁剪字段） |
| `t:{tenant}:idem:{key}` | string | 10m | 幂等结果 |
| `t:{tenant}:task:{id}:progress` | hash | 1d | 生成任务进度与阶段 |
| `t:{tenant}:task:idem:{requestId}` | string | 24h | 任务幂等映射 |
| `market:sync:cursor` | string | - | 官方市场目录同步游标 |
| `plugin:{appId}:*` | - | - | 插件缓存命名空间 |
| `lock:{biz}:{id}` | string | 30s | 分布式锁（Redlock 简化实现） |

---

## 6. 数据生命周期

| 数据 | 保留 | 处置 |
| --- | --- | --- |
| 会话消息 | 租户可配（默认 180 天） | 定期归档/删除 |
| 用量明细 | 24 个月 | 分区归档 |
| 审计日志 | 180 天 | 归档冷存储 |
| 登录日志 | 90 天 | 清理 |
| 已删除文件 | 7 天 | 引用计数为 0 后物理删除 |
| 生成资产 | 按套餐（默认 30 / 90 / 365 天） | 到期转冷存储或删除，提前 7 天通知 |
| 生成任务记录 | 90 天 | 仅保留统计聚合，明细归档 |
| 租户注销 | 30 天冷静期 | 全量导出 → 删除（独立库直接 DROP） |

---

## 7. 迁移规范

1. 目录：`migrations/platform/{module}/{version}_{desc}.up.sql` 与 `migrations/tenant/{module}/...`。
2. 命名：`0001_init_iam.up.sql`、`0002_add_mfa.up.sql`；版本号单调递增，禁止修改已发布文件。
3. 执行器：`schema_migration` 记录 `module + version + checksum`；启动时校验文件哈希，变更即报错。
4. 事务：每个迁移单事务执行（PG DDL 支持事务；MySQL DDL 隐式提交，需拆小步并保证可重入）。
5. 回滚：必须提供 `down`（数据破坏型迁移禁止提供 down，改为前向修复脚本）。
6. 独立库租户：新增迁移需在 `csctl migrate --all` 时按租户批量执行，失败可断点续跑。
7. 兼容：大表加字段使用「可空 + 默认值 + 后台回填」三段式，禁止直接加 `NOT NULL` 无默认。
