# Развёртывание для LiteLLM

Комплект `deploy/` поднимает на хосте с Docker MCP-сервер одной вики
из Git-репозитория. Новые коммиты вики доходят до сервера без
перезапуска. Хост стоит внутри корпоративной сети и снаружи недоступен,
а из интернета виден только LiteLLM Proxy на периметре. Аутентификацию,
права и учёт берут на себя виртуальные ключи LiteLLM. У самого MCP-сервера
аутентификации нет, поэтому порт на хосте по умолчанию закрыт.

| Где работает LiteLLM | Что подключить | Адрес для LiteLLM |
|---|---|---|
| На другом хосте | `compose.publish.yml`, [установка](#установка) | `http://<внутренний IP>:8080/mcp` |
| На том же Docker-хосте | комплект через `include`, [раздел ниже](#litellm-на-том-же-хосте) | `http://mcp:8080/mcp` |

## Как это устроено

В Compose-проекте два готовых образа, собирать ничего не нужно.

| Сервис | Образ | Что делает |
|---|---|---|
| `git-sync` | `registry.k8s.io/git-sync/git-sync:v4.8.1` | Забирает ветку вики в том `wiki` и атомарно переключает ссылку `/git/current` на новую ревизию |
| `mcp` | `ghcr.io/mesilov-llm-wiki/mcp` | Читает том только для чтения и отдаёт `/mcp` и `/healthz` на порт `8080` |

Сервер открывает корень вики заново на каждый вызов. Поэтому следующий
вызов после переключения ссылки уже видит новую ревизию, а начатый вызов
дочитывает прежнюю. Старые ревизии git-sync удаляет через 10 минут.
При сбое Git-сервера git-sync повторяет попытки бесконечно, а сервер
продолжает отдавать последнюю удачную ревизию. Учётные данные
репозитория получает только `git-sync`.

Шаблон версионируется вместе с сервером: в теге `vX.Y.Z` лежит комплект,
проверенный с образом той же версии. Свою инсталляцию (`.env`,
конфигурацию LiteLLM) держите в приватном репозитории эксплуатации.
Секреты не храните ни там, ни здесь.

## Требования к хосту

- Linux с Docker Engine 25 или новее и Compose v2. Для пробного запуска
  подходит и Docker Desktop на macOS: комплект работает так же, а
  замечание про `ufw` и iptables ниже к нему не относится.
- Исходящий доступ к `ghcr.io`, `registry.k8s.io` и Git-серверу вики.
- Если порт опубликован, входящий доступ к нему только с адресов LiteLLM. Docker публикует
  порты через собственные правила iptables и обходит `ufw`, поэтому
  ограничивайте доступ сетью или файрволом перед хостом.
- Запуск через `docker compose`. `docker stack deploy` не подходит: Swarm
  публикует порты на всех интерфейсах и игнорирует адрес публикации.

## Установка

Шаги описывают LiteLLM на другом хосте.

1. Скачайте комплект из тега выпуска:

   ```sh
   git clone --depth 1 --branch v0.2.0 https://github.com/mesilov-llm-wiki/mesilov-llm-wiki-mcp.git
   cd mesilov-llm-wiki-mcp/deploy
   cp .env.example .env
   ```

2. Заполните `.env`. Обязательна только `WIKI_REPO`. Остальные переменные
   описаны в самом файле.

   | Переменная | Значение |
   |---|---|
   | `COMPOSE_FILE` | `compose.yml` для публичного репозитория, `compose.yml:compose.ssh.yml` для SSH, `compose.yml:compose.https.yml` для токена. Для публикации порта добавьте в конец `:compose.publish.yml` |
   | `WIKI_REPO` | Адрес репозитория |
   | `WIKI_REF` | Ветка или тег, по умолчанию ветка репозитория по умолчанию |
   | `WIKI_SUBDIR` | Путь к вики внутри репозитория, например `/wiki` |
   | `WIKI_SYNC_PERIOD` | Период опроса, по умолчанию `60s` |
   | `WIKI_NAME`, `WIKI_DESCRIPTION` | Имя и описание, которые видит клиент |
   | `MCP_VERSION` | Версия образа сервера |
   | `MCP_PUBLISH`, `MCP_PORT` | Адрес и порт публикации, по умолчанию `127.0.0.1:8080`. Действуют только с `compose.publish.yml` |

   В корне вики должны быть `knowledge/` и `index.md` с `okf_version: "0.3"`.

3. Положите учётные данные в `deploy/secrets/`. Контейнер `git-sync`
   работает от UID 65533, а Compose монтирует файлы секретов без смены
   владельца. Поэтому файлы должны принадлежать UID 65533.

   SSH (`compose.ssh.yml`), ключ развёртывания только на чтение:

   ```sh
   sudo install -o 65533 -g 65533 -m 0400 ~/wiki-deploy-key secrets/git-ssh-key
   ssh-keyscan gitlab.example.com > secrets/known_hosts
   ```

   HTTPS (`compose.https.yml`): токен с правом чтения репозитория и имя
   пользователя в `WIKI_GIT_USERNAME`, например `oauth2` для GitLab.

   ```sh
   sudo install -o 65533 -g 65533 -m 0400 /dev/stdin secrets/git-token <<< "$TOKEN"
   ```

4. Опубликуйте порт для LiteLLM: добавьте `compose.publish.yml`
   в `COMPOSE_FILE` и укажите внутренний IP хоста:

   ```sh
   COMPOSE_FILE=compose.yml:compose.ssh.yml:compose.publish.yml
   MCP_PUBLISH=10.0.0.5
   ```

   Не указывайте публичный адрес и `0.0.0.0`:
   вики станет доступна всем без аутентификации. Если менять адрес
   на работающей установке, `docker compose up -d` пересоздаст контейнер
   `mcp`, и сервер на несколько секунд станет недоступен.

5. Запустите и проверьте:

   ```sh
   docker compose up -d --wait
   docker compose ps
   curl -i http://10.0.0.5:8080/healthz
   ```

   Проверьте, что `/mcp` отдаёт инструменты вики. Сервер работает без
   сессий, поэтому `initialize` перед запросом не нужен, но заголовки
   `Accept` и `MCP-Protocol-Version` обязательны:

   ```sh
   curl -s http://10.0.0.5:8080/mcp \
     -H 'Content-Type: application/json' \
     -H 'Accept: application/json, text/event-stream' \
     -H 'MCP-Protocol-Version: 2025-11-25' \
     -d '{"jsonrpc":"2.0","id":1,"method":"tools/list"}'
   ```

   В ответе должны быть `wiki_overview`, `wiki_read` и `wiki_search`.

   `docker compose up -d` ждёт первой синхронизации: `mcp` стартует, когда
   healthcheck `git-sync` станет зелёным. С `--wait` команда ждёт ещё
   и готовности `mcp`. Если синхронизация не удалась
   за 10 минут, `git-sync` станет `unhealthy`, и `up` завершится ошибкой.
   Причина будет в `docker compose logs git-sync`.

## LiteLLM на том же хосте

Порт на хосте не нужен: подключите комплект к Compose-проекту с LiteLLM,
и прокси обратится к серверу по сети Compose. Скачайте комплект
и положите учётные данные, как в шагах 1 и 3 [установки](#установка),
а настройки вики запишите в отдельный файл, например `wiki.env`.

```yaml
include:
  - path:
      - mesilov-llm-wiki-mcp/deploy/compose.yml
      - mesilov-llm-wiki-mcp/deploy/compose.ssh.yml
    env_file: wiki.env

services:
  litellm:
    # образ, конфигурация и порт LiteLLM
    depends_on:
      mcp:
        condition: service_healthy
```

Файлы комплекта перечисляйте в `path`: `COMPOSE_FILE` из `wiki.env`
на `include` не действует. Файлы учётных данных берутся из
`deploy/secrets/` комплекта. В `config.yaml` LiteLLM укажите
`url: "http://mcp:8080/mcp"`, остальное — как в разделе
[«Подключение LiteLLM»](#подключение-litellm).

Закрытый порт не изолирует вику полностью. В обход LiteLLM её прочитают
любой контейнер той же сети по адресу `http://mcp:8080/mcp` и, на Linux,
процессы самого хоста по внутреннему IP контейнера. Не подключайте
к этой сети посторонние контейнеры и не давайте доступ к хосту тем, кому
нельзя видеть вику.

## Подключение LiteLLM

Зарегистрируйте сервер в `config.yaml` LiteLLM. Имя сервера становится
префиксом инструментов (`team_wiki-wiki_search`): используйте латиницу,
цифры и `_`. `transport` указывайте явно.

```yaml
mcp_servers:
  team_wiki:
    url: "http://10.0.0.5:8080/mcp"
    transport: "http"
    description: "Вики команды"
    forward_client_meta: true
```

`forward_client_meta` передаёт серверу `question_id` клиента. Без неё LiteLLM
молча отбрасывает его, и вызовы одного вопроса в журнале не связать. Настройка
есть в LiteLLM начиная с v1.114.0. Ограничения — в
[operations.md](operations.md#прокси-litellm).

**По умолчанию LiteLLM открывает MCP-сервер всем ключам.** Ограничьте
доступ через `object_permission` ключа или команды:

```sh
curl -X POST "https://litellm.example.com/key/generate" \
  -H "Authorization: Bearer $LITELLM_MASTER_KEY" -H "Content-Type: application/json" \
  -d '{"object_permission": {"mcp_servers": ["team_wiki"]}}'
```

Чтобы ключ без явного списка не получал доступ ко всем серверам, включите
`general_settings.require_key_mcp_access_defined: true`. Клиенты
подключаются к LiteLLM по адресу `https://litellm.example.com/mcp/team_wiki`
с заголовком `x-litellm-api-key: Bearer <ключ>`. Подробности — в
[документации LiteLLM](https://docs.litellm.ai/docs/mcp_control).

Защита Host у сервера срабатывает только на loopback-адресах, поэтому
`--allow-any-host` для обращений по IP хоста не нужен.

## Подключение DeepSeek Harness

DeepSeek Harness (DSH) подключается не к серверу, а к LiteLLM, через
плагин `@deepseek-ai/dsh-mcp-client`. Пример слоя настроек для `--patch`,
проверен с DSH 0.3.0-rc.4 и LiteLLM v1.114.2:

```yaml
- insert:
    - id: team-mcp
      name: '@deepseek-ai/dsh-mcp-client'
      config:
        serverName: team
        transport: streamable-http
        url: https://litellm.example.com/mcp
        headers:
          x-litellm-api-key: !!js "'Bearer ' + process.env.TEAM_KEY"
```

По адресу `/mcp` LiteLLM отдаёт инструменты всех серверов, доступных
ключу. DSH добавляет к имени свой префикс, поэтому инструмент выглядит
как `mcp__team__team_wiki-wiki_search`. Эти имена нужны, если вы
ограничиваете набор инструментов агента. Инструкции сервера DSH
добавляет в системный промпт.

Если модель обслуживает z.ai, включите в `config.yaml` LiteLLM:

```yaml
litellm_settings:
  drop_params: true
```

DSH передаёт параметр `store`, которого у z.ai нет. Без этой настройки
LiteLLM отвечает на запрос ошибкой 400.

DSH 0.3.0-rc.4 не отправляет `_meta` в `tools/call`, поэтому вызовы
одного вопроса в журнале сервера не связать даже с
`forward_client_meta: true`.

## Состояние сервиса

Healthcheck сервиса `mcp` опрашивает `/healthz`. `docker compose ps`
показывает `healthy`, пока вики проходит проверку OKF. Если на работающий
сервер пришла ревизия, которая её не проходит, примерно через 30 секунд
сервис станет `unhealthy`, а после исправления в репозитории вики снова
`healthy`. Контейнер при этом не перезапускается.

Чтобы другой сервис того же проекта дождался готовности вики:

```yaml
depends_on:
  mcp:
    condition: service_healthy
```

Условие действует только при запуске. Когда `mcp` становится `unhealthy`:

- уже запущенные зависимые сервисы продолжают работать, а вызовы
  инструментов вики возвращают ошибку;
- новый запуск зависимого сервиса через `docker compose up` завершится
  ошибкой, пока `mcp` не станет `healthy`.

Если вики не проходит OKF уже при старте, процесс `mcp` завершается,
и Docker запускает его снова. В `ps` тогда может быть `restarting`,
причина — в `docker compose logs mcp`.

## Журнал пробелов

Журнал показывает владельцу вики, на какие вопросы она не ответила.
С ним у модели появляется инструмент `report_gap`: не найдя ответа, она
записывает вопрос и причину. По умолчанию журнал выключен.

**Включение.** Добавьте `:compose.gaps.yml` в конец `COMPOSE_FILE`
и выполните `docker compose up -d --wait`. При подключении через `include`
добавьте файл в список `path`. Нужен образ новее 0.2.0. Журнал лежит
в томе `logs`, а не рядом с вики, и сохраняется при обновлении сервера.
`docker compose down -v` удалит его вместе с томом вики.

**Проверка.** Инструмент должен появиться в `tools/list`. Модель вызывает
его не всегда, поэтому пустой журнал ещё не значит, что пробелов нет.

**Чтение.** Оболочки в образе нет, поэтому файл забирают через `cp`:

```sh
docker compose cp mcp:/logs/gaps.jsonl - | tar -xO
```

Одна строка — одна запись: время, вики, вопрос, причина и `question_id`,
если его передал клиент. Через LiteLLM для этого нужен
[`forward_client_meta`](#подключение-litellm). До первой записи файл пуст.

**Доступ и срок хранения.** В записи есть вопрос в формулировке модели,
и в нём могут оказаться личные или служебные сведения. Сервер
не обезличивает журнал и не удаляет старые записи. Решите заранее, кто его
читает и сколько он хранится. Читать журнал может каждый, у кого есть
доступ к Docker на этом хосте.

**Очистка.** Остановите сервер, сохраните копию, если она нужна, и удалите
том. `llm-wiki-mcp` — имя проекта, замените его, если задавали
`COMPOSE_PROJECT_NAME` или подключали комплект через `include`.

```sh
docker compose stop mcp
docker compose cp mcp:/logs/gaps.jsonl - | tar -xO > gaps-backup.jsonl
docker compose rm -f mcp
docker volume rm llm-wiki-mcp_logs
docker compose up -d --wait
```

**Разбор.** Раз в неделю сгруппируйте вопросы по причине и заведите задачи
в репозитории вики:

| Причина | Что делать |
|---|---|
| `not_found` | Написать страницу или добавить на существующую слова, которыми спрашивают |
| `incomplete` | Дополнить страницу недостающими данными |
| `outdated` | Обновить сведения или подтвердить, что они верны |
| `conflicting` | Устранить расхождение между источниками |

## Обновление

- **Вики.** Ничего делать не нужно: новые коммиты появляются в течение
  периода опроса. Текущая ревизия:
  `docker compose exec git-sync readlink /git/current`. Команда выводит
  относительный путь `.worktrees/<sha>`, ревизия — его последний
  компонент.
- **Сервер.** Поменяйте `MCP_VERSION`, затем выполните
  `docker compose pull && docker compose up -d`. Том с вики сохраняется.
  Сверьте шаблон с `deploy/` нового тега. Шаблон с healthcheck требует
  образ новее 0.2.0: старый не знает флага `--healthcheck`, и `mcp`
  всегда будет `unhealthy`.
- **С 0.2.0 на новый шаблон.** Базовый файл больше не публикует порт MCP.
  Если LiteLLM обращается по IP хоста, до `docker compose up -d` добавьте
  `:compose.publish.yml` в конец `COMPOSE_FILE`. Без него `MCP_PUBLISH`
  и `MCP_PORT` не действуют, предупреждения не будет. Проверьте, что
  `docker compose config` показывает `ports` у `mcp`. Если вы убирали порт
  своим файлом с `ports: !reset []`, он больше не нужен.
- **Вторая вики на том же хосте.** Отдельный каталог с копией комплекта,
  `compose.publish.yml`, свои `COMPOSE_PROJECT_NAME`, `MCP_PORT` и регистрация в LiteLLM.

## Диагностика

| Признак | Причина |
|---|---|
| `/healthz` 503 | Ревизия вики не проходит OKF 0.3: нет `index.md` с версией или каталога `knowledge/`. Исправляют в репозитории вики |
| `mcp` в состоянии `unhealthy`, `/healthz` 200 | Образ 0.2.0 или старше с новым шаблоном. Обновите `MCP_VERSION` |
| `up` ждёт или `git-sync` в состоянии `unhealthy` | Неверный `WIKI_REPO`, нет доступа к Git-серверу или ключу |
| `Permission denied` к ключу или токену | Файл в `deploy/secrets/` не принадлежит UID 65533 |
| `Host key verification failed` | В `secrets/known_hosts` нет ключа Git-сервера |
| LiteLLM на другом хосте не подключается | В `COMPOSE_FILE` нет `compose.publish.yml`, `MCP_PUBLISH` остался `127.0.0.1` или файрвол не пускает адрес LiteLLM |
| `mcp` перезапускается, в логах `cannot open gap log` и `permission denied` | `compose.gaps.yml` подключён с образом 0.2.0 или старше, либо том `logs` создан таким образом. Обновите `MCP_VERSION` и удалите пустой том, как в [очистке](#журнал-пробелов) |
| Новые коммиты не видны, в `docker compose logs git-sync` повторяется `error syncing repo, will retry` | Git-сервер недоступен. Сервер продолжает отдавать последнюю удачную ревизию, а `git-sync` остаётся `healthy`: его healthcheck отражает только первую синхронизацию. После восстановления опрос продолжится сам |
| Новые коммиты не видны, ошибок в логах нет | Не та ветка в `WIKI_REF` или `WIKI_SUBDIR` указывает не туда |

Успешный опрос без новых коммитов git-sync в журнал не пишет. Поэтому
после сбоя восстановление видно по тому, что новые ошибки перестали
появляться, а точнее — по времени последнего fetch, которое обновляется
каждый период опроса:

```sh
docker compose exec git-sync stat -c %y /git/.git/FETCH_HEAD
```

Следующий новый коммит в ветке вики даст в журнале запись
`updated successfully`.
