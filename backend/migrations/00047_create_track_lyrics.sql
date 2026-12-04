-- +goose Up
-- a track's lyrics, from the file's own tags or LRCLIB. A row with source 'none' remembers that
-- neither had any, so they aren't asked again every time the track is played
CREATE TABLE track_lyrics (
    media_item_id UUID PRIMARY KEY REFERENCES media_items(id) ON DELETE CASCADE,
    plain TEXT,
    -- time-synced lyrics as LRC text
    synced TEXT,
    instrumental BOOLEAN NOT NULL DEFAULT false,
    source TEXT NOT NULL CHECK (source IN ('tags', 'lrclib', 'none')),
    fetched_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- +goose Down
DROP TABLE IF EXISTS track_lyrics;
