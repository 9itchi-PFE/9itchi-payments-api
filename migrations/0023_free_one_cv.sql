-- +goose Up
-- Free imports one CV to see the app (decided 29 Nov. 2026): resume-api leaves the import open with app_resumes at 0
-- and limits it by "resumes"; the CV stays read-only (cv_edit 0) and every other CV action stays closed.
UPDATE plans
SET quotas = quotas || '{"resumes": 1}'::jsonb,
    updated_at = now()
WHERE lower(name) = 'free';

-- +goose Down
UPDATE plans
SET quotas = quotas || '{"resumes": 0}'::jsonb,
    updated_at = now()
WHERE lower(name) = 'free';
