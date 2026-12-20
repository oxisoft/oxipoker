<div align="center">

<a href="https://oxisoft.io/open-source/"><img src="app/assets/brand/icon-512.png" alt="Oxi Poker" width="112"></a>

# Oxi Poker

**Self-hosted No-Limit Texas Hold'em for you and your friends.**<br>
One container, invitation links, play in the browser, on Android or on the desktop.<br>
Text chat at every table, voice and video in the full option. No real money, no tracking.

[![Release](https://img.shields.io/github/v/release/oxisoft/oxipoker?label=release&color=1f6feb)](https://github.com/oxisoft/oxipoker/releases/latest)
[![CI](https://github.com/oxisoft/oxipoker/actions/workflows/ci.yml/badge.svg)](https://github.com/oxisoft/oxipoker/actions/workflows/ci.yml)
[![Docker pulls](https://img.shields.io/docker/pulls/oxisoft/oxipoker?color=1f6feb)](https://hub.docker.com/r/oxisoft/oxipoker)
[![F-Droid](https://img.shields.io/badge/Android-F--Droid-1976d2?logo=fdroid&logoColor=white)](https://fdroid.oxisoft.io)
[![License: AGPL-3.0](https://img.shields.io/badge/license-AGPL--3.0-e91e63)](LICENSE)

[**Install guide**](docs/INSTALL.md) · [**Downloads**](https://github.com/oxisoft/oxipoker/releases) · [**F-Droid repo**](https://fdroid.oxisoft.io) · [**Docker Hub**](https://hub.docker.com/r/oxisoft/oxipoker) · [**OxiSoft**](https://oxisoft.io)

<img src="docs/screenshots/table-phone.png" alt="A nine-seat table on Android" width="260">&nbsp;&nbsp;
<img src="docs/screenshots/lobby-phone.png" alt="The lobby" width="260">

</div>

> [!NOTE]
> **1.0.0 released on 2026-12-20.** All six milestones of version 1 are built. See the [CHANGELOG](CHANGELOG.md) and the [roadmap](docs/ROADMAP.md).

## Contents

- [Features](#features)
- [Quick start](#quick-start)
- [Get the apps](#get-the-apps)
- [Documentation](#documentation)
- [Build from source](#build-from-source)
- [Contributing](#contributing)
- [License](#license)
- [About OxiSoft](#about-oxisoft)

## Features

**At the table**
- **Cash games and sit-and-go** tournaments, 2 to 9 seats; the table host sets the starting stack and blinds
- **Spectators** watch any table with hole cards hidden, and join the chat
- **Voice and video** at the table with the full option, powered by [LiveKit](https://livekit.io)
- **Hand history** with replays, and personal stats
- **Classic green felt** or a cyberpunk theme, custom card backs, 12 languages

**On the server**
- **Invite-only accounts:** the admin creates users or sends invitation links
- **Passkeys or passwords,** optional two-factor codes, an admin console with an audit log
- **Fair by design:** the server is the only authority, and each player receives only what their own seat may see, so other players' cards never reach a browser before showdown
- **One container** with SQLite inside and the web app built in; images for `linux/amd64` and `linux/arm64`

## Quick start

Two options, one Compose file:

```sh
mkdir oxipoker && cd oxipoker
curl -LO https://raw.githubusercontent.com/oxisoft/oxipoker/main/deploy/compose.yaml
curl -L https://raw.githubusercontent.com/oxisoft/oxipoker/main/deploy/.env.example -o .env
# edit .env: PUBLIC_URL, ADMIN_USERNAME, ADMIN_PASSWORD

docker compose up -d                   # minimal: game + text chat
docker compose --profile full up -d    # full: + voice and video
```

| Option | Containers | What you get | Extra setup |
|---|---|---|---|
| **Minimal** | `oxipoker` | The game and text chat | An HTTPS proxy |
| **Full** | `oxipoker` + `livekit` | Adds voice and video at every table | A second DNS name, media ports, a TURN certificate ([guide](docs/VOICE-VIDEO.md)) |

The server listens on `127.0.0.1:8080`. Put an HTTPS reverse proxy in front of it: browsers allow passkeys, camera and microphone only over HTTPS. With [Caddy](https://caddyserver.com) that is two lines:

```
poker.example.com {
    reverse_proxy 127.0.0.1:8080
}
```

The game uses a WebSocket (`/api/v1/ws`). Caddy passes it through as is; nginx needs the `Upgrade` and `Connection` headers (example in [docs/VOICE-VIDEO.md](docs/VOICE-VIDEO.md#3-reverse-proxy-for-signalling)).

All data (database, uploads, keys) lives in `./data`. The [install guide](docs/INSTALL.md) covers HTTPS with Caddy or nginx, the first admin, invitations, upgrades, online backup and restore, logs and moving to a new box.

## Get the apps

| Platform | Where | How |
|---|---|---|
| **Browser** | Your server's address | The web app is built into the server |
| **Android** | [fdroid.oxisoft.io](https://fdroid.oxisoft.io) | Install [F-Droid](https://f-droid.org), open fdroid.oxisoft.io on the phone and tap the repository link (or add `https://fdroid.oxisoft.io/fdroid/repo` under Settings, Repositories), then install Oxi Poker. Updates arrive through F-Droid |
| **Windows, macOS, Linux** | [GitHub Releases](https://github.com/oxisoft/oxipoker/releases) | Check the file against `SHA256SUMS` in the same release |

The APK is also attached to every GitHub release. It is signed with Oxi Poker's own key, not through Google Play. The certificate SHA-256 fingerprint is:

```
79:F2:92:04:83:FB:1F:7F:B7:66:36:D9:FF:76:AB:FF:7E:CC:B6:13:6E:B5:62:42:00:61:12:FF:23:9F:33:CD
```

Check a downloaded APK with `apksigner verify --print-certs oxipoker-<version>.apk`. Every Oxi Poker release is signed with this key; an APK with any other fingerprint did not come from us.

## Documentation

| Document | What is in it |
|---|---|
| [Install guide](docs/INSTALL.md) | HTTPS, first admin, invitations, upgrades, backup and restore, logs, moving to a new box |
| [Voice and video](docs/VOICE-VIDEO.md) | LiveKit ports, keys, proxy, TURN certificate, checks |
| [API](docs/API.md) | Every HTTP endpoint and the realtime protocol |
| [Security review](docs/SECURITY-REVIEW.md) | What was checked for 1.0, and the nine findings, all fixed with tests |
| [Roadmap](docs/ROADMAP.md) | Milestones, with a spec for each in [docs/milestones](docs/milestones) |
| [Changelog](CHANGELOG.md) | What changed in every release |

## Build from source

Requirements: Go 1.27, Flutter 3.50, Docker.

```sh
# server alone (embeds a placeholder page instead of the web app)
cd server && go test ./... && go run ./cmd/oxipoker

# web app
cd app && flutter test && flutter build web --release

# the full image, web app included
docker build --build-context webapp=app/build/web -t oxipoker:dev .
```

Repository layout:

- `server/`: Go server (game engine, API, realtime, embedded web app)
- `app/`: Flutter client for web, Android, Windows, macOS and Linux
- `deploy/`: Compose file and settings template
- `docs/`: guides, API, security review, roadmap and milestone specs

## Contributing

Contributions are welcome. Read [CONTRIBUTING.md](CONTRIBUTING.md) first: pull requests need a one-time signature of the [Contributor License Agreement](CLA.md). Please follow the [Code of Conduct](CODE_OF_CONDUCT.md). Security issues go to security@oxisoft.io, see [SECURITY.md](SECURITY.md).

**Translations.** The app speaks 12 languages. Everything except English started as a machine translation, so a native speaker who fixes a few lines makes a real difference. Each language is one file in `app/lib/l10n/`; [CONTRIBUTING.md](CONTRIBUTING.md#translations) shows how to fix a line or add a language with a pull request, no Flutter setup needed.

## License

[GNU Affero General Public License v3.0](LICENSE). If you run a modified version of Oxi Poker for other people, you must offer them the source code of your version.

## About OxiSoft

Oxi Poker is made by [OxiSoft](https://oxisoft.io), a privacy-first software studio building in Go, Flutter and Rust.

- [Our apps](https://oxisoft.io/apps/) for iOS, Android and desktop
- [More open-source projects](https://oxisoft.io/open-source/)
- [OxiSoft F-Droid repository](https://fdroid.oxisoft.io)
- [Blog](https://oxisoft.io/blog/) · [News](https://oxisoft.io/news/) · [Contact](https://oxisoft.io/contact/)
