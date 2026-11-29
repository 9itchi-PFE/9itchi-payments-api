-- +goose Up
-- Download rights the admin ticks per plan or per free grant (decided 29 Nov. 2026), read by resume-api:
-- cv_unbranded = 1 downloads without the 9itchi stamp, cv_word = 1 opens the Word file. Absent = open on every plan but
-- Free, so Free says 0 for both and its boxes show it.
UPDATE plans
SET quotas = quotas || '{"cv_unbranded": 0, "cv_word": 0}'::jsonb,
    updated_at = now()
WHERE lower(name) = 'free';

-- +goose Down
UPDATE plans
SET quotas = quotas - 'cv_unbranded' - 'cv_word',
    updated_at = now()
WHERE lower(name) = 'free';
