# Конструктор Telegram-бота для EZ-X

Откройте **Аддоны → Добавить конструктор Telegram-бота**, задайте приветствие и команды, проверьте ответы в предпросмотре и сохраните настройки. Аддон появится в списке установленных. Сообщения отправляются как простой текст. `/start` показывает приветствие, `/help` перечисляет команды. Бот отвечает в личных чатах.

## Запуск тестового бота

Возьмите токен отдельного тестового бота у [@BotFather](https://t.me/BotFather). Сервис использует long polling и сам обновляет меню команд при запуске. Для токена с активным webhook запуск завершится с ошибкой. [Telegram Bot API](https://core.telegram.org/bots/api#getting-updates)

На Linux VPS со стандартной установкой EZ-X выполните из корня репозитория. Для сборки нужен Go версии из `backend/go.mod`.

```bash
sudo bash addons/telegram-bot/install.sh
sudoedit /etc/ez-x-telegram/bot.env
```

В файл с правами `0600` добавьте строку `EZ_X_TELEGRAM_TOKEN=токен`. Затем запустите службу и проверьте её журнал.

```bash
sudo systemctl enable --now ez-x-telegram-bot.service
sudo journalctl -u ez-x-telegram-bot.service -n 25 --no-pager
```

Отправьте боту `/start`, `/help` и одну из ваших команд. После изменения ответов в панели примените сохранённые настройки.

```bash
sudo bash addons/telegram-bot/install.sh --apply
```

Панель хранит конфигурацию аддонов в каталоге `addons` рядом с `panel-state.json`. Установщик передаёт боту отдельную копию JSON. Токен хранится только в конфигурации службы. Бот работает под отдельным системным пользователем и не использует API-ключ панели. Для запуска вручную передайте путь к манифесту через `-config`, а путь к файлу токена через `-token-file`.

```bash
cd backend
go run ./cmd/telegram-bot -check -config /путь/к/telegram-bot.json
```

Чтобы остановить бота и отключить автозапуск, выполните `sudo systemctl disable --now ez-x-telegram-bot.service`. Настройки в панели можно использовать при следующем запуске.
