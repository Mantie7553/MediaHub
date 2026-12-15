-- +goose Up
-- who wrote a manga, from MangaDex or AniList, like a light novel's author
ALTER TABLE manga_metadata ADD COLUMN author TEXT;

-- when the metadata fill last asked the sources about a title, so one they can't fill isn't
-- asked again on every sync
ALTER TABLE media_items ADD COLUMN metadata_filled_at TIMESTAMPTZ;

-- genres MusicBrainz gave an artist or album, looked up once for tracks whose files have none.
-- An empty list is a lookup that found nothing, tried again after a while
CREATE TABLE musicbrainz_lookups (
    kind TEXT NOT NULL CHECK (kind IN ('artist', 'album')),
    -- the artist, or "artist\x1falbum", lowercased
    key_lower TEXT NOT NULL,
    genres TEXT[] NOT NULL DEFAULT '{}',
    looked_up_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (kind, key_lower)
);

-- the same genre under the names different sources give it, so stats count it once. Genres are
-- stored as the source gave them; this is read alongside. An alias may stand for several genres
-- ("Action & Adventure") or none (one that says the type, not the genre, like "Anime")
CREATE TABLE genre_aliases (
    alias TEXT PRIMARY KEY CHECK (alias = LOWER(alias)),
    canonical TEXT[] NOT NULL
);

INSERT INTO genre_aliases (alias, canonical) VALUES
    ('science fiction', '{Sci-Fi}'),
    ('science-fiction', '{Sci-Fi}'),
    ('sci fi', '{Sci-Fi}'),
    ('scifi', '{Sci-Fi}'),
    ('sci-fi & fantasy', '{Sci-Fi,Fantasy}'),
    ('action & adventure', '{Action,Adventure}'),
    ('action/adventure', '{Action,Adventure}'),
    ('war & politics', '{War,Politics}'),
    ('history', '{Historical}'),
    ('sport', '{Sports}'),
    ('magical girls', '{Mahou Shoujo}'),
    ('magical girl', '{Mahou Shoujo}'),
    ('kids', '{Family}'),
    ('children', '{Family}'),
    ('suspense', '{Thriller}'),
    ('soap', '{Drama}'),
    ('talk', '{Talk Show}'),
    ('boys'' love', '{Boys Love}'),
    ('girls'' love', '{Girls Love}'),
    ('shounen ai', '{Boys Love}'),
    ('shoujo ai', '{Girls Love}'),
    ('hip hop', '{Hip-Hop}'),
    ('hiphop', '{Hip-Hop}'),
    ('rap', '{Hip-Hop}'),
    ('r and b', '{R&B}'),
    ('rnb', '{R&B}'),
    ('rhythm and blues', '{R&B}'),
    ('electronica', '{Electronic}'),
    ('edm', '{Electronic}'),
    ('k pop', '{K-Pop}'),
    ('kpop', '{K-Pop}'),
    ('j pop', '{J-Pop}'),
    ('jpop', '{J-Pop}'),
    -- what the title is, not what it's about
    ('anime', '{}'),
    ('tv movie', '{}'),
    ('mini-series', '{}');

-- +goose Down
DROP TABLE IF EXISTS genre_aliases;
DROP TABLE IF EXISTS musicbrainz_lookups;
ALTER TABLE media_items DROP COLUMN IF EXISTS metadata_filled_at;
ALTER TABLE manga_metadata DROP COLUMN IF EXISTS author;
