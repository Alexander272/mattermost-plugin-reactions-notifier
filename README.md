# Mattermost Reactions Notifier

A server plugin for Mattermost 10.x. The `Reactions` bot sends opt-in direct messages when other users react to a post.

## Package

Each release contains a single installable archive: `reactions-notifier-<version>.tar.gz`.

Bot messages, buttons, and post labels are localized per user: each user sees texts in their own Mattermost locale (English or Russian; other locales fall back to English). The plugin description and System Console settings schema in the manifest are in English.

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
- Users can manage notifications with the interactive settings card (buttons in the bot's direct messages) or with the `/reactions` slash command: `/reactions on|off`, `/reactions away|online` (presence mode: only notify while away/offline, or always — the default), `/reactions mute 8h` / `/reactions unmute` (temporary pause, 5m–168h, resumes automatically), `/reactions filter signal|all` (important reactions only or all reactions), and `/reactions status`. Typing any message to the bot opens the settings card.
- Each notification carries a "Stop following this post" button: that post stays muted for 7 days (the button then offers to follow it again) without disabling notifications overall.
- The source post text is quoted in notifications only when an administrator enables it in the System Console, and never for posts from direct or group conversations.

Bots, deleted users, and remote users do not receive onboarding messages. Notification sounds depend on each user's Mattermost settings.

## System Console Settings

- **Enable notifications by default** — users who never toggled notifications receive them by default; an explicit user choice always wins. Off by default.
- **Allow notifications for direct messages and group chats** — when off, reactions on posts from direct/group conversations never trigger notifications. On by default.
- **Include source message text in notifications** — when on, notification cards quote the reacted-to post (never for direct/group conversations). Off by default.
- **Send onboarding cards to new users** — when on, the bot sends the settings card to new users during onboarding. Off by default.
- **Signal emoji names for the important-only filter** — comma-separated emoji names treated as important (empty falls back to a built-in list: eyes, white_check_mark, heavy_check_mark, question, exclamation, fire, rocket).

Pending reaction groups are stored in memory. Restarting or upgrading the plugin discards only summaries still waiting for their 20-second window; saved user settings and onboarding markers are not affected. Multi-node aggregation is not coordinated between Mattermost nodes.

## Requirements

- Mattermost Server 10.x.
- Linux `amd64` or `arm64`.
- A configured `ServiceSettings.SiteURL`.
- Plugins and plugin uploads enabled.

## Installation

1. Open the [latest release](https://github.com/sechexx/mattermost-plugin-reactions-notifier/releases/latest) and download the `reactions-notifier-<version>.tar.gz` package.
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
