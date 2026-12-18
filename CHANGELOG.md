# Changelog

All notable changes to this project will be documented in this file.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.0.0/),
and this project adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [5.3.1] - 2026-12-18

### Changed
- Updated all Go dependencies to their latest releases: `go-telegram/bot` 1.32.0, `jackc/pgx/v5` 5.13.0 and `golang.org/x/text` 0.45.0. With `go-telegram/bot` 1.30+, stopping the bot (SIGINT) waits for running handlers to return before the process exits. A `/sync` or checkout that has already started is allowed to finish, bounded by 5 minutes and 10 seconds. CryptoPay requests now time out after 30 seconds, so a stalled request can no longer hold shutdown.
- Go 1.27 is now required. The Docker builder image is `golang:1.27.5-alpine`.

### Fixed
- A purchase is settled at most once. Settlement holds a row lock on the purchase, so a repeated or concurrent confirmation of the same purchase (YooKassa, Platega and WATA webhooks, the CryptoPay poller, Telegram Stars) no longer adds the paid period again. Tribute is not covered: each `new_subscription` delivery creates a new purchase (#80).
- `/start ref_<id>` with an unknown referrer shows the start menu again. Database lookups report a missing row as `ErrNotFound` instead of `nil, nil` (#81).
- Tribute cancel webhooks get a 200 when the Tribute purchase is missing, so Tribute stops retrying them (#81).

### Security
- WATA webhooks are re-verified against `GET /transactions/{id}` after the signature check: the transaction id, kind, status, order, payment link, currency and amount must all match before the purchase is credited (#82).
- The Tribute webhook no longer logs the expected HMAC signature when verification fails (#82).
- Platega webhook credentials are compared in constant time (#82).

## [5.3.0] - 2026-10-27

### Changed
- Platega now has a single "Platega" button instead of one button per method. The bot creates the payment through `POST /v2/transaction/process` without `paymentMethod`, and the payer picks SBP, card or another method enabled for the shop on the Platega page. `PLATEGA_ENABLED=true` is enough; `PLATEGA_SBP_ENABLED`, `PLATEGA_ACQUIRING_ENABLED`, `PLATEGA_WORLDWIDE_ENABLED` and `PLATEGA_CRYPTO_ENABLED` are no longer read. Existing `plt_*` purchases keep working in history, paid-purchase checks and webhooks.

### Fixed
- Platega card payments no longer fail with `Wrong input parameters` (`paymentMethod: Card`), because the bot no longer picks the method for the payer.

## [5.2.0] - 2026-10-26

### Added
- WATA payment gateway (`WATA_ENABLED`, `WATA_ACCESS_TOKEN`, `WATA_BASE_URL`, `WATA_WEBHOOK_URL`): the "Card / SBP (WATA)" button creates a one-time WATA payment link for the purchase. Payments are confirmed by the WATA webhook, whose `X-Signature` RSA signature is verified against the WATA public key before anything is processed. Declined attempts leave the link open for a retry, and refunds are not treated as payments.
- Database migration `000007_add_wata` adds `wata_id`/`wata_url` to purchases, with the same `wata` invoice type and column layout as rwp-shop for a later import.

### Changed
- Updated all Go dependencies to their latest releases: `go-telegram/bot` 1.27.0, `golang-migrate/migrate` 4.20.1, `lib/pq` 1.12.3 and `golang.org/x/text` 0.43.0. The PostgreSQL driver moves from the end-of-life `pgx` v4 to `pgx` v5.11.0.
- Go 1.26 is now required, because the latest `golang.org/x` modules need it. The Docker builder image is `golang:1.26.10-alpine`.

### Fixed
- Platega card payments no longer fail with `Wrong input parameters` (`paymentMethod: CardRu`): Platega retired payment method 10, so the "Russian Card" button and `PLATEGA_CARDS_ENABLED` are removed. Enable `PLATEGA_ACQUIRING_ENABLED` (method 11) for card payments; the bot logs a warning while the old flag is still set. Existing `plt_cards` purchases keep working in history and paid-purchase checks.

### Tests
- Added a regression test that every routable Platega invoice type sends a `paymentMethod` from the documented `PaymentMethodInt` enum.

## [5.1.0] - 2026-09-06

### Added
- Optional local menu photo configured with `MENU_PHOTO_PATH`, cached by content and bot identity in PostgreSQL and reused across restarts.
- Persistent tracking of start-message pins: each `/start` pins the new menu before unpinning previous bot menus, with retryable cleanup.

### Fixed
- Inline section navigation now edits photo captions without removing the image or changing the message ID. Legacy text menus remain supported.
- Payment completion preserves the menu and its pin instead of deleting the message.

### Tests
- Added photo cache, restart/replacement, concurrent request, Telegram error, pin lifecycle, caption navigation and payment-menu regressions.

## [5.0.1] - 2026-08-31

### Fixed
- Preserve Remnawave validation details in API errors instead of logging an empty error code, making invalid create/update fields diagnosable.
- Prefer the bot-managed panel user when multiple users share a Telegram ID during `/sync`, preventing an unrelated subscription from being selected.
- Warn about duplicate Telegram IDs during synchronization while keeping Telegram IDs masked in logs.

### Tests
- Added regression coverage for Remnawave validation error parsing and duplicate-user selection during synchronization.

## [5.0.0] - 2026-08-31

### Changed
- Migrated Remnawave API client to v3.4.1:
  - User lookup by Telegram ID now uses the `telegramId` filter of `GET /api/users/stream` (the legacy `/api/users/by-telegram-id` endpoint was removed)
  - User updates are sent by numeric `id` instead of `uuid` (`PATCH /api/users` requires exactly one of `id`/`username` since v3)
  - `telegramId`/`description` in create and update bodies remain scalar values per the real v3.4.1 contract (the published openapi.json incorrectly declares them as arrays)

## [3.4.1] - 2025-11-08

### Added
- `TRIAL_REMNAWAVE_TAG` environment variable to assign different tags to trial users in Remnawave
- Trial users can now be tagged separately from paying customers for better tracking and resource management

### Changed
- User tag assignment now always applies trial-specific or regular tags based on user type
- Trial users get assigned `TRIAL_REMNAWAVE_TAG` (or fallback to `REMNAWAVE_TAG`) when created or updated
- Regular paying users continue to receive `REMNAWAVE_TAG` on all operations

### Documentation
- Added `TRIAL_REMNAWAVE_TAG` to environment variables table in README
- Updated `.env.sample` with trial tag configuration example
## [3.4.0] - 2025-11-08

### Added
- `TRIAL_INTERNAL_SQUADS` environment variable for configuring separate internal squads for trial users
- `TRIAL_EXTERNAL_SQUAD_UUID` environment variable for configuring separate external squad for trial users
- Trial user squad configuration with automatic fallback to regular squad settings when trial-specific settings are not provided
- Support for isolated squad assignment of trial users from regular paid users

### Changed
- Trial user creation now supports isolated squad assignment from regular paid users
- `CreateOrUpdateUser()`, `createUser()`, and `updateUser()` methods now accept `isTrialUser` parameter to determine squad selection
- Payment service now passes trial user flag when activating trial subscriptions

### Documentation
- Added comprehensive Trial Squad Configuration section in README explaining use cases and behavior
- Updated environment variables table with new trial squad configuration parameters
- Added examples for trial squad UUID configuration

## [3.3.3] - 2025-11-07

### Added
- `REQUIRE_PAID_PURCHASE_FOR_STARS` environment variable to gate-keep Telegram Stars payment method
- Telegram Stars payment option now requires at least one successful cryptocurrency or card payment to be available
- New database repository method `FindSuccessfulPaidPurchaseByCustomer()` to check user payment history

### Changed
- Telegram Stars button is now conditionally displayed in payment method selection based on user's payment history
- Users without prior crypto or card payments will only see available payment methods

### Security
- Enhanced payment flow to prevent Telegram Stars abuse by new unverified users

## [3.3.2] - 2025-11-05

### Added
- `WHITELISTED_TELEGRAM_IDS` environment variable to whitelist users by Telegram ID (comma-separated list)
- Whitelisted users bypass all suspicious user checks

### Changed
- Improved suspicious user detection: now checks for dangerous keyword combinations instead of individual keywords
  - Allows legitimate project accounts like @CompanySupportAdmin to pass validation
  - Maintains detection of actual phishing accounts (e.g., @TelegramSupport, @ServiceSupport)
  - Detects combinations: telegram+support, telegram+admin, service+support, system+admin, security+admin

### Fixed
- False positives in suspicious user detection for project accounts with service-related names

## [3.3.1] - 2025-11-05

### Added
- `BLOCKED_TELEGRAM_IDS` environment variable for blocking users by Telegram ID (comma-separated list)
- User blacklist functionality in suspicious user filter middleware

### Changed
- SuspiciousUserFilterMiddleware now checks blacklist before suspicious name pattern validation for better security control

### Documentation
- Added `BLOCKED_TELEGRAM_IDS` to environment variables table in README
- Updated `.env.sample` with blocked telegram IDs configuration example

## [3.3.0] - 2025-10-31

### Added
- Application version management via ldflags (`Version`, `Commit`, `BuildDate` variables)
- Version information logging at application startup
- Version metadata in healthcheck endpoint response
- `EXTERNAL_SQUAD_UUID` configuration parameter for user creation and updates
- Development Docker build script (`build-dev.sh`) for easier local image creation
- Pagination helper support through remnawave-api-go v2.2.3

### Changed
- **Breaking:** Terminology refactored from "inbound" to "squad" throughout configuration and API integration
- Go version updated from 1.24 to 1.25.3
- Migrated to remnawave-api-go v2.2.3 with enhanced pagination support
- Build system improved with explicit git commit hash capture in Docker builds
- Environment variables `.env.sample` updated with new configuration options and documentation

### Fixed
- User language field preservation during sync patch update
- False positives in username filtering for better accuracy

### Documentation
- Added comprehensive documentation for `EXTERNAL_SQUAD_UUID` configuration parameter in README
- Updated README with new build scripts and version management information
- Added description of squad-based terminology changes

### Security
- Improved username validation filtering to reduce false positives while maintaining security

## [3.2.0] - 2025-01-08

### Added
- `DEFAULT_LANGUAGE` environment variable for configurable default bot language
- Support for setting default language to `en` (English) or `ru` (Russian)
- `build-release.sh` script for multi-platform Docker image building
- `purchase_test.go` test file for database purchase operations

### Fixed
- Dockerfile ARG duplication - replaced second `TARGETOS` with correct `TARGETARCH`
- Docker Compose restart policy improved from `always` to `unless-stopped`

### Changed
- Translation manager now accepts default language parameter during initialization
- Config initialization includes default language from environment variable

### Documentation
- Updated README.md with `DEFAULT_LANGUAGE` environment variable description
- Added usage examples for language configuration

## [3.1.4] - Previous Release

### Fixed
- Tribute payment processing issues

## [3.1.3] - Previous Release

### Fixed
- CryptoPay bot error in payment request handling

---

## Release Types

- **Added** for new features
- **Changed** for changes in existing functionality
- **Deprecated** for soon-to-be removed features
- **Removed** for now removed features
- **Fixed** for any bug fixes
- **Security** for vulnerability fixes

## Versioning

This project follows [Semantic Versioning](https://semver.org/):
- **MAJOR** version for incompatible API changes
- **MINOR** version for backwards-compatible functionality additions
- **PATCH** version for backwards-compatible bug fixes
