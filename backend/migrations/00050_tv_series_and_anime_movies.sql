-- +goose Up
-- one title per TVDB series covers regular shows too, so the unique tvdb_id index spans both kinds
DROP INDEX IF EXISTS media_items_anime_tvdb_id;
CREATE UNIQUE INDEX media_items_series_tvdb_id
    ON media_items (tvdb_id) WHERE type IN ('anime', 'tv') AND tvdb_id IS NOT NULL;

-- movies stay one type; this says whether one is an anime film, so the Movies page can leave
-- them out for users who don't want them
ALTER TABLE media_items ADD COLUMN is_anime BOOLEAN NOT NULL DEFAULT false;
UPDATE media_items SET is_anime = true WHERE type = 'anime' OR external_source = 'anilist';

-- +goose Down
UPDATE media_items SET type = 'anime' WHERE type = 'tv';
ALTER TABLE media_items DROP COLUMN IF EXISTS is_anime;
DROP INDEX IF EXISTS media_items_series_tvdb_id;
CREATE UNIQUE INDEX IF NOT EXISTS media_items_anime_tvdb_id
    ON media_items (tvdb_id) WHERE type = 'anime' AND tvdb_id IS NOT NULL;
