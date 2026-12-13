# mayohr-auto-punch

Automatic punch in/out for Mayohr (Apollo), written in Go.

`mayohr-punch` signs in to Mayohr through Microsoft single sign-on with a
headless Chrome, answers the multi-factor prompt with a TOTP code, and punches:
**in before noon, out after noon** (Taipei time). It skips Taiwan's holidays,
punches through the Mayohr API and falls back to clicking the web page, retries,
and reports the result to Telegram and/or Microsoft Teams.

Secrets can stay out of files: when the environment does not set one,
`mayohr-punch` reads it from a Bitwarden or Vaultwarden vault with
[rbw](https://github.com/doy/rbw).

> Version 2 is a rewrite of the Node.js version 1, with the same environment
> variables. See [Upgrading from 1.x](#upgrading-from-1x).

## Install

Pick one:

```bash
# From source (Go 1.25 or later)
go install github.com/awesome-oa-tools/mayohr-auto-punch/v2/cmd/mayohr-punch@latest

# Or download a binary from https://github.com/awesome-oa-tools/mayohr-auto-punch/releases
```

Then get a browser. `install-browser` downloads Chrome for Testing into
`~/.cache/mayohr-auto-punch/chrome`, with no root, as `npx puppeteer browsers
install chrome` did in version 1. A Chrome or Chromium on the `PATH`, or
`CHROME_PATH`, works too.

```bash
mayohr-punch install-browser
```

On Linux, Chrome needs its shared libraries. A desktop has them; a minimal
server may not. On Debian or Ubuntu:
`apt install libnss3 libatk-bridge2.0-0 libcups2 libgbm1 libxkbcommon0 libxcomposite1 libxdamage1 libxrandr2 libpango-1.0-0 libasound2`
(`libasound2t64` and the other `t64` names on Ubuntu 24.04).

## Configure

Settings come from the environment, then `~/.mayohr-auto-punch/.env`, then `.env`
in the working directory. A variable that is already set wins.

```bash
mkdir -p ~/.mayohr-auto-punch && chmod 700 ~/.mayohr-auto-punch
wget -O ~/.mayohr-auto-punch/.env \
  https://raw.githubusercontent.com/awesome-oa-tools/mayohr-auto-punch/main/.env.example
chmod 600 ~/.mayohr-auto-punch/.env
vi ~/.mayohr-auto-punch/.env
```

| Variable | Meaning |
|---|---|
| `MS_DOMAIN` | Company domain that the Mayohr login page asks for |
| `MS_USERNAME` | Microsoft account, `user@example.com`. When unset, the username of the vault item of `MS_PASSWORD` |
| `MS_PASSWORD` | **Secret.** Microsoft password |
| `MS_TOPT_SECRET` | **Secret.** TOTP secret: the `otpauth://` URL of the QR code, or the base32 secret |
| `HEADLESS` | `true` unless `false` |
| `TELEGRAM_ENABLED`, `TELEGRAM_CHAT_ID` | Telegram notification |
| `TELEGRAM_BOT_TOKEN` | **Secret.** Telegram bot token |
| `TEAMS_ENABLED` | Microsoft Teams notification |
| `TEAMS_WEBHOOK_URL` | **Secret.** Teams Workflows webhook URL |
| `SCREENSHOT_DIR` | Screenshots of failed steps, default `~/.mayohr-auto-punch/screenshots`; kept 30 days |
| `CHROME_PATH` | The browser to run |

### Secrets from rbw

A secret that the environment does not set is read with `rbw get`:

| Variable | Vault item |
|---|---|
| `MS_PASSWORD` | `MAYOHR_MS_PASSWORD` |
| `MS_TOPT_SECRET` | `MAYOHR_MS_TOTP_SECRET` |
| `TELEGRAM_BOT_TOKEN` | `MAYOHR_TELEGRAM_BOT_TOKEN` (only when `TELEGRAM_ENABLED=true`) |
| `TEAMS_WEBHOOK_URL` | `MAYOHR_TEAMS_WEBHOOK_URL` (only when `TEAMS_ENABLED=true`) |

`<VAR>_RBW_ITEM` names another item, for example
`TEAMS_WEBHOOK_URL_RBW_ITEM=my-teams-webhook`. The value is the item's
password field. Values never appear in arguments, logs or error messages.

A Bitwarden login item holds the account too: when `MS_USERNAME` is unset, it
is the username of the item that `MS_PASSWORD` comes from. So one existing
login item is enough:

```bash
MS_PASSWORD_RBW_ITEM="Company - example.com"   # username and password
```

`mayohr-punch` asks `rbw unlocked` before it reads anything, so a locked vault
fails at once with `rbw is locked: run 'rbw unlock'` instead of waiting for a
pinentry prompt that a timer cannot answer.

> A scheduled run cannot unlock the vault. After a reboot, run `rbw unlock`
> once, or the punch fails, and so does a notification whose secret is in the
> vault. To be told even then, put `TEAMS_WEBHOOK_URL` (or the Telegram token)
> in `~/.mayohr-auto-punch/.env` (mode 600) instead of the vault.

## Run

```bash
mayohr-punch                    # punch now: in before noon, out after
mayohr-punch -dry-run           # log in and stop before the punch; no notification
mayohr-punch test-notify        # send a test message to Telegram / Teams
mayohr-punch run -h             # -attempts, -retry-delay, -timeout, -ignore-holiday, -debug
```

It exits with status 1 when the punch fails, after it notified.

## Schedule with systemd (Linux)

`init/systemd` has a user service and two timers: punch in at a random time
between **09:00 and 09:05**, and out between **18:05 and 18:10**, Monday to
Friday, Taipei time. On the machine itself:

```bash
make install                                   # ~/.local/bin/mayohr-punch and the units
systemctl --user enable --now mayohr-auto-punch-morning.timer mayohr-auto-punch-evening.timer
loginctl enable-linger "$USER"                 # run without a login session
```

Or from another machine: `make deploy HOST=myserver`, then enable the timers
there. To move a window, override the timer; `make deploy` keeps the override:

```bash
systemctl --user edit mayohr-auto-punch-morning.timer
# [Timer]
# OnCalendar=
# OnCalendar=Mon..Fri 09:18 Asia/Taipei
# RandomizedDelaySec=5min        # 09:18 to 09:23
```

Check it with:

```bash
systemctl --user list-timers 'mayohr-auto-punch-*'
journalctl --user -u mayohr-auto-punch -n 100
systemctl --user start mayohr-auto-punch.service   # punch now
```

A run that the machine missed while it was off is not caught up, so a morning
punch never turns into an afternoon punch-out.

With cron instead, add the random delay yourself (`%` must be escaped in a
crontab, and cron's `PATH` must reach `rbw`):

```
PATH=/home/me/.local/bin:/usr/local/bin:/usr/bin:/bin
0 9 * * 1-5  bash -c 'sleep $((RANDOM \% 300)); exec mayohr-punch' >> $HOME/.mayohr-auto-punch/punch.log 2>&1
5 18 * * 1-5 bash -c 'sleep $((RANDOM \% 300)); exec mayohr-punch' >> $HOME/.mayohr-auto-punch/punch.log 2>&1
```

## Run with Docker

The image has `mayohr-punch` and Chromium. It has no rbw, so pass the secrets
in the environment or in the mounted `.env`:

```bash
docker run --rm \
  -v $HOME/.mayohr-auto-punch:/home/mayohr/.mayohr-auto-punch \
  justintw/mayohr-auto-punch:2
```

To keep the secrets in the vault, read them on the host and pass them by name,
so that their values are in no command line:

```bash
MS_PASSWORD=$(rbw get MAYOHR_MS_PASSWORD) MS_TOPT_SECRET=$(rbw get MAYOHR_MS_TOTP_SECRET) \
  docker run --rm -e MS_PASSWORD -e MS_TOPT_SECRET \
  -v $HOME/.mayohr-auto-punch:/home/mayohr/.mayohr-auto-punch \
  justintw/mayohr-auto-punch:2
```

The container runs as uid 1000. Screenshots go to the mounted directory.

## Notifications

Each run sends one message: the punch (`上班打卡成功`, `下班打卡失敗` with the
error), or that today is a holiday. A dry run sends none.

### Microsoft Teams

1. In the Teams channel, open **Workflows** and add the template
   **Send webhook alerts to a channel** (or build a flow from *When a Teams
   webhook request is received* that posts the Adaptive Card).
2. Copy the webhook URL into the vault item `MAYOHR_TEAMS_WEBHOOK_URL` (or
   `TEAMS_WEBHOOK_URL` in `.env`).
3. Set `TEAMS_ENABLED="true"` and run `mayohr-punch test-notify`.

### Telegram

1. Create a bot with [@BotFather](https://t.me/botfather).
2. Create a channel and add the bot as an admin.
3. Get the channel ID from `https://api.telegram.org/bot<bot_token>/getUpdates`.
4. Put the token in the vault item `MAYOHR_TELEGRAM_BOT_TOKEN` (or
   `TELEGRAM_BOT_TOKEN` in `.env`), and set `TELEGRAM_ENABLED="true"` and
   `TELEGRAM_CHAT_ID`.

## Update the password

公司通常每三個月要更換一次密碼。Update the vault item `MAYOHR_MS_PASSWORD`
(machines pick it up on `rbw sync` or within rbw's sync interval), or
`MS_PASSWORD` in `.env`.

## Upgrading from 1.x

The environment variables are the same. What changed:

- **No npm package.** Version 1.2.3 stays on npm; version 2 is a binary
  (`go install`, a release, or the image). `npx mayohr-auto-punch` keeps
  running version 1.
- **No AWS Lambda.** The Lambda handler, the SSM parameters, the S3 screenshot
  upload (`SCREENSHOT_S3_BUCKET`) and the CloudFormation templates are gone.
  Run it on a machine with the systemd timer, cron or Docker instead. In
  Taiwan, run it from a Taiwan IP, or the company's IT sees a foreign login.
- **The image changed.** It runs the Go binary on Debian with Chromium, as the
  user `mayohr`: mount the settings at `/home/mayohr/.mayohr-auto-punch`
  (was `/home/pptruser/...`). It has no Lambda runtime.
- `HEADLESS` is `true` when unset (was `false`).
- A failed punch exits with status 1 (was 0), so systemd and cron see it.
- Screenshots go to `~/.mayohr-auto-punch/screenshots` (was `./screenshots`).
- New: secrets from rbw, Teams notifications, retries, `-dry-run`,
  `test-notify`, `install-browser`.

## Development

```
cmd/mayohr-punch       the command
cmd/capture-requests   records the HTTP traffic of a login, to study page changes
internal/app           one run: holiday, secrets, login, punch, retries, notification
internal/browser       finds Chrome; installs Chrome for Testing
internal/config        settings and .env files
internal/holiday       Taiwan's calendar (github.com/ruyut/TaiwanCalendar)
internal/secret        environment, then rbw
pkg/mayohr             the login and the punch (chromedp)
pkg/notify             Telegram and Teams
pkg/totp               RFC 6238 codes
build/package          Dockerfile
init/systemd           service and timers
```

```bash
make test          # needs Chrome: go run ./cmd/mayohr-punch install-browser
make docker
MAYOHR_SMOKE=1 go test -run Smoke ./pkg/mayohr   # opens the real login page, no credentials
go run ./cmd/capture-requests                     # add -punch to record a real punch too
```

The browser tests run the whole login against local pages that copy the
selectors of Mayohr and Microsoft; no test logs in to the real site.

Release: add a section to `CHANGELOG.md`, then push a tag such as `v2.0.1`. The
workflow publishes the binaries and the image (`2.0.1`, `2.0`, `2`). It never
moves the image's `latest` or GitHub's latest release: those stay on 1.x, which
the Lambda deployments update from.
