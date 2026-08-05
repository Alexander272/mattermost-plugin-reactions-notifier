# Mattermost Reactions Notifier

A server plugin for Mattermost 10.x. The `Reactions` bot sends opt-in direct messages when other users react to a post.

## Choose Your Package

Each release contains two installable archives:

| File name | Bot language |
| --- | --- |
| `com.github.sechexx.reactions-notifier-RUS-<version>.tar.gz` | Russian (Русский) |
| `com.github.sechexx.reactions-notifier-ENG-<version>.tar.gz` | English |

Install only one package. Both packages use the same Plugin ID and contain identical functionality; the plugin description, bot messages, buttons, and post labels are localized. You can switch between RUS and ENG during an upgrade without losing notification settings or onboarding markers.

## Features

- Notifications are disabled by default.
- On first activation, the bot invites every active local user to enable notifications. New users receive the same invitation automatically.
- Notification settings and onboarding markers survive plugin restarts, upgrades, and temporary deactivation.
- Reactions on the same post are grouped after 20 seconds of inactivity, with a maximum wait of two minutes.
- A single reaction keeps the original `@username reacted with :emoji:` notification.
- Multiple reactions from one user are combined into one message.
- Reactions from multiple users are summarized with user and reaction counts plus an emoji breakdown.
- A one-user summary shows the first five emoji types; a multi-user summary shows the five most frequent emoji types.
- Removed reactions are excluded, and duplicate user/emoji pairs are counted once.
- Reaction preferences are checked again immediately before a summary is sent.
- Notifications include a permalink, source post card, and an enable/disable button.
- An author's own reactions and reactions on bot or incoming webhook posts are ignored.

Bots, deleted users, and remote users do not receive onboarding messages. Notification sounds depend on each user's Mattermost settings.

Pending reaction groups are stored in memory. Restarting or upgrading the plugin discards only summaries still waiting for their 20-second window; saved user settings and onboarding markers are not affected. Multi-node aggregation is not coordinated between Mattermost nodes.

## Requirements

- Mattermost Server 10.x.
- Linux `amd64` or `arm64`.
- A configured `ServiceSettings.SiteURL`.
- Plugins and plugin uploads enabled.

## Installation

1. Open the [latest release](https://github.com/sechexx/mattermost-plugin-reactions-notifier/releases/latest) and download either the `RUS` or `ENG` `.tar.gz` package from the table above.
2. Open `System Console -> Plugins -> Plugin Management`.
3. Upload the archive with `Upload Plugin` and enable it.

The bot is created automatically. No token, password, or manual bot setup is required. Existing-user onboarding runs in the background and does not block plugin activation.

## Admin Statistics

A system administrator can send `getuserspls` in a direct message to the `Reactions` bot. The bot replies with the number and usernames of active local users who currently have reaction notifications enabled. The command is ignored outside that direct message and for users without the `manage_system` permission.

## Build and Test

```bash
make release
go test ./...
go vet ./...
```

Both installable archives are written to `dist/`.

## License

[MIT](LICENSE)
