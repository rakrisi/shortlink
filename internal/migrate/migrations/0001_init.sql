CREATE TABLE links (
    id               BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    code             TEXT        NOT NULL,
    target_url       TEXT        NOT NULL,
    title            TEXT        NOT NULL DEFAULT '',
    click_count      BIGINT      NOT NULL DEFAULT 0,
    max_clicks       BIGINT,
    expires_at       TIMESTAMPTZ,
    last_accessed_at TIMESTAMPTZ,
    is_active        BOOLEAN     NOT NULL DEFAULT TRUE,
    created_at       TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at       TIMESTAMPTZ NOT NULL DEFAULT now(),
    deleted_at       TIMESTAMPTZ,

    CONSTRAINT links_code_key UNIQUE (code),
    CONSTRAINT links_code_format CHECK (code ~ '^[A-Za-z0-9_-]{3,32}$'),
    CONSTRAINT links_target_scheme CHECK (target_url ~* '^https?://'),
    CONSTRAINT links_target_length CHECK (char_length(target_url) <= 2048),
    CONSTRAINT links_title_length CHECK (char_length(title) <= 120),
    CONSTRAINT links_max_clicks_positive CHECK (max_clicks IS NULL OR max_clicks > 0)
);

CREATE INDEX links_created_idx ON links (created_at DESC) WHERE deleted_at IS NULL;
CREATE INDEX links_active_idx ON links (is_active, created_at DESC) WHERE deleted_at IS NULL;

CREATE TABLE clicks (
    id         BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    link_id    BIGINT      NOT NULL REFERENCES links (id) ON DELETE CASCADE,
    clicked_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    referer    TEXT        NOT NULL DEFAULT '',
    user_agent TEXT        NOT NULL DEFAULT '',
    browser    TEXT        NOT NULL DEFAULT '',
    os         TEXT        NOT NULL DEFAULT '',
    is_bot     BOOLEAN     NOT NULL DEFAULT FALSE,
    ip_hash    BYTEA
);

CREATE INDEX clicks_link_time_idx ON clicks (link_id, clicked_at DESC);
CREATE INDEX clicks_time_idx ON clicks (clicked_at DESC);
