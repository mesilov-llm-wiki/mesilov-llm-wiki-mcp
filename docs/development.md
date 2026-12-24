# Разработка и выпуск

Процесс работы с задачами, OpenSpec и worktree описан в
[AGENTS.md](../AGENTS.md) и скилле
[repo-maintainer](../.claude/skills/repo-maintainer/SKILL.md).

## Проверки

```sh
go vet ./...
go test -race ./...
python3 scripts/test_distribution.py
python3 scripts/test_jtbd.py
```

Тест транспорта открывает порт на loopback и собирает подпроцесс.
Регрессионная проверка поиска — в [search.md](search.md#регрессионная-проверка),
совместимость с клиентами — в [compatibility.md](compatibility.md).

## Политика чтения

Памятка для модели состоит из политики чтения `internal/server/reading-policy.md`
и указаний по работе через сервер `internal/server/instructions.md`. Оба
файла встраиваются в бинарник через `go:embed`. Сервер не читает правила
из обслуживаемой вики, в том числе из `.agents/skills/`.

Политика — точная копия файла `skills/wiki-query/references/reading-policy.md`
из [llm-wiki-skill](https://github.com/mesilov-llm-wiki/llm-wiki-skill), поэтому
локальный навык и сервер дают модели одни и те же правила. Она на русском,
указания по работе через сервер — на английском. Путь к оригиналу и полный SHA
коммита записаны в `internal/server/reading-policy.source`. Копию вручную
не правьте: сначала измените файл в навыке.

Чтобы обновить политику, скопируйте файл из проверенного коммита навыка
и запишите источник. Перед каждой пересборкой сверяйте байты:

```sh
POLICY_SHA=<полный SHA коммита llm-wiki-skill>
git -C ../llm-wiki-skill show "$POLICY_SHA:skills/wiki-query/references/reading-policy.md" > internal/server/reading-policy.md
printf 'origin: skills/wiki-query/references/reading-policy.md\ncommit: %s\n' "$POLICY_SHA" > internal/server/reading-policy.source
git -C ../llm-wiki-skill show "$POLICY_SHA:skills/wiki-query/references/reading-policy.md" | cmp - internal/server/reading-policy.md
go test ./internal/server
```

Тесты проверяют формат отметки, отсутствие имён инструментов и команд
в политике и её место в памятке. После замены политики повторите
[парную приёмку J01–J32](../testdata/jtbd/README.md).

## Docker-образ

Локальная проверка до выпуска использует непубликуемый образ и две
разные вики. Нужны Docker, Python 3 и подготовленный снимок Hexlet
(`python3 scripts/prepare_search.py runs/hexlet`).

```sh
docker build -t llm-wiki-mcp:check .
python3 scripts/smoke_image.py llm-wiki-mcp:check runs/hexlet
python3 scripts/smoke_deploy.py llm-wiki-mcp:check
python3 scripts/smoke_proxy.py llm-wiki-mcp:check
```

`smoke_deploy.py` поднимает прокси и одну вики на локальном
bare-репозитории, делает коммит и проверяет, что новый текст виден
без перезапуска MCP, а `/healthz` всё время отвечает 200. Затем он ломает
и восстанавливает версию OKF и проверяет состояния `unhealthy`
и `healthy` и запуск зависимого сервиса. Ему нужны
Git и `sudo` без пароля: файл токена передаётся UID 65533, как это
делает оператор. Все запросы идут через прокси, его порт публикуется
только на `127.0.0.1`.
В конце подключается `compose.gaps.yml`: тест читает, сохраняет
и очищает журнал пробелов командами из `docs/deploy.md`. Затем
добавляется `compose.analytics.yml`: проверяются оба уровня, общий том
и очистка командой из `docs/analytics.md`. Для неё нужен образ `busybox`.

`smoke_proxy.py` поднимает за прокси несколько вики. Он проверяет отказ без
токена, маршрутизацию по имени, запрет двух вики с одним именем, добавление
и удаление вики без перезапуска остальных и TLS с сертификатом тестового
центра. Скрипты используют свои сети и порты, их можно запускать
одновременно.

## Выпуск

Начните с issue по шаблону
[«Выпуск версии»](../.github/ISSUE_TEMPLATE/release.md): в нём чек-лист
всех шагов, ниже — подробности и команды. Issue закрывают после публикации,
поэтому в PR выпуска пишите `Refs #N`, а не `Closes #N`.

Отправка ветки запускает проверки без публикации. Только отправка
тега версии после ручной приёмки запускает выпуск: бинарники в
GitHub Releases и образ `ghcr.io/mesilov-llm-wiki/mcp`. Для `v0.1.0` образ
получит теги `0.1.0` и `latest`. Для `v0.2.0-rc.1` он получит только
`0.2.0-rc.1`. Используйте версии без метаданных `+build`, чтобы версия
после удаления `v` была допустимым тегом Docker.

### Кандидат на стенде

Версию выпускают только после проверки кандидата на стенде
[llm-wiki-demo-team](https://github.com/mesilov-llm-wiki/llm-wiki-demo-team).
Там сервер работает вместе с LiteLLM, прокси и агентом, а CI проверяет его
без них.

1. **Выпустите кандидата.** Когда все issue milestone влиты, владелец даёт
   команду, и на `main` ставят тег `vX.Y.Z-rc.1`. Выпуск получает пометку
   предварительного, тег образа `latest` не меняется.
2. **Установите его на стенд.** В клоне стенда обновите и образ, и комплект:

   ```sh
   V=X.Y.Z-rc.1
   git switch -c "mcp-$V"
   git -C vendor/mesilov-llm-wiki-mcp fetch --tags
   git -C vendor/mesilov-llm-wiki-mcp checkout "v$V"
   sed -i "s/^MCP_VERSION=.*/MCP_VERSION=$V/" wikis/hexlet/wiki.env
   git add vendor/mesilov-llm-wiki-mcp wikis/hexlet/wiki.env
   make up
   ```

   Не пропускайте `git add`: `make up` обновляет submodule и без него вернёт
   комплект на прежнюю версию. Если новой возможности нужны настройки,
   добавьте их в этой же ветке стенда.
3. **Проверьте новое.** Для каждой issue milestone, которая меняет поведение
   сервера, пройдите критерии приёмки на стенде, через LiteLLM и агента.
4. **Проверьте прежнее.**
   - `make check` проходит без `FAIL`;
   - `make ask` с ключом `reader` отвечает по вики со ссылками на страницы;
   - `make ask` с ключом `outsider` сообщает, что доступа к вики нет;
   - вопрос, на который в вики нет ответа, появляется в `make gaps`;
   - `make web` открывается и отвечает на вопрос.
5. **Запишите результат** в таблицу issue выпуска.

Нашли ошибку — исправьте её по обычному процессу и выпустите `rc.2`.
На новом кандидате повторите проверку исправленного и весь пункт 4. После
проверенного кандидата в `main` вливают только PR выпуска, иначе
проверенный код и выпущенный разойдутся:

```sh
git fetch --tags origin
git diff --stat vX.Y.Z-rc.N origin/main -- cmd internal Dockerfile go.mod go.sum
```

Перед финальным тегом эта команда не должна ничего вывести.

### Журнал изменений

Каждый PR с заметным для пользователя изменением добавляет запись
в раздел `[Unreleased]` файла [CHANGELOG.md](../CHANGELOG.md). Пишите,
что изменилось в поведении сервера, а не пересказ коммитов. Внутренние
правки тестов, CI и процесса в журнал не попадают.

Перед тегом `vX.Y.Z`:

1. Переименуйте `[Unreleased]` в `[X.Y.Z] - ГГГГ-ММ-ДД` и добавьте над ним
   пустой `[Unreleased]`.
2. Обновите ссылки внизу файла: `[Unreleased]` сравнивает `vX.Y.Z...HEAD`,
   `[X.Y.Z]` ведёт на страницу выпуска.
3. Поставьте `X.Y.Z` в примеры: образ в `docs/docker.md`, `--branch vX.Y.Z`
   в `docs/deploy.md` и `MCP_VERSION` в `deploy/wiki/compose.yml` и
   `deploy/wiki/.env.example`. `scripts/test_distribution.py` проверяет, что
   версии совпадают.
4. Влейте это изменение в `main` и ставьте тег на получившийся коммит.

Выпуск создаётся с автоматическими заметками GitHub. После публикации
замените их разделом журнала:

```sh
V=X.Y.Z
mkdir -p runs
awk -v v="$V" '/^## \[/ {p = index($0, "## [" v "]") == 1; next} /^\[[^]]+\]: / {p = 0} p' CHANGELOG.md > "runs/notes-$V.md"
gh release edit "v$V" --notes-file "runs/notes-$V.md"
```
