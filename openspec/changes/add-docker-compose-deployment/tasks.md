# Tasks

## 1. Уточнить git-sync v4 и форму комплекта

- [ ] 1.1 Выбрать и закрепить актуальный тег git-sync v4. Вручную подтвердить имена переменных `GITSYNC_*` (репозиторий, ветка, период, ссылка, ssh-ключ, known_hosts, токен), относительность ссылки, расположение worktree и `--stale-worktree-timeout`; расхождения записать в `design.md`
- [ ] 1.2 Проверить старт MCP до первой синхронизации и выбрать `restart` или `depends_on` с проверкой здоровья; записать в `design.md`
- [ ] 1.3 Выбрать, как запускать комплект для публичного репозитория без секретов (отдельный файл, заглушки или профиль); записать в `design.md`

## 2. Комплект `deploy/`

- [ ] 2.1 Добавить `deploy/compose.yml` по `design.md`; проверка: `docker compose -f deploy/compose.yml --env-file deploy/.env.example config` проходит при заданном `WIKI_REPO`
- [ ] 2.2 Добавить `deploy/.env.example` с комментариями к каждой переменной и правило `.gitignore` для `deploy/.env` и `deploy/secrets/`; проверка: `git status` не показывает созданные локально `.env` и ключ
- [ ] 2.3 Добавить в `scripts/test_distribution.py` офлайн-проверки: образы закреплены тегами, у `mcp` том `:ro` и `read_only`, у `mcp` нет секретов и `GITSYNC_*`, публикация по умолчанию на `127.0.0.1`; проверка: `python3 scripts/test_distribution.py`

## 3. Смоук-тест

- [ ] 3.1 Написать `scripts/smoke_deploy.py` по разделу «Проверка в CI» в `design.md`; проверка: локально `python3 scripts/smoke_deploy.py llm-wiki-mcp:check` проходит, а с намеренно сломанным комплектом (ссылка смонтирована напрямую) падает
- [ ] 3.2 Добавить шаг в `.github/workflows/check.yml` после `smoke_image.py`; проверка: зелёный CI в PR

## 4. Документация

- [ ] 4.1 Написать `docs/deploy.md` по разделу `design.md`: шаги JTBD от хоста до подключения LiteLLM, сеть и предупреждение об отсутствии аутентификации, обновление вики и версии сервера, диагностика
- [ ] 4.2 Добавить ссылку на `docs/deploy.md` в README; в `docs/docker.md` описать, почему нельзя монтировать саму символическую ссылку; в `docs/operations.md` заменить общий совет о переключении ссылки отсылкой для Docker; в `docs/development.md` описать локальный запуск `smoke_deploy.py`
- [ ] 4.3 Пройти сценарий из `docs/deploy.md` вручную на чистом каталоге с публичной вики (например, `hexlet-smm-bible-llm-wiki-example`) и подключиться с другого адреса; записать результат в PR
- [ ] 4.4 Прогнать проверки из `AGENTS.md` и `git diff --check`
