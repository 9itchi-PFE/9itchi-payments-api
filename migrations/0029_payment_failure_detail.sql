-- +goose Up
-- What the gateway said when a payment failed: the payment method (card, wallet, ...), the bank decline code and
-- the decline text (e.g. "Rejected Authorization - Invalid CCV2"). Never the payer's details. Null when unknown.
ALTER TABLE payments
  ADD COLUMN failure_method text,
  ADD COLUMN failure_code text,
  ADD COLUMN failure_detail text;

-- +goose Down
ALTER TABLE payments DROP COLUMN failure_detail, DROP COLUMN failure_code, DROP COLUMN failure_method;
