# Mattermost Reactions Notifier

A server plugin for Mattermost 10.x. The `Reactions` bot sends opt-in direct messages when other users react to a post.

## Packages

Each release contains two installable archives that differ only in manifest language and the baked fallback language (bot profile description, slash-command autocomplete description, and texts for locales other than en/ru). User-facing messages, buttons, and post labels are always localized per user from their Mattermost locale (English or Russian).

| File name | System Console / bot description |
| --- | --- |
| `reactions-notifier-RUS-<version>.tar.gz` | Russian manifest (`plugin.rus.json`), fallback `ru` |
| `reactions-notifier-ENG-<version>.tar.gz` | English manifest (`plugin.json`), fallback `en` |

Install only one package. Both use the same Plugin ID and contain identical functionality; you can switch between RUS and ENG during an upgrade without losing notification settings or onboarding markers.

## Features

- Notifications are disabled by default.
- Onboarding cards are off by default: the bot invites users only when an administrator enables **Send onboarding cards** in the System Console. Otherwise, a user who opens a direct message with the bot and writes a first message receives the settings card in reply.
- Notification settings and onboarding markers survive plugin restarts, upgrades, and temporary deactivation.
- Reactions on the same post are grouped after 20 seconds of inactivity, with a maximum wait of two minutes.
- A single reaction keeps the original `@username reacted with :emoji:` notification.
- Multiple reactions from one user are combined into one message.
- Reactions from multiple users are summarized with user and reaction counts plus an emoji breakdown.
- A one-user summary shows the first five emoji types; a multi-user summary shows the five most frequent emoji types.
- Removed reactions are excluded, and duplicate user/emoji pairs are counted once.
- Reaction preferences are checked again immediately before a summary is sent.
- Reactions on posts from channels the author has muted (or set to never notify on desktop/push) are not notified; a reaction is treated like a mention, so "mention only" channel levels still notify.
- Notifications include a permalink, source post card, a **Settings** button that opens the full settings card, and a stop-following button. Clicking **Settings** never disables notifications by accident.
- An author's own reactions, reactions by bots, reactions on bot, webhook, system, or deleted posts are ignored.
- Notifications respect the author's do-not-disturb status (always suppressed), away-only presence mode, temporary pauses, muted posts, and threads the author unfollowed.
- Re-adding a reaction that was already notified about within the last 10 minutes does not send a duplicate.
- Users can manage notifications with the interactive settings card (buttons in the bot's direct messages) or with the `/reactions` slash command: `/reactions on|off`, `/reactions away|online` (presence mode: only notify while away/offline, or always — the default), `/reactions mute 8h` / `/reactions unmute` (temporary pause, 5m–168h, resumes automatically), `/reactions filter signal|all` (important reactions only or all reactions; only when the administrator allows the filter), `/reactions preview off|channels|all` (quote the reacted-to post never, in channels only, or everywhere — within the administrator ceiling), and `/reactions status`. Typing any message to the bot opens the settings card.
- Each notification carries a "Stop following this post" button: that post stays muted for 7 days (the button then offers to follow it again) without disabling notifications overall.
- The source post text can be quoted in notifications. An administrator ceiling in the System Console bounds the per-user preview setting (settings-card button or `/reactions preview off|channels|all`, cycling off → everywhere → channels only): users who never chose inherit the ceiling, and nobody can exceed it. The `channels` scope excludes direct/group conversations; `all` includes them.

Bots, deleted users, and remote users do not receive onboarding messages. Notification sounds depend on each user's Mattermost settings.

## System Console Settings

- **Enable notifications by default** — users who never toggled notifications receive them by default; an explicit user choice always wins. Off by default.
- **Allow notifications for direct messages and group chats** — when off, reactions on posts from direct/group conversations never trigger notifications. On by default.
- **Maximum source message text shown in notifications** — administrator ceiling for the per-user preview setting: `Off` (never quote), `Channels only` (hide text from direct/group chats), or `Everywhere` (including direct/group chats). Users who never chose inherit this value and can only narrow it. `Off` by default; replaces the former `IncludeMessagePreview` boolean, which must be set again after upgrading.
- **Send onboarding cards to new users** — when on, the bot sends the settings card to new users during onboarding. Off by default.
- **Allow the important-only reaction filter** — when off, the filter button is hidden from the settings card, stored per-user choices are ignored (all reactions are notified), and `/reactions filter` is unavailable. Off by default; re-enabling restores stored choices.
- **Signal emoji names for the important-only filter** — comma-separated emoji names treated as important (empty falls back to a built-in list of work signals — taken into work, done, question, urgent, blocked — without polite reactions like 👍/❤️/😂: `eyes,white_check_mark,heavy_check_mark,question,grey_question,exclamation,grey_exclamation,warning,x,negative_squared_cross_mark,fire,rotating_light,sos,raised_hand`). Custom emoji names can be appended. Applies only when the filter above is allowed.

Pending reaction groups are stored in memory. Restarting or upgrading the plugin discards only summaries still waiting for their 20-second window; saved user settings and onboarding markers are not affected. Multi-node aggregation is not coordinated between Mattermost nodes.

## Requirements

- Mattermost Server 10.x.
- Linux `amd64` or `arm64`.
- A configured `ServiceSettings.SiteURL`.
- Plugins and plugin uploads enabled.

## Installation

1. Open the [latest release](https://github.com/sechexx/mattermost-plugin-reactions-notifier/releases/latest) and download either the `reactions-notifier-RUS-<version>.tar.gz` or the `reactions-notifier-ENG-<version>.tar.gz` package from the Packages table above.
2. Open `System Console -> Plugins -> Plugin Management`.
3. Upload the archive with `Upload Plugin` and enable it.

The bot is created automatically. No token, password, or manual bot setup is required. Existing-user onboarding (only when enabled in the System Console) runs in the background and does not block plugin activation.

## Admin Statistics

A system administrator can send `getuserspls` in a direct message to the `Reactions` bot, or run `/reactions stats` in any channel. The bot replies with the number and usernames of active local users who currently have reaction notifications enabled. The report is always delivered to the administrator's direct messages with the bot, never to a public channel. The legacy `getuserspls` message is ignored outside that direct message and for users without the `manage_system` permission.

## Build and Test

```bash
make release
go test ./...
go vet ./...
```

The installable archive is written to `dist/`.

## License

[MIT](LICENSE)
