-- +goose Up
-- whether a light novel is still coming out, like a manga's status: a title caught up on is
-- only marked completed once it has finished
ALTER TABLE light_novel_metadata ADD COLUMN status manga_status;

-- +goose Down
ALTER TABLE light_novel_metadata DROP COLUMN IF EXISTS status;
