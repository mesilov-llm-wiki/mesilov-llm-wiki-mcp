# Продуктовая аналитика через LiteLLM

Документ для владельца вики: как раз в неделю узнать, кто ей пользуется,
что ищут, какие страницы читают и чего не хватает.

[Журнал сервера](operations.md#журнал-вызовов) на это не отвечает: в нём
намеренно нет текстов запросов, аргументов и путей страниц. Если клиенты
подключены [через LiteLLM](deploy.md#подключение-litellm), эти данные уже
есть в базе прокси, дополнительно включать ничего не нужно.

Запросы и интерфейс проверены на LiteLLM v1.114.2 с PostgreSQL 16.
Таблица `LiteLLM_SpendLogs` — внутренняя схема LiteLLM, поэтому после
его обновления [проверьте запросы заново](#обновление-litellm).

## Где смотреть

| Место | Что там | Для чего |
|---|---|---|
| Интерфейс LiteLLM, страница **Logs** | Отдельные вызовы | Быстро посмотреть, что происходит |
| `GET /spend/logs/v2` | Те же записи постранично | Выгрузка и интеграции |
| Таблица `LiteLLM_SpendLogs` в PostgreSQL | Все вызовы | Еженедельный отчёт |
| [Журнал пробелов](deploy.md#журнал-пробелов) | Принятые пробелы и `question_id` | Разбор пробелов без LiteLLM |

### Интерфейс

1. Откройте `https://litellm.example.com/ui/` и войдите администратором.
2. В боковом меню в разделе **Observability** выберите **Logs**, вкладка
   **Request Logs**. По умолчанию показаны последние 24 часа.
3. Нажмите **Filters**, в **Span Type** выберите **MCP**, при необходимости
   укажите **Key Alias** или **Team ID**, затем **Apply Filters**.
   В списке останутся вызовы инструментов, например
   `MCP: team_wiki-wiki_search`, и служебные `MCP: list_tools`.
4. Нажмите на строку. Аргументы вызова лежат внизу карточки, в блоке
   **Metadata**: `mcp_tool_call_metadata.arguments`.

В карточке есть сообщение «Request/Response Data Not Available» с советом
включить `store_prompts_in_spend_logs`. Для аналитики вики это не нужно:
аргументы сохраняются и без этой настройки.

Колонка **Session ID** — не сессия MCP: у каждого вызова она своя. Сессия
MCP записана в **Metadata** как `mcp_session_id`.

### API

Нужен мастер-ключ. Параметры `start_date` и `end_date` обязательны, время
в UTC:

```sh
curl -G "https://litellm.example.com/spend/logs/v2" \
  -H "Authorization: Bearer $LITELLM_MASTER_KEY" \
  --data-urlencode "start_date=2026-12-14 00:00:00" \
  --data-urlencode "end_date=2026-12-21 00:00:00" \
  -d page=1 -d page_size=100
```

В ответе есть и вызовы моделей. Вызовы вики — записи с `call_type`,
равным `call_mcp_tool`.

## Подготовка базы

Один раз создайте представление `wiki_calls`. Имя `team_wiki` замените
на имя сервера из `mcp_servers` в `config.yaml` LiteLLM.

```sql
CREATE VIEW wiki_calls AS
SELECT "startTime" AT TIME ZONE 'UTC' AS at,
       split_part(mcp_namespaced_tool_name, '/', 2) AS tool,
       metadata::jsonb ->> 'user_api_key_alias' AS key,
       metadata::jsonb ->> 'user_api_key_team_alias' AS team,
       metadata::jsonb -> 'mcp_tool_call_metadata' ->> 'mcp_session_id' AS session,
       metadata::jsonb -> 'mcp_tool_call_metadata' -> 'arguments' AS args,
       coalesce(metadata::jsonb ->> 'status', '') = 'failure' AS failed
FROM "LiteLLM_SpendLogs"
WHERE call_type = 'call_mcp_tool'
  AND mcp_namespaced_tool_name LIKE 'team_wiki/%';
```

| Столбец | Что в нём |
|---|---|
| `at` | Время вызова. Недели считаются в часовом поясе сеанса, его меняет `SET TIME ZONE 'Europe/Moscow'` |
| `tool` | `wiki_overview`, `wiki_search`, `wiki_read` или `report_gap` |
| `key`, `team` | Псевдонимы ключа и команды LiteLLM. Пусто, если они не заданы |
| `session` | Сессия MCP. Есть не у всех клиентов |
| `args` | Аргументы вызова |
| `failed` | Сервер вернул ошибку, например страница не найдена |

Для отчёта заведите роль, которой доступно только представление. Остальные
журналы LiteLLM она не прочитает:

```sql
CREATE ROLE wiki_report LOGIN PASSWORD '<пароль>';
GRANT SELECT ON wiki_calls TO wiki_report;
```

## Еженедельный отчёт

### 1. Активные ключи по неделям

```sql
SELECT date_trunc('week', at)::date AS week,
       count(DISTINCT key) AS active_keys,
       count(DISTINCT session) AS sessions,
       count(*) AS calls
FROM wiki_calls
GROUP BY 1 ORDER BY 1;
```

Смотрите на число активных ключей и сессий. Число вызовов растёт и тогда,
когда агент не может найти ответ.

Чтобы видеть людей или команды, выдайте каждому свой ключ с понятным
`key_alias`. Общий ключ выглядит как один пользователь, а ключи без
псевдонима в `active_keys` не попадают. Сессия — не то же, что вопрос:
в веб-интерфейсе одна сессия может охватывать много вопросов.

### 2. Главные темы запросов

```sql
SELECT lower(trim(args ->> 'query')) AS query,
       count(DISTINCT session) AS sessions,
       count(*) AS calls
FROM wiki_calls
WHERE tool = 'wiki_search' AND at > now() - interval '7 days'
GROUP BY 1 ORDER BY sessions DESC, calls DESC LIMIT 30;
```

Это запросы агента, а не вопросы людей: на один вопрос он ищет несколько
раз разными словами. Поэтому сначала идут запросы из большего числа
сессий. Близкие формулировки объедините в темы вручную или моделью.

### 3. Читаемые страницы и страницы без чтений

```sql
SELECT page,
       count(DISTINCT session) AS sessions,
       count(*) AS reads
FROM wiki_calls,
     jsonb_array_elements_text(
       CASE jsonb_typeof(args -> 'paths')
         WHEN 'array' THEN args -> 'paths'
         ELSE jsonb_build_array(args -> 'path')
       END) AS page
WHERE tool = 'wiki_read' AND NOT failed AND page IS NOT NULL
  AND at > now() - interval '30 days'
GROUP BY 1 ORDER BY sessions DESC, reads DESC LIMIT 30;
```

Запрос учитывает чтение и одной страницы, и пакета. `index.md`,
`GLOSSARY.md` и `log.md` агент открывает для навигации, оценивайте их
отдельно.

Списка всех страниц в LiteLLM нет. Чтобы найти страницы без чтений,
сохраните запрос без `LIMIT` в `pages.sql`, выгрузите пути и сравните их
с репозиторием. Команды выполняйте в корне вики, где лежит `knowledge/`.
`DATABASE_URL` — строка подключения к базе LiteLLM:

```sh
psql "$DATABASE_URL" -At -F "$(printf '\t')" -f pages.sql | cut -f1 > read.txt
git -c core.quotePath=false ls-files 'knowledge/*.md' | grep -vxFf read.txt
```

Страница без чтений не обязательно лишняя: её могли не найти поиском или
увидеть только во фрагменте `wiki_search`. Берите период не короче месяца.

### 4. Новые пробелы по причинам

```sql
SELECT args ->> 'reason' AS reason,
       args ->> 'question' AS question,
       min(at) AS first_seen,
       count(*) AS reports
FROM wiki_calls
WHERE tool = 'report_gap' AND NOT failed
  AND at > now() - interval '7 days'
GROUP BY 1, 2 ORDER BY 1, 3;
```

Это самая полезная часть отчёта: из неё получается список страниц, которые
надо написать или обновить. Что делать с каждой причиной — в таблице
[«Разбор»](deploy.md#журнал-пробелов).

Инструмент `report_gap` по умолчанию выключен, как включить — в
[deploy.md](deploy.md#журнал-пробелов). Модель вызывает его не всегда,
поэтому пустой результат не означает, что пробелов нет.

## Чего так не узнать

- Исходный вопрос человека и ответ агента.
- Помог ли ответ.
- Вопросы, при которых агент не обратился к вики.
- Какие поиски ничего не нашли. Число совпадений есть только в журнале
  сервера, текст запроса — только в LiteLLM, общего ключа у записей нет.

## Данные и доступ

- **Приватность.** В базе лежат тексты запросов вместе с именем ключа.
  Предупредите об этом пользователей и ограничьте доступ к базе,
  интерфейсу и мастер-ключу.
- **Срок хранения.** По умолчанию записи не удаляются. Срок задаёт
  `maximum_spend_logs_retention_period` в `config.yaml` LiteLLM. Он действует
  на все журналы прокси, не только на вики, и должен быть длиннее периода
  отчёта:

  ```yaml
  general_settings:
    maximum_spend_logs_retention_period: "90d"
  ```

## Если журналирование ограничено

| Настройка LiteLLM | Аргументы вызовов | Счётчики по ключам, инструментам и дням |
|---|---|---|
| По умолчанию | Сохраняются | Есть |
| `litellm_settings.turn_off_message_logging: true` | **Всё равно сохраняются** | Есть |
| `general_settings.disable_spend_logs: true` | Не сохраняются | Есть, таблица `LiteLLM_DailyUserSpend` |

`turn_off_message_logging` не убирает из базы тексты запросов к вики.
Чтобы их не хранить, нужен `disable_spend_logs`. Тогда из отчёта остаётся
только пункт 1 без числа сессий, а пробелы собирает
[журнал пробелов](deploy.md#журнал-пробелов).

## Обновление LiteLLM

Представление зависит от таблицы LiteLLM. Если новая версия меняет тип
одной из его колонок или удаляет её, PostgreSQL отклонит миграцию. Поэтому
перед обновлением удалите представление, а после создайте его снова
и повторите `GRANT`:

```sql
DROP VIEW wiki_calls;
```

Затем выполните четыре запроса отчёта и сравните результат с прошлым.
