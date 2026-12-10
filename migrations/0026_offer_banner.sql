-- +goose Up
-- Offer banner: the countdown bar students see above every page when a promo code, a sale or a launch price is
-- about to end. One row: the admin switch (on by default).
CREATE TABLE offer_banner (
  id boolean PRIMARY KEY DEFAULT true CHECK (id),
  enabled boolean NOT NULL DEFAULT true,
  updated_by uuid,
  updated_at timestamptz NOT NULL DEFAULT now()
);
INSERT INTO offer_banner DEFAULT VALUES;

-- +goose Down
DROP TABLE offer_banner;
