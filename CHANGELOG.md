# Changelog

## [2.0.0](https://github.com/awesome-oa-tools/mayohr-auto-punch/releases/tag/v2.0.0) (2026-12-13)

A rewrite in Go. The environment variables are the same as in 1.x.

### ⚠ BREAKING CHANGES

* The npm package is no longer published. Version 2 is a binary (`go install`, a GitHub release or the Docker image); `npx mayohr-auto-punch` keeps running 1.2.3.
* AWS Lambda is no longer supported: the Lambda handler, the SSM parameters, the S3 screenshot upload (`SCREENSHOT_S3_BUCKET`) and the CloudFormation templates are removed.
* The Docker image runs the Go binary on Debian with Chromium, as the user `mayohr`. Mount the settings at `/home/mayohr/.mayohr-auto-punch` instead of `/home/pptruser/.mayohr-auto-punch`. The image has no Lambda runtime, so it is tagged `2.0.0`, `2.0` and `2` but not `latest`, which stays on 1.x.
* `HEADLESS` is `true` when it is unset.
* A failed punch exits with status 1, so systemd and cron see the failure.
* Screenshots go to `~/.mayohr-auto-punch/screenshots` by default, instead of `./screenshots`, and are removed after 30 days.

### Features

* Read `MS_PASSWORD`, `MS_TOPT_SECRET`, `TELEGRAM_BOT_TOKEN` and `TEAMS_WEBHOOK_URL` from a Bitwarden/Vaultwarden vault with rbw when the environment does not set them.
* When `MS_USERNAME` is unset, take it from the username of the vault item that `MS_PASSWORD` comes from, so one Bitwarden login item holds the account.
* Notify a Microsoft Teams channel through a Workflows webhook (`TEAMS_ENABLED`, `TEAMS_WEBHOOK_URL`).
* Retry the login and the punch (`-attempts`, `-retry-delay`, `-timeout`), and notify once with the last error.
* `-dry-run` logs in and stops before the punch; `-ignore-holiday` punches on a holiday.
* `mayohr-punch test-notify` sends a test message; `mayohr-punch install-browser` installs Chrome for Testing.
* A systemd user service and two timers (`init/systemd`) that punch in at a random time from 09:00 to 09:05 and out from 18:05 to 18:10 on weekdays, Taipei time.
* The notification says whether it punched in or out, and from which host and version.
* The login also handles an account whose multi-factor prompt opens on the code page, and a code page without the old submit button.
* The TOTP code is made just before it is typed, so it cannot expire during the login; `otpauth://` URLs with other digits, periods or algorithms work.
* Images for linux/amd64 and linux/arm64.


## [1.2.3](https://github.com/awesome-oa-tools/mayohr-auto-punch/compare/1.2.2...1.2.3) (2026-09-21)


### Bug Fixes

* handle Microsoft post-MFA interstitial pages during login ([ddd1d99](https://github.com/awesome-oa-tools/mayohr-auto-punch/commit/ddd1d99a01acc5c3856a725ac93a83d3f2a4a109)), closes [#skipMfaRegistrationLink](https://github.com/awesome-oa-tools/mayohr-auto-punch/issues/skipMfaRegistrationLink) [input#idBtn_Back](https://github.com/input/issues/idBtn_Back)
* notify via Telegram when Lambda punch fails ([f5fb7c7](https://github.com/awesome-oa-tools/mayohr-auto-punch/commit/f5fb7c7b7b165e9d9faebe3f5a496b852e3f9082))

## [1.2.2](https://github.com/awesome-oa-tools/mayohr-auto-punch/compare/1.2.1...1.2.2) (2026-04-10)


### Bug Fixes

* detect MFA "Sign in another way" link by text content ([1604367](https://github.com/awesome-oa-tools/mayohr-auto-punch/commit/16043679a4986a0309d894b928aadcdd17eac180)), closes [#signInAnotherWay](https://github.com/awesome-oa-tools/mayohr-auto-punch/issues/signInAnotherWay)

## [1.2.1](https://github.com/awesome-oa-tools/mayohr-auto-punch/compare/1.2.0...1.2.1) (2026-04-02)


### Bug Fixes

* add English Outlook mobile app link text for MFA switch ([abac0b9](https://github.com/awesome-oa-tools/mayohr-auto-punch/commit/abac0b916f3fb31612716b35eba939cdd0d0fe78))

# [1.2.0](https://github.com/awesome-oa-tools/mayohr-auto-punch/compare/1.1.3...1.2.0) (2026-04-02)


### Features

* log package version at Lambda handler startup ([98a0078](https://github.com/awesome-oa-tools/mayohr-auto-punch/commit/98a00785ffffd545f8220057fd232719466d1217))

## [1.1.3](https://github.com/awesome-oa-tools/mayohr-auto-punch/compare/1.1.2...1.1.3) (2026-04-02)


### Bug Fixes

* use correct AttendanceType for clock-in vs clock-out in API punch ([06b49d5](https://github.com/awesome-oa-tools/mayohr-auto-punch/commit/06b49d54f205f2e4ed37df1b602d8d0828490738))

## [1.1.2](https://github.com/awesome-oa-tools/mayohr-auto-punch/compare/1.1.1...1.1.2) (2026-04-02)


### Bug Fixes

* adapt MFA flow for updated MS SSO login page ([f865211](https://github.com/awesome-oa-tools/mayohr-auto-punch/commit/f865211b77ebf26f8e42255648ac7494a0fd84eb))

## [1.1.1](https://github.com/awesome-oa-tools/mayohr-auto-punch/compare/1.1.0...1.1.1) (2026-04-01)

# [1.1.0](https://github.com/awesome-oa-tools/mayohr-auto-punch/compare/1.0.61...1.1.0) (2026-04-01)


### Bug Fixes

* add repository.url for npm provenance verification ([4be801d](https://github.com/awesome-oa-tools/mayohr-auto-punch/commit/4be801d856d6ea464bcf3dfd3f877563666d2372))
* fix Lambda deployment and login flow ([1453f3d](https://github.com/awesome-oa-tools/mayohr-auto-punch/commit/1453f3d162eba7288ccbf78bbe0128d0e5fd7ee6))
* remove npm whoami check that blocks on invalid token ([c770f4a](https://github.com/awesome-oa-tools/mayohr-auto-punch/commit/c770f4a9e7941f13678e19c60bff6897a61c7c4e))
* update npm publish workflow for trusted publishers ([a5a5e8d](https://github.com/awesome-oa-tools/mayohr-auto-punch/commit/a5a5e8dbd8419e4323c3238a208596689355c294))
* use npm OIDC trusted publishers without NPM_TOKEN ([0af5659](https://github.com/awesome-oa-tools/mayohr-auto-punch/commit/0af56592d986598dc973726d4ea9c52418c47abb))
* use unique Chrome user-data-dir and handle both MFA flows ([07a72aa](https://github.com/awesome-oa-tools/mayohr-auto-punch/commit/07a72aac70a34e723999bd68b68173b33aedec11))
* write .npmrc in project root for release-it auth ([249d3a6](https://github.com/awesome-oa-tools/mayohr-auto-punch/commit/249d3a6fc299b08b6298fc21c0825c2bc71548a5))
* write npm auth token to NPM_CONFIG_USERCONFIG path ([7c43baa](https://github.com/awesome-oa-tools/mayohr-auto-punch/commit/7c43baadb79e06c4ab2612da7346fa7de6dd90fe))


### Features

* add HTTP API punch with browser fallback ([c49495e](https://github.com/awesome-oa-tools/mayohr-auto-punch/commit/c49495e129284437d73a615fe5d8b0efc96ea0b8))

## [1.0.61](https://github.com/awesome-oa-tools/mayohr-auto-punch/compare/1.0.60...1.0.61) (2025-08-11)

## [1.0.60](https://github.com/awesome-oa-tools/mayohr-auto-punch/compare/1.0.59...1.0.60) (2025-06-26)

## [1.0.59](https://github.com/awesome-oa-tools/mayohr-auto-punch/compare/1.0.58...1.0.59) (2025-06-25)

## [1.0.58](https://github.com/awesome-oa-tools/mayohr-auto-punch/compare/1.0.57...1.0.58) (2025-06-25)

## [1.0.57](https://github.com/awesome-oa-tools/mayohr-auto-punch/compare/1.0.56...1.0.57) (2025-06-25)

## [1.0.56](https://github.com/awesome-oa-tools/mayohr-auto-punch/compare/1.0.55...1.0.56) (2025-06-25)

## [1.0.55](https://github.com/awesome-oa-tools/mayohr-auto-punch/compare/1.0.54...1.0.55) (2025-06-25)

## [1.0.54](https://github.com/awesome-oa-tools/mayohr-auto-punch/compare/1.0.53...1.0.54) (2025-06-25)

## [1.0.53](https://github.com/awesome-oa-tools/mayohr-auto-punch/compare/1.0.52...1.0.53) (2025-02-20)

## [1.0.52](https://github.com/awesome-oa-tools/mayohr-auto-punch/compare/1.0.51...1.0.52) (2025-01-23)


### Bug Fixes

* retry failed ([c49f5d0](https://github.com/awesome-oa-tools/mayohr-auto-punch/commit/c49f5d0a7a7d79305ba5b11e356dfe31ae7aa8c0))

## 1.0.51 (2025-01-15)
