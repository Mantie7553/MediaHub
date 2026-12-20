-- +goose Up
-- which version of the intro scan wrote a fingerprint row: 1 found intros only, 2 also the
-- credits. Rows of an older scan are scanned again
ALTER TABLE skip_times ADD COLUMN IF NOT EXISTS scan_version SMALLINT NOT NULL DEFAULT 1;

-- +goose Down
ALTER TABLE skip_times DROP COLUMN IF EXISTS scan_version;
