-- +goose Up
-- when an episode, movie, light novel volume or track first had a file. A file cleared and given
-- back (deleted and downloaded again, an unmounted share, a rename) keeps the first time, so the
-- library sync only tells users about parts that are new to them
ALTER TABLE episodes ADD COLUMN first_file_at TIMESTAMPTZ;
ALTER TABLE movie_metadata ADD COLUMN first_file_at TIMESTAMPTZ;
ALTER TABLE light_novel_volumes ADD COLUMN first_file_at TIMESTAMPTZ;
ALTER TABLE music_metadata ADD COLUMN first_file_at TIMESTAMPTZ;

-- what's there now was there before this: nothing to announce
UPDATE episodes SET first_file_at = NOW() WHERE COALESCE(file_path, '') <> '';
UPDATE movie_metadata SET first_file_at = NOW() WHERE COALESCE(file_path, '') <> '';
UPDATE light_novel_volumes SET first_file_at = NOW() WHERE COALESCE(file_path, '') <> '';
UPDATE music_metadata SET first_file_at = NOW() WHERE COALESCE(file_path, '') <> '';

-- set by the database, so every way a file arrives (sync, webhook, download, upload) counts and
-- nothing can move it back
-- +goose StatementBegin
CREATE FUNCTION keep_first_file_at() RETURNS trigger AS $$
BEGIN
    IF TG_OP = 'UPDATE' THEN
        NEW.first_file_at := OLD.first_file_at;
    END IF;
    IF NEW.first_file_at IS NULL AND COALESCE(NEW.file_path, '') <> '' THEN
        NEW.first_file_at := NOW();
    END IF;
    RETURN NEW;
END;
$$ LANGUAGE plpgsql;
-- +goose StatementEnd

CREATE TRIGGER episodes_first_file_at BEFORE INSERT OR UPDATE ON episodes
    FOR EACH ROW EXECUTE FUNCTION keep_first_file_at();
CREATE TRIGGER movie_metadata_first_file_at BEFORE INSERT OR UPDATE ON movie_metadata
    FOR EACH ROW EXECUTE FUNCTION keep_first_file_at();
CREATE TRIGGER light_novel_volumes_first_file_at BEFORE INSERT OR UPDATE ON light_novel_volumes
    FOR EACH ROW EXECUTE FUNCTION keep_first_file_at();
CREATE TRIGGER music_metadata_first_file_at BEFORE INSERT OR UPDATE ON music_metadata
    FOR EACH ROW EXECUTE FUNCTION keep_first_file_at();

-- +goose Down
DROP TRIGGER IF EXISTS episodes_first_file_at ON episodes;
DROP TRIGGER IF EXISTS movie_metadata_first_file_at ON movie_metadata;
DROP TRIGGER IF EXISTS light_novel_volumes_first_file_at ON light_novel_volumes;
DROP TRIGGER IF EXISTS music_metadata_first_file_at ON music_metadata;
DROP FUNCTION IF EXISTS keep_first_file_at();
ALTER TABLE episodes DROP COLUMN IF EXISTS first_file_at;
ALTER TABLE movie_metadata DROP COLUMN IF EXISTS first_file_at;
ALTER TABLE light_novel_volumes DROP COLUMN IF EXISTS first_file_at;
ALTER TABLE music_metadata DROP COLUMN IF EXISTS first_file_at;
