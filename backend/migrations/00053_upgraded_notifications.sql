-- +goose Up
-- users are told when Sonarr / Radarr swap a title's file for a better copy
ALTER TABLE notifications DROP CONSTRAINT IF EXISTS notifications_kind_check;
ALTER TABLE notifications ADD CONSTRAINT notifications_kind_check CHECK (kind IN (
    'approval_needed', 'download_failed', 'downloading', 'download_by_hand', 'download_stuck',
    'request_approved', 'request_rejected', 'title_ready', 'new_parts', 'upgraded'
));

-- +goose Down
DELETE FROM notifications WHERE kind = 'upgraded';
DELETE FROM notification_mutes WHERE kind = 'upgraded';
ALTER TABLE notifications DROP CONSTRAINT IF EXISTS notifications_kind_check;
ALTER TABLE notifications ADD CONSTRAINT notifications_kind_check CHECK (kind IN (
    'approval_needed', 'download_failed', 'downloading', 'download_by_hand', 'download_stuck',
    'request_approved', 'request_rejected', 'title_ready', 'new_parts'
));
