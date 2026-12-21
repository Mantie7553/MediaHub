-- +goose Up
-- rewatching and rereading a title the user already completed. Their list entry stays completed
-- while they go through it again: run_started_at is when this time through began (NULL when they
-- aren't), and repeat_count how many times they finished it after the first
ALTER TABLE user_media_status
    ADD COLUMN repeat_count INT NOT NULL DEFAULT 0 CHECK (repeat_count >= 0),
    ADD COLUMN run_started_at TIMESTAMPTZ;

-- when each part was last finished, so a part counts as done in this time through once it's
-- finished after the run began. watched_at and completed_at keep the first time instead
ALTER TABLE user_anime_progress ADD COLUMN last_done_at TIMESTAMPTZ;
ALTER TABLE manga_progress ADD COLUMN last_done_at TIMESTAMPTZ;
ALTER TABLE light_novel_progress ADD COLUMN last_done_at TIMESTAMPTZ;

UPDATE user_anime_progress SET last_done_at = watched_at WHERE watched;
UPDATE manga_progress SET last_done_at = COALESCE(completed_at, updated_at) WHERE completed;
UPDATE light_novel_progress SET last_done_at = COALESCE(completed_at, updated_at) WHERE completed;

-- set by the database when a part becomes done, so every way of finishing one counts, and
-- cleared when it's marked not done. Finishing a part that was already done again is told by
-- the query setting last_done_at itself, since only the reader or player knows it reached the end
-- +goose StatementBegin
CREATE FUNCTION keep_last_done_watched() RETURNS trigger AS $$
BEGIN
    IF NEW.watched IS NOT TRUE THEN
        NEW.last_done_at := NULL;
    ELSIF TG_OP = 'INSERT' OR OLD.watched IS NOT TRUE THEN
        NEW.last_done_at := COALESCE(NEW.last_done_at, NOW());
    END IF;
    RETURN NEW;
END;
$$ LANGUAGE plpgsql;

CREATE FUNCTION keep_last_done_completed() RETURNS trigger AS $$
BEGIN
    IF NEW.completed IS NOT TRUE THEN
        NEW.last_done_at := NULL;
    ELSIF TG_OP = 'INSERT' OR OLD.completed IS NOT TRUE THEN
        NEW.last_done_at := COALESCE(NEW.last_done_at, NOW());
    END IF;
    RETURN NEW;
END;
$$ LANGUAGE plpgsql;
-- +goose StatementEnd

CREATE TRIGGER user_anime_progress_last_done BEFORE INSERT OR UPDATE ON user_anime_progress
    FOR EACH ROW EXECUTE FUNCTION keep_last_done_watched();
CREATE TRIGGER manga_progress_last_done BEFORE INSERT OR UPDATE ON manga_progress
    FOR EACH ROW EXECUTE FUNCTION keep_last_done_completed();
CREATE TRIGGER light_novel_progress_last_done BEFORE INSERT OR UPDATE ON light_novel_progress
    FOR EACH ROW EXECUTE FUNCTION keep_last_done_completed();

-- each time a user finished a title again, for personal stats over a range. repeat_count is the
-- total, which the user can also set by hand for times before this was counted
CREATE TABLE title_repeats (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    media_item_id UUID NOT NULL REFERENCES media_items(id) ON DELETE CASCADE,
    finished_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE INDEX idx_title_repeats_user_finished ON title_repeats (user_id, finished_at);

-- +goose Down
DROP TABLE IF EXISTS title_repeats;
DROP TRIGGER IF EXISTS user_anime_progress_last_done ON user_anime_progress;
DROP TRIGGER IF EXISTS manga_progress_last_done ON manga_progress;
DROP TRIGGER IF EXISTS light_novel_progress_last_done ON light_novel_progress;
DROP FUNCTION IF EXISTS keep_last_done_watched();
DROP FUNCTION IF EXISTS keep_last_done_completed();
ALTER TABLE light_novel_progress DROP COLUMN IF EXISTS last_done_at;
ALTER TABLE manga_progress DROP COLUMN IF EXISTS last_done_at;
ALTER TABLE user_anime_progress DROP COLUMN IF EXISTS last_done_at;
ALTER TABLE user_media_status DROP COLUMN IF EXISTS run_started_at, DROP COLUMN IF EXISTS repeat_count;
