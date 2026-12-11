# 9itchi Payments API
Plans and quotas (single source of truth for subscriptions), promo codes, sales, launch price, Flouci checkout, receipts, admin gifts, renewal reminders. Money in millimes (bigint, TND). Port 8089, DB `payments`.

## Conventions (shared by every 9itchi Go service)
- `handlers/` thin (validate, authorize, call service, JSON) -> `services/` all logic, returns `(T, *models.ApiError)` -> `repositories/` only Postgres, plain errors (`ErrNotFound`, `ErrConflict`). Error body `{"error": "..."}`.
- DB calls use `repositories.QueryTimeout`; multi-table writes `Store.WithTx`.
- Schema: add `migrations/NNNN_name.sql` (goose, embedded, runs at startup). Never edit a merged migration.
- Auth: `Authorization: Bearer` AES-GCM-wrapped HS256 JWT (claims `id`, `email`, `role`, `typ`, `exp`, `email_verified`; access only). `/admin/*` = `RequireRole("admin")`. `/internal/*` = `x-api-key` (`INTERNAL_API_KEY`), blocked by nginx.
- Events: exchange `9itchi.events` (topic, routing key = event name), names in `core/events.go`; empty `RABBITMQ_URL` = `LogPublisher`.
- Env only, validated in `utils/config.go`. Common: `PORT`, `ENVIRONMENT`, `DATABASE_URL`, `ITCHI_SECRET_KEY`, `ITCHI_ENCRYPTION_KEY`, `INTERNAL_API_KEY`, `INTERNAL_API_KEY_REQUIRED`. Never log tokens, passwords, PII.
- Tests: `{resource}_test.go`, testify, func-field fakes (no testify/mock), success + error paths. Repo tests: `//go:build integration`, embedded Postgres.
- Check: `gofmt -l .; go build ./... && go vet ./... && go test ./...`; `go test -tags integration -count=1 ./repositories/...`; `golangci-lint run`.

## Routes
- Public: `GET /plans`, `POST /webhooks/:provider`.
- User: `POST /promo-codes/validate`; `GET /auto-promo` (code to apply by itself, "" when off); `GET /offer-banner` (offer to count down to, `{offer:null}` when none); `POST /subscriptions/checkout|cancel|resume`, `GET /subscriptions/me`; `GET /payments`, `POST /payments/:id/verify` (`?outcome=failed` = the gateway sent the student back after a failure); `GET /receipt-issuer`; `GET /student-discount/me`.
- Admin: `/admin/plans` `GET|PUT /admin/auto-promo`; `GET|PUT /admin/offer-banner`; GET|POST, `/:id` PUT|DELETE (deactivate); `/admin/promo-codes` and `/admin/sales` same shape; `PUT /admin/receipt-issuer`; `GET|PUT /admin/student-discount`; `GET /admin/users/:id/subscription|payments`; `GET|POST /admin/users/:id/gifts`; `/admin/free-grants` GET|POST (many emails, same quotas), `/:email` PUT|DELETE.
- Internal: `GET /internal/quotas/:userId` (resume, email), `POST /internal/subscriptions/renewal-reminders` and `POST /internal/payments/expire-pending` (schedule), `DELETE /internal/users/:id`.

## Data, events, providers
- Tables: `plans`, `promo_codes`, `sales`, `subscriptions`, `payments`, `receipt_issuer`, `subscription_gifts`, `student_discount` (one row), `auto_promo` (one row), `offer_banner` (one row), `free_grants` (email PK, lower-case). `payments` has nullable `failure_stage`, `failure_reason` (set when it fails). Latest `0028_payment_failure.sql`.
- Publishes `payment.completed`, `payment.failed` (user_id, plan_id, payment_id, amount_millimes, provider, stage `checkout_error|return_failed|pending_timeout`, reason `provider_unavailable|provider_error|declined|abandoned`; once per payment, only the call that flips pending->failed publishes), `subscription.created`, `subscription.renewal_due` (`due` | `lapsed`), `subscription.gifted`. Consumes nothing.
- `core.ProviderFactory` = `map[string]func() PaymentProvider`, only `flouci`; checkout 503 until keys set. Webhook signature constant-time, payment always re-verified with gateway, replays idempotent.
- Calls account-api `GET /internal/users/:id` (email, `email_verified`) for free grants.
- Env: `RABBITMQ_URL`, `ACCOUNT_API_URL`, `FRONTEND_URL`, `FLOUCI_BASE_URL|PUBLIC_KEY|PRIVATE_KEY|WEBHOOK_SECRET|WEBHOOK_URL`.

## Domain rules
- Admin plans: every plan but Free must cost > 0 and cannot be named Free (any case); names unique (409). `DELETE` switches a plan off (gone from `GET /plans`, checkout 404, subscribers keep access to `ends_at`); `PUT active: true` switches it on. `duration_days` cannot change while the plan has active subscribers (409, message contains "length"): quota periods count with it.
- Plan change (e.g. monthly -> yearly): new plan starts now, unused days of the old one are added at its end. Same plan: extends from current end.
- Free plan = "no subscription"; `GET /subscriptions/me` falls back to it. Free (since `0021`, 28 Nov. 2026): every quota 0 (`resumes`, `free_applications`, `ai_scores_per_day`, AI, `ats_*`, `cv_*`, `recruiter_searches_per_day`, and since `0022` the `app_*` sections): students see every section but act in none; since `0023` `resumes` 1, so a Free student imports one CV to look at (read-only, resume-api leaves the import open); since `0024` `cv_unbranded` 0 and `cv_word` 0 (download rights resume-api reads: stamp-free download, Word file; absent = open on paid plans, a grant ticks them per student). Paid plans: `recruiter_searches_per_day` 6, `ai_scores_per_day` 15, every `app_*` 1. All editable in admin Plans.
- Free grants (`services/grant.go`): admin gives quotas to emails; `GET /internal/quotas/:userId` and `/subscriptions/me` lay them over the plan key by key: over Free the grant wins (plan name stays Free, `/me` sets `granted`); over a paid plan the more generous value wins (missing/negative = unlimited), so a subscriber never loses usage. Only when account-api says the email is `email_verified` (Google/LinkedIn sign-in). Account-api or grant read failure = plain Free (logged). Counting periods are Free ones (e.g. `free_applications` lifetime).
- Plan `details` (jsonb, `fr`/`en`/`ar`: label <= 40, tagline <= 120, <= 10 features of 1..140 runes) is the text students read; any fault is a 400. Nil on `PUT` keeps the current details, `{}` clears them; Free seeded in `0017`.
- Quota keys: `resumes`, `cv_downloads` (per period), `ats_<group>`, `cv_edit`, `ai_{drafts,rewrites,matches}_per_month`, `free_applications` (account lifetime), `emails_per_month`, `recruiter_searches_per_day` and `ai_scores_per_day` (per Tunis day, read by email-api); app sections `app_resumes`, `app_books`, `app_applications`, `app_outreach`, `app_alerts` (on/off like `cv_edit`: 0 = section closed with a 402, any other value or missing = open; `app_books`/`app_alerts` read by job-api). Missing key = unlimited: admin-created plans copy quotas from an existing plan, so a plan made without the key has unlimited recruiter searches.
- Pricing (`services/pricing.go`, Tunis days): launch price until `launch_ends_on`, then `regular_price`. Sale % applies to the regular price, never the launch price, never raises the price, never on Free. No promo code during a sale; best of two sales wins.
- Auto promo (`services/autopromo.go`): admin switch + code (seeded on, `9ITCHI16`). The subscribe form reads `GET /auto-promo` and validates the code like a typed one (so a sale, a dead or used-up code silently skips it); the student can remove it. No change at checkout.
- Offer banner (`services/offerbanner.go`): countdown bar students see above every page. `source` auto = the offer that ends first within 7 days (auto promo code when no sale runs, running sales, launch prices); `promo`/`sale`/`plan` + `source_id` = the one the admin picked (no window), `ends_at` replaces its end (custom countdown; changes the key so closed banners reappear). Picked offer deleted or over = no banner. Admin switch `enabled`.
- Student discount (`services/student.go`): admin sets one percent (0 = off, max 100) and a list of email domains (subdomains count). Applies at checkout only when the JWT email is on a listed domain AND `email_verified` (Google/LinkedIn sign-in, set by account-api); password-only accounts never get it. Stacks on top: % of the price left after launch/sale/promo. Stored as `payments.student_percent`, amount added to `discount_millimes`.
- Kept launch price: same-plan renewal keeps `launch_millimes` if the gap <= 7 days (`KeepGap`). `POST /promo-codes/validate` prices the plan the same way as checkout (`promoService.priceFor` -> `withKeptLaunch`), so the displayed final price equals the charge.
- No auto-charge: student pays each period. Cancel stops renewal, access until `ends_at`; resume only before end. 0 TND checkout skips the gateway (`activateFree`).
- Gift: admin-chosen days (body `{"days":N}`, 1-365, default 30), no payment/receipt; extends a running subscription, else last (or cheapest) plan from now; double-gift guard.
- Failed payments: checkout gateway error -> `checkout_error`; verify with `?outcome=failed` while the gateway says not paid -> `return_failed`/`declined`; `expire-pending` fails payments pending > 60 min (batch 200) -> `pending_timeout`/`abandoned`. A failed payment still completes if the gateway later says paid (webhook or verify).
- Renewal reminders: 7 days before end and 7 days after lapse, once per period.
- Refunds are manual at Flouci (7-day rule, pending legal check); no refund code here.

## Gotchas
- Real Flouci merchant account not yet available.
