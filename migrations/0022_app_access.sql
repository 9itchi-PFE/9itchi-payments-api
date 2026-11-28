-- +goose Up
-- App sections the admin opens or closes per plan (on/off like cv_edit: 0 = closed with a 402, any other value or a
-- missing key = open). Free closes all five; a free grant with e.g. "app_books": 1 opens one for that email.
UPDATE plans
SET quotas = quotas || '{"app_resumes": 0, "app_books": 0, "app_applications": 0, "app_outreach": 0, "app_alerts": 0}'::jsonb,
    updated_at = now()
WHERE lower(name) = 'free';
UPDATE plans
SET quotas = quotas || '{"app_resumes": 1, "app_books": 1, "app_applications": 1, "app_outreach": 1, "app_alerts": 1}'::jsonb,
    updated_at = now()
WHERE lower(name) <> 'free';

-- +goose Down
UPDATE plans
SET quotas = quotas - ARRAY['app_resumes', 'app_books', 'app_applications', 'app_outreach', 'app_alerts'],
    updated_at = now();
