# JavaKiller

Утилита на Go для Windows-серверов, предназначенная для мониторинга свободного места на диске, автоматической очистки старых файлов логов, запуска настроенных программ при старте (например, доменов GlassFish) и аварийного завершения процессов `java.exe` с уведомлением в Telegram.

## Возможности

- **Запуск программ при старте** — последовательный запуск приложений и скриптов из `programs.json` (например, `asadmin.bat start-domain domain1`). Поддерживаются как команды-лаунчеры (`wait: true` с таймаутом и защитой от зависания на открытых пайпах дочерних процессов), так и фоновые программы (`wait: false`).
- **Очистка старых логов** — удаление ротированных файлов логов (например, `server.log_2026-07-02T14-39-24`) в указанных директориях, если файл не модифицировался дольше заданного срока (по умолчанию 30 дней). Активные логи (`server.log`) и посторонние файлы не затрагиваются.
- **Мониторинг диска и защита от переполнения** — проверка свободного места на выбранном диске через WinAPI (`GetDiskFreeSpaceExW`):
  - если свободно меньше `ALERT_THRESHOLD_GB` (по умолчанию 15 ГБ) — отправляется предупреждение в Telegram;
  - если свободно меньше `THRESHOLD_GB` (по умолчанию 10 ГБ) — завершаются процессы `java.exe` (`taskkill /F /IM java.exe`) и отправляется уведомление в Telegram.
- **Идентификация сервера в Telegram** — каждое уведомление содержит имя сервера (из `SERVER_NAME` или автоматически из системного `hostname`), локальный IPv4-адрес и букву диска.
- **Устойчивость к сбоям** — ошибки сети, недоступность Telegram API, занятые файлы логов или сбои при запуске отдельных программ логируются и не останавливают работу утилиты.
- **Полноценное логирование с ротацией** — структурированные логи (`log/slog`) пишутся одновременно в консоль и в файлы с разделением по каждому дню и по размеру (по умолчанию 10 МБ).

## Структура проекта (Clean Architecture)

```text
JavaKiller/
├── cmd/
│   └── javakiller/
│       └── main.go                       # Точка входа, сборка зависимостей, graceful shutdown
├── configs/
│   ├── .env.example                      # Шаблон файла конфигурации .env
│   └── programs.example.json             # Шаблон списка программ для запуска при старте
├── internal/
│   ├── domain/                           # Доменные модели и интерфейсы портов (без внешних зависимостей)
│   │   ├── models.go
│   │   └── ports.go
│   ├── usecase/                          # Бизнес-логика (зависит только от internal/domain)
│   │   ├── launcher.go                   # Запуск программ при старте
│   │   └── monitor.go                    # Цикл мониторинга диска и уведомлений
│   ├── config/                           # Загрузка и валидация .env и programs.json
│   │   ├── config.go
│   │   └── programs.go
│   └── infrastructure/                   # Реализации портов domain
│       ├── cleaner/                      # Очистка устаревших файлов логов
│       ├── disk/                         # Проверка свободного места (WinAPI / stub для !windows)
│       ├── logger/                       # Ротируемый файловый логгер (день + размер)
│       ├── netinfo/                      # Определение локального IPv4
│       ├── process/                      # taskkill и запуск внешних команд
│       └── telegram/                     # Отправка уведомлений через Telegram Bot API
├── programs.json                         # Рабочий конфиг программ (рядом с exe)
├── .env                                  # Локальный конфиг с секретами (в .gitignore)
├── .gitignore
├── go.mod
└── go.sum
```

## Требования

- **Для сборки:** [Go 1.23+](https://go.dev/dl/)
- **Для запуска:** Windows x64

## Как скачать проект

Клонируйте репозиторий и загрузите зависимости:

```bash
git clone https://github.com/wh1plash/JavaKiller.git
cd JavaKiller
go mod download
```

Если используете SSH:

```bash
git clone git@github.com:wh1plash/JavaKiller.git
cd JavaKiller
go mod download
```

## Настройка конфигурации

### 1. Файл `.env`

Скопируйте шаблон `configs/.env.example` в корень папки с программой под именем `.env`:

```bash
# Linux / macOS
cp configs/.env.example .env
```

```powershell
# Windows (PowerShell)
Copy-Item configs\.env.example .env
```

При запуске утилита ищет `.env` сначала в текущей рабочей директории, а затем — в папке, где лежит `JavaKiller.exe` (удобно при запуске из Планировщика задач Windows). Системные переменные окружения имеют приоритет над значениями из `.env`.

#### Параметры `.env`

| Параметр | По умолчанию | Описание |
| --- | --- | --- |
| `SERVER_NAME` | системный `hostname` | Имя сервера для уведомлений в Telegram. Если оставить пустым, используется имя компьютера Windows. |
| `DRIVE_LETTER` | `C` | Буква проверяемого диска (`C`, `C:` или `C:\`). |
| `THRESHOLD_GB` | `10` | Критический порог свободного места (в ГБ). Ниже этого значения завершаются процессы `java.exe` и отправляется алерт. |
| `ALERT_THRESHOLD_GB` | `15` | Порог предупреждения (в ГБ). Если место между `THRESHOLD_GB` и `ALERT_THRESHOLD_GB`, отправляется предупреждение в Telegram. |
| `CHECK_INTERVAL` | `5m` | Интервал проверок в формате Go duration (`30s`, `5m`, `1h`). |
| `COMMAND_TIMEOUT` | `30s` | Таймаут выполнения команды `taskkill`. |
| `TELEGRAM_TIMEOUT` | `15s` | HTTP-таймаут запросов к Telegram Bot API. |
| `TELEGRAM_TOKEN` | *(пусто)* | Токен бота, полученный у `@BotFather`. |
| `TELEGRAM_CHAT_ID` | *(пусто)* | Числовой ID чата/пользователя/группы для отправки уведомлений. |
| `APP_LOG_DIR` | `logs` | Папка для логов самой утилиты (относительный путь считается от папки с `.env`). |
| `APP_LOG_MAX_SIZE_MB` | `10` | Максимальный размер одного файла лога в МБ перед ротацией. |
| `APP_LOG_LEVEL` | `INFO` | Уровень логирования: `DEBUG`, `INFO`, `WARN`, `ERROR`. |
| `APP_LOG_FORMAT` | `text` | Формат логов: `text` (читаемый) или `json`. |
| `PROGRAMS_CONFIG` | `programs.json` | Путь к JSON-файлу со списком программ для запуска при старте (относительный путь считается от папки с `.env`). |
| `LOG_DIRS` | *(пусто)* | Папки для очистки старых логов, разделённые `;` (например: `C:\app\logs;D:\server\logs`). Если пусто — очистка отключена. |
| `LOG_MAX_AGE_DAYS` | `30` | Максимальный возраст файла лога в днях по времени последней модификации (`ModTime`). Файлы старше удаляются. |
| `LOG_FILE_PATTERN` | `*.log_*` | Маска (glob) имён удаляемых файлов (регистронезависимая). Несколько масок можно указать через `;`, например `*.log_*;*.log.*`. |
| `LOG_CLEANUP_RECURSIVE` | `false` | Если `true`, очистка выполняется рекурсивно по вложенным подпапкам. |

#### Пример `.env`

```env
SERVER_NAME=Prod-GlassFish-01

DRIVE_LETTER=C
THRESHOLD_GB=10
ALERT_THRESHOLD_GB=15
CHECK_INTERVAL=5m

COMMAND_TIMEOUT=30s
TELEGRAM_TIMEOUT=15s

TELEGRAM_TOKEN=123456789:AAExampleBotTokenHere
TELEGRAM_CHAT_ID=123456789

APP_LOG_DIR=logs
APP_LOG_MAX_SIZE_MB=10
APP_LOG_LEVEL=INFO
APP_LOG_FORMAT=text

PROGRAMS_CONFIG=programs.json

LOG_DIRS=C:\ST\APP\glassfish-4.1.2\glassfish\domains\domain1\logs
LOG_MAX_AGE_DAYS=30
LOG_FILE_PATTERN=*.log_*
LOG_CLEANUP_RECURSIVE=false
```

### 2. Файл `programs.json`

Скопируйте `configs/programs.example.json` в `programs.json` (рядом с `JavaKiller.exe` и `.env`) и укажите программы, которые должны запускаться один раз при старте утилиты:

```json
{
  "programs": [
    {
      "name": "glassfish-domain1",
      "enabled": true,
      "command": "C:\\ST\\APP\\glassfish-4.1.2\\glassfish\\bin\\asadmin.bat",
      "args": ["start-domain", "domain1"],
      "work_dir": "C:\\ST\\APP\\glassfish-4.1.2\\glassfish\\bin",
      "wait": true,
      "timeout": "4m",
      "delay_after": "0s"
    },
    {
      "name": "my-background-service",
      "enabled": false,
      "command": "C:\\Apps\\service\\myservice.exe",
      "args": ["--port", "8080"],
      "work_dir": "C:\\Apps\\service",
      "wait": false,
      "delay_after": "5s"
    }
  ]
}
```

#### Поля элемента `programs`

- `name` *(обязательно)* — имя программы в логах.
- `enabled` *(по умолчанию `true`)* — позволяет временно отключить запуск (`false`) без удаления записи.
- `command` *(обязательно)* — путь к `.exe` или `.bat`/`.cmd` файлу (обратные слеши в JSON нужно экранировать как `\\`).
- `args` *(опционально)* — массив аргументов командной строки.
- `work_dir` *(опционально)* — рабочая директория процесса.
- `wait` *(по умолчанию `true`)*:
  - `true` — ждать завершения команды и записать её вывод в лог (подходит для лаунчеров вроде `asadmin.bat start-domain`);
  - `false` — запустить процесс в фоне, записать его `PID` в лог и сразу перейти к следующей программе.
- `timeout` *(по умолчанию `2m`, только при `wait: true`)* — максимальное время ожидания завершения команды.
- `delay_after` *(по умолчанию `0s`)* — пауза после запуска текущей программы перед запуском следующей.

Если файл `programs.json` отсутствует, утилита запишет информационное сообщение в лог и перейдёт сразу к мониторингу.

## Сборка под Windows

### Кросс-компиляция с Linux / macOS

```bash
GOOS=windows GOARCH=amd64 go build -o JavaKiller.exe ./cmd/javakiller
```

Для более компактного бинарника (без таблицы символов и DWARF):

```bash
GOOS=windows GOARCH=amd64 go build -ldflags="-s -w" -o JavaKiller.exe ./cmd/javakiller
```

### Сборка непосредственно на Windows

**PowerShell:**

```powershell
go build -o JavaKiller.exe .\cmd\javakiller
```

**Command Prompt (cmd):**

```cmd
go build -o JavaKiller.exe ./cmd/javakiller
```

## Развёртывание и запуск на Windows

1. Создайте на сервере папку (например, `C:\Tools\JavaKiller\`) и скопируйте туда три файла:
   - `JavaKiller.exe`
   - `.env`
   - `programs.json` *(если нужен автозапуск программ при старте)*
2. Запустите утилиту из консоли (или настройте автозапуск через **Планировщик задач Windows** при старте системы):

```powershell
.\JavaKiller.exe
```

> **Примечание:** если процессы `java.exe` работают от имени другого пользователя или системной службы, запускайте `JavaKiller.exe` с правами администратора, иначе `taskkill` может вернуть ошибку доступа.

### Порядок работы утилиты

1. Загружает `.env` и валидирует конфигурацию.
2. Инициализирует логгер (`stdout` + файлы в `APP_LOG_DIR`) и определяет имя сервера и локальный IPv4.
3. Выполняет первичную очистку старых логов в `LOG_DIRS` (освобождает место до запуска сервисов).
4. Последовательно запускает все включённые программы из `programs.json`.
5. Запускает бесконечный цикл проверок с периодом `CHECK_INTERVAL`:
   - очистка устаревших логов;
   - проверка свободного места на диске `DRIVE_LETTER`;
   - при `< THRESHOLD_GB` — завершение `java.exe` и отправка алерта в Telegram;
   - при `< ALERT_THRESHOLD_GB` — отправка предупреждения в Telegram.
6. Корректно завершается по `Ctrl+C` (`SIGINT` / `SIGTERM`), закрывая активный файл лога.

### Пример уведомлений в Telegram

```text
[Prod-GlassFish-01 | 192.168.1.25] Warning! Drive C: less than 15 GB of free disk space left: 12 GB
```

```text
[Prod-GlassFish-01 | 192.168.1.25] Warning! Drive C: less than 10 GB of free disk space remains: 8 GB. All Java processes have terminated.
```

## Логирование

Логи самой утилиты сохраняются в директорию `APP_LOG_DIR` (по умолчанию `logs/`):

- первый файл за сутки: `javakiller_2026-11-27.log`;
- при превышении `APP_LOG_MAX_SIZE_MB` (по умолчанию 10 МБ) в тот же день создаются новые части: `javakiller_2026-11-27_001.log`, `javakiller_2026-11-27_002.log` и т.д.;
- при смене даты автоматически открывается файл с новой датой: `javakiller_2026-11-28.log`;
- при перезапуске утилиты в течение дня запись продолжается в последний незаполненный файл за текущую дату.

## Тестирование и проверка кода

```bash
# Запуск всех unit-тестов с детектором гонок и покрытием
go test -race -cover ./...

# Статическая проверка для текущей ОС и для Windows x64
go vet ./...
GOOS=windows GOARCH=amd64 go vet ./...
```
