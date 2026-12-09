-- +goose NO TRANSACTION
-- +goose Up
-- regular (non-anime) series. Sonarr keeps both kinds under TV Shows; MediaHub tells them apart so
-- anime-only features (AniList, AniSkip, season merging) stay on anime and families get a TV page
ALTER TYPE media_type ADD VALUE IF NOT EXISTS 'tv';

-- +goose Down
-- Postgres can't drop an enum value; 00050's down moves tv titles back to anime
SELECT 1;
