-- +goose Up
-- Auto promo: when on, the subscribe form applies this promo code for the student without them typing it.
-- The code is still checked like any typed one (active, dates, uses, no code during a sale). One row.
CREATE TABLE auto_promo (
  id boolean PRIMARY KEY DEFAULT true CHECK (id),
  enabled boolean NOT NULL DEFAULT false,
  code text NOT NULL DEFAULT '',
  updated_by uuid,
  updated_at timestamptz NOT NULL DEFAULT now()
);
INSERT INTO auto_promo (enabled, code) VALUES (true, '9ITCHI16');

-- +goose Down
DROP TABLE auto_promo;
