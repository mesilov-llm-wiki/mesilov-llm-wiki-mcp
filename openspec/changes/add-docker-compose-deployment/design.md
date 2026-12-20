# Design

## Context

Мотивация описана в `proposal.md`, варианты сравнивались в #16, выбран
вариант A (сайдкар git-sync). Целевая среда MVP — хост с Docker в
закрытой подсети внутри корпоративной сети, которая снаружи недоступна.
Из интернета доступен только LiteLLM Proxy на периметре. Он единственный
обращается к порту MCP и отвечает за аутентификацию (виртуальные ключи),
права и учёт.

Что уже гарантирует сервер (требование `wiki-content-access`
«Актуальность содержимого»):

- `corpus.Open` открывает корень через `os.OpenRoot` на каждый вызов и
  на каждый `/healthz`. Символическая ссылка корня разрешается в момент
  открытия, и вызов дочитывает тот каталог, с которым начал.
- Поиск сверяет пути, размеры и mtime файлов. Если корень стал другим
  каталогом (`os.SameFile`), индекс строится заново: 0,3–0,6 с на Hexlet.
- Защита Host в go-sdk v1.9.1 (`mcp/streamable.go`) отклоняет запрос,
  только если он пришёл на loopback-адрес с не-loopback `Host`.
  В контейнере запросы от LiteLLM приходят на сетевой интерфейс
  контейнера, поэтому `--allow-any-host` не нужен.
- Если вики нет, процесс завершается до открытия транспорта.
- Сервер работает stateless с JSON-ответами.

## Сведения из документации сервисов (проверено 2026-12-20)

**git-sync** ([README](https://github.com/kubernetes/git-sync),
[ssh.md](https://github.com/kubernetes/git-sync/blob/master/docs/ssh.md),
[releases](https://github.com/kubernetes/git-sync/releases)):

- Последний стабильный выпуск: `v4.8.1`, образ
  `registry.k8s.io/git-sync/git-sync:v4.8.1`.
- Переменные: `GITSYNC_REPO`, `GITSYNC_REF` (по умолчанию `HEAD`, то есть
  ветка по умолчанию), `GITSYNC_ROOT`, `GITSYNC_LINK` (по умолчанию имя
  репозитория), `GITSYNC_PERIOD` (по умолчанию `10s`).
- `GITSYNC_MAX_FAILURES` по умолчанию `0`: первая же ошибка синхронизации
  завершает git-sync. Отрицательное значение означает повторять бесконечно.
  До первой успешной синхронизации git-sync повторяет попытки сам
  (`--init-period` и `--init-max-failures` есть с v4.7.0).
- Ссылка обновляется атомарно и, по документации, всегда валидна. Цель
  ссылки — «implementation detail»: документирован только последний
  компонент (хэш ревизии), а относительность не гарантирована. Поэтому
  том монтируется в оба контейнера по **одному и тому же пути** `/git`,
  и тогда ссылка разрешается одинаково, будь она относительной или
  абсолютной.
- `GITSYNC_STALE_WORKTREE_TIMEOUT` по умолчанию `0`: старые worktree
  удаляются сразу. Ставим `10m`, чтобы вызов на старом снимке не терял
  файлы. С какой версии есть флаг, не указано; проверяем через `--help`
  на v4.8.1.
- SSH: `GITSYNC_SSH_KEY_FILE` (по умолчанию `/etc/git-secret/ssh`).
  Проверка `known_hosts` включена по умолчанию, файл задаёт
  `GITSYNC_SSH_KNOWN_HOSTS_FILE` (по умолчанию `/etc/git-secret/known_hosts`).
  SSH требует, чтобы UID был в `/etc/passwd`. В образе для этого создан
  UID 65533; для другого UID нужен `GITSYNC_ADD_USER=true`.
- HTTPS-токен: `GITSYNC_USERNAME` и `GITSYNC_PASSWORD_FILE`. Файл
  перечитывается перед каждой синхронизацией (v4.6.0+).
- `GITSYNC_HTTP_BIND` включает эндпоинт `/`: до первой синхронизации он
  отвечает 5xx, после неё 200.
- Репозитории `file://` в документации не упоминаются.

**git-sync, исходники `v4.8.1`** (`main.go`, `Dockerfile.in`, `test_e2e.sh`;
задача 1.1):

- `publishSymlink` создаёт **относительную** ссылку (`filepath.Rel`) на
  `<root>/.worktrees/<hash>`, а файл `.git` в worktree переписывается
  на относительный путь, «so that other containers can use a different
  volume mount name». Одинаковый путь `/git` в обоих контейнерах
  оставляем: он проще для документации и не зависит от этой детали.
- `--stale-worktree-timeout` / `GITSYNC_STALE_WORKTREE_TIMEOUT` есть.
- `file://` поддерживается: e2e-тесты git-sync используют
  `--repo=file://...`. Смоук-тест может обойтись без `git daemon`.
- `--init-max-failures` по умолчанию берёт значение `--max-failures`,
  поэтому `GITSYNC_MAX_FAILURES=-1` означает бесконечные повторы
  и до первой синхронизации.
- Образ работает от `65533:65533`, запись в `/etc/passwd` для SSH уже
  есть, `HOME=/tmp`, каталог `/git` принадлежит 65533 с правами `02775`.

**Docker Compose**
([secrets](https://docs.docker.com/compose/how-tos/use-secrets/),
[container-spec](https://docs.docker.com/reference/compose-file/container-spec/),
[interpolation](https://docs.docker.com/compose/how-tos/environment-variables/variable-interpolation/)):

- Секрет из файла монтируется bind-mount в `/run/secrets/<имя>`. Поля
  `uid`, `gid` и `mode` для файловых секретов без Swarm игнорируются.
  Поэтому файл ключа на хосте должен быть читаем для UID 65533:
  `chown 65533:65533` и `chmod 0400`.
- Секрет можно взять из переменной окружения хоста (`environment:`).
  Это поддерживает только Compose, но этого достаточно для токена.
- `.env` в каталоге первого `-f` файла загружается автоматически.
  `${VAR:?msg}` прерывает запуск, если переменная не задана.
- `ports: "IP:HOST:CONTAINER"`. Без IP порт открывается на `0.0.0.0`.
- `healthcheck` с `CMD` требует бинарник в образе. В образе MCP есть
  только сервер, а у git-sync, судя по документации, есть HTTP-эндпоинт
  без клиента. Поэтому health-проверки контейнеров не используем.

**LiteLLM** ([mcp](https://docs.litellm.ai/docs/mcp),
[mcp_config_reference](https://docs.litellm.ai/docs/mcp_config_reference),
[mcp_control](https://docs.litellm.ai/docs/mcp_control)):

- Регистрация в `config.yaml`: `mcp_servers.<имя>` с ключами `url`,
  `transport: "http"` и `description`. `transport` нужно задавать явно:
  у API управления по умолчанию `sse`.
- Имя сервера должно соответствовать SEP-986 (латиница, цифры, `_`).
  Инструменты видны как `<имя>-wiki_search`.
- **По умолчанию любой ключ видит любой MCP-сервер.** Ограничение
  задаётся через `object_permission.mcp_servers` у ключа или команды
  (списки ключа и команды пересекаются). Строгий режим включает
  `general_settings.require_key_mcp_access_defined: true`.
- Клиенты подключаются к LiteLLM по `/mcp/<имя>` с заголовком
  `x-litellm-api-key: Bearer <ключ>`.
- Вызов без `Mcp-Session-Id` открывает новую upstream-сессию; для
  stateless-сервера это не проблема.

## Goals / Non-Goals

**Goals:** сценарий «скачал, заполнил `.env`, положил ключ,
`docker compose up -d`» для LiteLLM в подсети; обновление вики без
перезапуска; проверка комплекта в CI, чтобы он не устаревал.

**Non-Goals:** TLS, аутентификация и свой прокси перед MCP; доступ
из интернета; Kubernetes; архив комплекта в GitHub Release; изменения
кода сервера и `Dockerfile`; проверки содержимого вики; показ ревизии
вики; несколько вики в одном комплекте (поднимается второй экземпляр
с другим `COMPOSE_PROJECT_NAME` и портом).

## Decisions

### `deploy/compose.yml`

```yaml
services:
  git-sync:
    image: registry.k8s.io/git-sync/git-sync:v4.8.1
    user: "65533:65533"
    restart: unless-stopped
    environment:
      GITSYNC_REPO: ${WIKI_REPO:?set WIKI_REPO in .env}
      GITSYNC_REF: ${WIKI_REF:-HEAD}
      GITSYNC_ROOT: /git
      GITSYNC_LINK: current
      GITSYNC_PERIOD: ${WIKI_SYNC_PERIOD:-60s}
      GITSYNC_MAX_FAILURES: "-1"
      GITSYNC_STALE_WORKTREE_TIMEOUT: 10m
      GITSYNC_SSH_KEY_FILE: /run/secrets/git-ssh-key
      GITSYNC_SSH_KNOWN_HOSTS_FILE: /run/secrets/git-known-hosts
    secrets: [git-ssh-key, git-known-hosts]
    volumes: [wiki:/git]
  mcp:
    image: ghcr.io/mesilov-llm-wiki/mcp:${MCP_VERSION:-0.2.0}
    user: "65533:65533"
    restart: unless-stopped
    read_only: true
    environment:
      WIKI_ROOT: /git/current${WIKI_SUBDIR:-}
      WIKI_NAME: ${WIKI_NAME:-wiki}
      WIKI_ADDR: 0.0.0.0:8080
    ports: ["${MCP_PUBLISH:-127.0.0.1}:${MCP_PORT:-8080}:8080"]
    volumes: [wiki:/git:ro]
volumes:
  wiki: {}
secrets:
  git-ssh-key: {file: ./secrets/git-ssh-key}
  git-known-hosts: {file: ./secrets/known_hosts}
```

- **Один путь `/git` в обоих контейнерах.** Ссылка и `.git`
  относительные (см. исходники), но одинаковый путь избавляет
  оператора от лишней детали и не зависит от реализации git-sync.
- **UID 65533 зафиксирован, без переменной.** Он создан в образе
  git-sync для SSH. MCP работает с тем же UID, поэтому права на чтение
  не зависят от umask. Это сочетается с #5: `user:` переопределяет USER
  образа MCP.
- **`GITSYNC_MAX_FAILURES=-1` и `restart: unless-stopped`.** Сбой сети
  или Git-сервера не останавливает синхронизацию. Пока git-sync
  повторяет попытки, ссылка остаётся на последней удачной ревизии,
  и MCP продолжает отдавать её.
- **Старт до первой синхронизации.** MCP завершится, потому что
  `/git/current` ещё нет, и `restart: unless-stopped` будет поднимать
  его, пока ссылка не появится. Healthcheck для `depends_on` нельзя
  сделать без бинарника-клиента в образах. Поведение и время до
  готовности проверяются в задаче 1.2.
- **Ключ на хосте:** `secrets/git-ssh-key` с владельцем 65533 и правами
  `0400`, `secrets/known_hosts` из `ssh-keyscan <git-host>`. Это шаг
  в `docs/deploy.md`.
- **Публичный репозиторий и HTTPS-токен.** Секреты в Compose нельзя
  сделать необязательными. Выбор (override-файлы
  `compose.https.yml` / `compose.public.yml`, заглушки или профили)
  фиксируется в задаче 1.3. Для токена — `GITSYNC_USERNAME`,
  `GITSYNC_PASSWORD_FILE` и секрет из файла или переменной окружения.
- **Адрес публикации.** По умолчанию loopback, чтобы скопированный
  `.env.example` ничего не открыл в сеть. Для LiteLLM оператор
  указывает внутренний IP хоста; файрвол пропускает на порт только
  адреса LiteLLM.
- **Вики в подкаталоге репозитория** задаётся через `WIKI_SUBDIR=/путь`.
- **Обновление версии сервера:** изменить `MCP_VERSION`, затем
  `docker compose pull && docker compose up -d`. Том с вики сохраняется.

### Где живёт комплект

Шаблон `deploy/` хранится и версионируется в этом репозитории, а не
в отдельном репозитории организации. Его переменные — это контракт образа
MCP, поэтому CI ловит расхождение в том же PR, а тег выпуска фиксирует
образ вместе с проверенным комплектом. Отдельный репозиторий
(`mesilov-llm-wiki-deploy`) имеет смысл, когда в одной инсталляции
разворачиваются несколько продуктов организации или появляются другие
способы развёртывания со своим циклом выпусков. Конкретная инсталляция
организации (`.env`, конфигурация LiteLLM) живёт в её приватном
ops-репозитории; секреты не хранятся ни там, ни здесь.

### `docs/deploy.md`

Сценарий по шагам:
- требования к хосту: Docker с Compose v2, доступ к GHCR, `registry.k8s.io`
  и Git-серверу;
- скачивание `deploy/` из тега: `git clone --depth 1 --branch vX.Y.Z`
  или `curl` файлов;
- `.env`, ключ (`chown 65533`, `0400`), `known_hosts` (`ssh-keyscan`);
- `docker compose up -d`, проверка `/healthz` и `docker compose logs git-sync`;
- LiteLLM:

  ```yaml
  mcp_servers:
    team_wiki:
      url: "http://<IP>:8080/mcp"
      transport: "http"
      description: "Вики команды"
  ```

  Ключ с доступом только к этому серверу:
  `{"object_permission": {"mcp_servers": ["team_wiki"]}}`. Предупреждение,
  что без ограничения сервер видят все ключи. Рекомендуем
  `require_key_mcp_access_defined: true`. Адрес для клиентов —
  `https://<litellm>/mcp/team_wiki` с `x-litellm-api-key`;
- сеть и отсутствие аутентификации у MCP;
- обновление вики (период опроса) и версии сервера;
- диагностика: 503 — вики не проходит OKF; ошибки доступа в журнале
  git-sync; права на ключ.

Раздел LiteLLM в `docs/operations.md` с пометкой «не проверено»
заменяется ссылкой на `docs/deploy.md`.

### Проверка в CI

`scripts/smoke_deploy.py <образ-mcp>`:

1. Создаёт во временном каталоге bare-репозиторий с вики из
   `testdata/wiki`. git-sync читает его по `file:///repo` из
   смонтированного только для чтения каталога.
2. Запускает `deploy/compose.yml` с тестовым override: репозиторий
   без ssh, `WIKI_SYNC_PERIOD=1s`, `image:` проверяемого MCP, случайный
   порт, уникальное имя проекта.
3. Ждёт 200 от `/healthz` и проверяет исходный текст статьи. Делает
   запрос к `/mcp` с `Host: 192.0.2.10:8080` и проверяет, что защита
   Host не мешает обращению по IP хоста.
4. Делает коммит с изменённой статьёй и новым уникальным словом.
   В фоне опрашивает `/healthz` каждые 50 мс.
5. До 30 с ждёт, пока `wiki_read` вернёт новый текст. Затем проверяет,
   что `wiki_search` находит уникальное слово, что `wiki_read` пути
   `.git` отвечает «не найдено», что ID и `StartedAt` MCP-контейнера
   не изменились и что все ответы `/healthz` были 200.
6. В `finally` выполняет `docker compose down -v`.

Шаг запускается в `check.yml` после `smoke_image.py` на том же
`llm-wiki-mcp:check`. Офлайн-проверки `compose.yml` добавляются
в `scripts/test_distribution.py`: образы закреплены тегами, у `mcp`
том `:ro` и `read_only`, нет секретов и `GITSYNC_*`, публикация
по умолчанию на `127.0.0.1`, путь тома `/git` в обоих сервисах.

## Risks / Trade-offs

- **Нет аутентификации на MCP.** Всё держится на изоляции подсети
  и правах ключей LiteLLM, которые по умолчанию открыты. Снижаем риск
  так: loopback по умолчанию, явные предупреждения и пример ограничения
  ключа в `docs/deploy.md`.
- **Внешний образ в CI** (`registry.k8s.io`). Если реестр недоступен,
  CI упадёт; версия закреплена, повторный запуск помогает.
- **Недокументированное в git-sync** (относительная ссылка, `file://`)
  подтверждено по исходникам `v4.8.1`. При обновлении версии git-sync
  это закрепляет смоук-тест.
- **Права на ключ.** Файловый секрет — bind-mount без смены владельца.
  Если ключ не принадлежит UID 65533, git-sync не сможет его прочитать.
  Шаг описан в документации, ошибка видна в журнале git-sync.
