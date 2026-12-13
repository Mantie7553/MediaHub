-- +goose Up
-- what a user is listening to, kept by the server so another device can pick it up where the
-- last one left off. One per user: the device that last started playing owns it, the others
-- only read it (device_id is a random id each browser keeps for itself)
CREATE TABLE music_sessions (
    user_id       UUID PRIMARY KEY REFERENCES users(id) ON DELETE CASCADE,
    device_id     TEXT NOT NULL,
    device_name   TEXT NOT NULL,
    -- the player's queue as the web app saves it: { queue, order, position, shuffle, repeat, source }
    state         JSONB NOT NULL,
    position_secs INT NOT NULL DEFAULT 0,
    is_playing    BOOLEAN NOT NULL DEFAULT false,
    updated_at    TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- +goose Down
DROP TABLE IF EXISTS music_sessions;
