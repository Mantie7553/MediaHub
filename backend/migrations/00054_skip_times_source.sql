-- +goose Up
-- where an episode's skip times came from: AniSkip, or the intro scan's audio fingerprints for
-- shows AniSkip doesn't cover
ALTER TABLE skip_times ADD COLUMN IF NOT EXISTS source TEXT NOT NULL DEFAULT 'aniskip';

-- +goose Down
DELETE FROM skip_times WHERE source = 'fingerprint';
ALTER TABLE skip_times DROP COLUMN IF EXISTS source;
