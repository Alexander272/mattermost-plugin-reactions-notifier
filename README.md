# Mattermost Reactions Notifier

Серверный плагин для Mattermost 10.x. Уведомления по умолчанию выключены. Пользователь включает их кнопкой в личном сообщении от автоматически созданного бота `Reactions`. После этого при новой реакции автор сообщения получает:

> @alice поставил реакцию :fire: на ваше сообщение.

Логин является обычным Mattermost-упоминанием. Под уведомлением Mattermost показывает карточку исходного сообщения через permalink preview. Собственная реакция автора и реакции на сообщения бота игнорируются.

В тестовой версии приглашение включить уведомления при активации плагина отправляется только пользователю `@v.peyter`. Повторная активация не отправляет приглашение ещё раз.

## Требования

- Mattermost Server 10.x.
- Linux `amd64` (`x86_64`) или `arm64` (`aarch64`).
- Права системного администратора Mattermost.
- На сервере разрешены плагины и их загрузка: `System Console -> Plugins -> Plugin Management`.
- В конфигурации Mattermost заполнен `ServiceSettings.SiteURL`.
- Для карточки исходного сообщения включён `ServiceSettings.EnablePermalinkPreviews`.

## Установка готового выпуска

1. Откройте [последний выпуск](https://github.com/sechexx/mattermost-plugin-reactions-notifier/releases/latest).
2. Скачайте файл `com.github.sechexx.reactions-notifier-<версия>.tar.gz`. Для установки нужен именно `.tar.gz`, не архив исходников `.zip`.
3. В Mattermost откройте `System Console -> Plugins -> Plugin Management`.
4. Нажмите `Upload Plugin`, выберите скачанный `.tar.gz`, затем включите плагин.
5. Пользователь `@v.peyter` получит личное сообщение с кнопкой `Включить уведомления`.
6. После включения попросите другого пользователя поставить реакцию на сообщение `@v.peyter`. Бот пришлёт уведомление с permalink-карточкой исходного сообщения.

Если кнопки загрузки нет, администратор сервера должен включить `Enable Plugin Uploads`. При файловой установке архив можно загрузить командой `mmctl plugin add`, после чего включить плагин командой `mmctl plugin enable com.github.sechexx.reactions-notifier`.

Звук не включается плагином принудительно. Это обычное личное сообщение, поэтому звук и всплывающее уведомление зависят от настроек уведомлений пользователя, режима `Do Not Disturb`, настроек личного канала и клиента Mattermost.

## Сборка

Нужны Go 1.22+, `make`, `tar` и `zip`.

```bash
make release
```

Результат появится в `dist/`:

- `com.github.sechexx.reactions-notifier-0.2.0.tar.gz` — устанавливаемый плагин;
- `mattermost-plugin-reactions-notifier-0.2.0-source.zip` — исходники.

Без локальной установки Go можно собрать плагин через Docker:

```bash
docker run --rm \
  --user "$(id -u):$(id -g)" \
  -e GOCACHE=/tmp/go-cache \
  -e GOMODCACHE=/tmp/go-mod \
  -v "$PWD:/src" \
  -w /src \
  golang:1.22-bookworm \
  make package
```

## Проверка

```bash
go test ./...
go vet ./...
```

## Как выпустить новую версию

1. Измените поле `version` в `plugin.json`.
2. Зафиксируйте изменения в Git.
3. Создайте и отправьте тег с той же версией:

```bash
git tag v0.3.0
git push origin main
git push origin v0.3.0
```

GitHub Actions запустит тесты, соберёт `.tar.gz` и `.zip`, затем приложит их к GitHub Release. Если версия тега не совпадает с `plugin.json`, выпуск завершится ошибкой.

## Как это работает

Плагин реализует серверный хук `ReactionHasBeenAdded`. После добавления реакции он:

1. Получает исходный пост через Plugin API.
2. Проверяет, что реакцию поставил не автор поста и пост написал не бот `Reactions`.
3. Проверяет в KV-хранилище, включил ли автор уведомления.
4. Получает имя пользователя, поставившего реакцию.
5. Получает или создаёт личный канал между ботом и автором поста.
6. Создаёт в этом канале обычный пост от бота с абсолютным permalink исходного сообщения.

Кнопки обрабатываются методом `ServeHTTP`. Запрос принимается только от авторизованного пользователя из его личного канала с ботом. После нажатия плагин сохраняет состояние в KV-хранилище и меняет кнопку `Включить уведомления` на `Выключить уведомления` или обратно.

Бот создаётся или обновляется методом `EnsureBotUser` при каждой активации плагина. Отдельный токен, пароль или вручную созданная учётная запись не нужны.

## Ссылки

- [Mattermost server plugin hooks](https://developers.mattermost.com/integrate/plugins/components/server/)
- [Mattermost plugin manifest](https://developers.mattermost.com/integrate/plugins/manifest-reference/)
- [Mattermost plugin starter template](https://github.com/mattermost/mattermost-plugin-starter-template)

## Лицензия

[MIT](LICENSE)
