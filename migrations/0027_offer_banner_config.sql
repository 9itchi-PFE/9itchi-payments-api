-- +goose Up
-- The banner follows the offer that ends first ('auto'), or the promo code, sale or plan (launch price) the admin
-- picks. ends_at, when set, replaces the end of the picked offer (a custom countdown).
ALTER TABLE offer_banner
  ADD COLUMN source text NOT NULL DEFAULT 'auto' CHECK (source IN ('auto', 'promo', 'sale', 'plan')),
  ADD COLUMN source_id uuid,
  ADD COLUMN ends_at timestamptz;

-- +goose Down
ALTER TABLE offer_banner DROP COLUMN ends_at, DROP COLUMN source_id, DROP COLUMN source;
