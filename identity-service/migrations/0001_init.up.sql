-- Схема identity-сервиса.
--
-- Профиль пользователя и привязка к внешнему аккаунту разнесены по разным
-- таблицам: профиль живёт по локальному UUID и не зависит от провайдера, а
-- identities хранит по строке на каждый привязанный аккаунт. Сегодня
-- провайдер один (twitch), но добавление второго не должно менять users.

CREATE TABLE IF NOT EXISTS users (
    id           UUID        PRIMARY KEY,
    display_name TEXT        NOT NULL,
    created_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at   TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- access_token/refresh_token хранятся зашифрованными (AES-256-GCM, ключ из
-- TOKEN_ENCRYPTION_KEY) — БД никогда не видит их в открытом виде, поэтому
-- тип BYTEA, а не TEXT.
CREATE TABLE IF NOT EXISTS identities (
    id               BIGINT      GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    user_id          UUID        NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    provider         TEXT        NOT NULL CHECK (provider IN ('twitch')),
    provider_user_id TEXT        NOT NULL,
    provider_login   TEXT        NOT NULL,
    access_token     BYTEA,
    refresh_token    BYTEA,
    token_expires_at TIMESTAMPTZ,
    scopes           TEXT[]      NOT NULL DEFAULT '{}',
    linked_at        TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at       TIMESTAMPTZ NOT NULL DEFAULT now(),
    -- Один аккаунт провайдера принадлежит одному пользователю...
    CONSTRAINT uq_identities_provider_user UNIQUE (provider, provider_user_id),
    -- ...и у пользователя не больше одной привязки к каждому провайдеру.
    CONSTRAINT uq_identities_user_provider UNIQUE (user_id, provider)
);

CREATE TABLE IF NOT EXISTS refresh_tokens (
    token_hash CHAR(64)    PRIMARY KEY,
    user_id    UUID        NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    expires_at TIMESTAMPTZ NOT NULL,
    revoked    BOOLEAN     NOT NULL DEFAULT FALSE
);

CREATE INDEX IF NOT EXISTS idx_refresh_tokens_user ON refresh_tokens (user_id);
CREATE INDEX IF NOT EXISTS idx_refresh_tokens_expires ON refresh_tokens (expires_at);

-- state OAuth-потока: одноразовый, гасится при возврате с callback.
-- Хранится хэш, а не само значение, — как и refresh-токены: дамп таблицы не
-- должен позволять подделать чужой незавершённый вход.
CREATE TABLE IF NOT EXISTS oauth_states (
    state_hash CHAR(64)    PRIMARY KEY,
    provider   TEXT        NOT NULL CHECK (provider IN ('twitch')),
    return_to  TEXT        NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    expires_at TIMESTAMPTZ NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_oauth_states_expires ON oauth_states (expires_at);
