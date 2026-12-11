-- +goose Up
-- Why a payment ended in 'failed': where it broke (checkout_error | return_failed | pending_timeout) and the cause
-- (provider_unavailable | provider_error | declined | abandoned). Null on pending and completed payments.
ALTER TABLE payments
  ADD COLUMN failure_stage text,
  ADD COLUMN failure_reason text;

-- +goose Down
ALTER TABLE payments DROP COLUMN failure_reason, DROP COLUMN failure_stage;
