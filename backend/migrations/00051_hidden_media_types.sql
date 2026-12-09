-- +goose Up
-- TV shows can be a home page too (00049 added the type, the check never let it be picked)
ALTER TABLE users DROP CONSTRAINT IF EXISTS users_home_page_check;
ALTER TABLE users ADD CONSTRAINT users_home_page_check
    CHECK (home_page IN ('overview', 'anime', 'tv', 'movie', 'manga', 'music', 'light_novel'));

-- the home pages (types) a user doesn't use, left off their tabs, Discover and overview. Only
-- what they see: nothing is kept from them
ALTER TABLE users ADD COLUMN hidden_types TEXT[] NOT NULL DEFAULT '{}'
    CHECK (hidden_types <@ ARRAY['anime', 'tv', 'movie', 'manga', 'music', 'light_novel']::TEXT[]);
-- whether anime films show on the Movies page; without them they show on the Anime page
ALTER TABLE users ADD COLUMN show_anime_movies BOOLEAN NOT NULL DEFAULT true;

-- +goose Down
ALTER TABLE users DROP COLUMN IF EXISTS show_anime_movies;
ALTER TABLE users DROP COLUMN IF EXISTS hidden_types;
UPDATE users SET home_page = 'overview' WHERE home_page = 'tv';
ALTER TABLE users DROP CONSTRAINT IF EXISTS users_home_page_check;
ALTER TABLE users ADD CONSTRAINT users_home_page_check
    CHECK (home_page IN ('overview', 'anime', 'movie', 'manga', 'music', 'light_novel'));
