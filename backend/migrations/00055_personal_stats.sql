-- +goose Up
-- seconds each user actually listened to a track, and actually spent reading a title, per day:
-- the same shape as watch_time, for personal stats. Plays and saved progress only say what was
-- reached, not how long it took
CREATE TABLE listen_time (
    user_id UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    media_item_id UUID NOT NULL REFERENCES media_items(id) ON DELETE CASCADE,
    day DATE NOT NULL,
    seconds DOUBLE PRECISION NOT NULL DEFAULT 0,
    PRIMARY KEY (user_id, media_item_id, day)
);
CREATE INDEX idx_listen_time_day ON listen_time (day);

CREATE TABLE reading_time (
    user_id UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    media_item_id UUID NOT NULL REFERENCES media_items(id) ON DELETE CASCADE,
    day DATE NOT NULL,
    seconds DOUBLE PRECISION NOT NULL DEFAULT 0,
    PRIMARY KEY (user_id, media_item_id, day)
);
CREATE INDEX idx_reading_time_day ON reading_time (day);

-- when a chapter or volume was finished. updated_at moves on every save, so it can't say when
ALTER TABLE manga_progress ADD COLUMN completed_at TIMESTAMPTZ;
ALTER TABLE light_novel_progress ADD COLUMN completed_at TIMESTAMPTZ;

-- the best guess for what was finished before this
UPDATE manga_progress SET completed_at = updated_at WHERE completed;
UPDATE light_novel_progress SET completed_at = updated_at WHERE completed;

-- set by the database, so every way a part is finished (the reader, marking it read, completing
-- the title) counts. Finishing again keeps the first time; marking it unread clears it
-- +goose StatementBegin
CREATE FUNCTION keep_completed_at() RETURNS trigger AS $$
BEGIN
    IF NEW.completed IS NOT TRUE THEN
        NEW.completed_at := NULL;
    ELSIF TG_OP = 'UPDATE' AND OLD.completed IS TRUE THEN
        NEW.completed_at := COALESCE(OLD.completed_at, NEW.completed_at, NOW());
    ELSE
        NEW.completed_at := COALESCE(NEW.completed_at, NOW());
    END IF;
    RETURN NEW;
END;
$$ LANGUAGE plpgsql;
-- +goose StatementEnd

CREATE TRIGGER manga_progress_completed_at BEFORE INSERT OR UPDATE ON manga_progress
    FOR EACH ROW EXECUTE FUNCTION keep_completed_at();
CREATE TRIGGER light_novel_progress_completed_at BEFORE INSERT OR UPDATE ON light_novel_progress
    FOR EACH ROW EXECUTE FUNCTION keep_completed_at();

CREATE INDEX idx_music_plays_user_played ON music_plays (user_id, played_at);

-- +goose Down
DROP INDEX IF EXISTS idx_music_plays_user_played;
DROP TRIGGER IF EXISTS manga_progress_completed_at ON manga_progress;
DROP TRIGGER IF EXISTS light_novel_progress_completed_at ON light_novel_progress;
DROP FUNCTION IF EXISTS keep_completed_at();
ALTER TABLE manga_progress DROP COLUMN IF EXISTS completed_at;
ALTER TABLE light_novel_progress DROP COLUMN IF EXISTS completed_at;
DROP TABLE IF EXISTS reading_time;
DROP TABLE IF EXISTS listen_time;
