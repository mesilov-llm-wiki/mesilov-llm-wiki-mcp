# Tasks

## 1. Образ

- [x] 1.1 Добавить `USER 65532:65532` в финальную стадию `Dockerfile`; проверка: `python3 scripts/test_distribution.py`
- [x] 1.2 В `scripts/smoke_image.py` проверить `docker inspect --format '{{.Config.User}}'` = `65532:65532` и запуск без `--user` на вики с правами `o+r` (`/healthz`, `wiki_overview`, `wiki_read`); проверка: зелёный CI

## 2. Документация

- [x] 2.1 Обновить `docs/docker.md`: пользователь по умолчанию, права на вики и каталог журнала, когда нужен `--user`, пример с `--read-only --cap-drop ALL --security-opt no-new-privileges`
- [x] 2.2 Отметить несовместимое изменение в `CHANGELOG.md` в разделе `[Unreleased]`

## 3. Проверки

- [x] 3.1 Прогнать проверки из `AGENTS.md` и `git diff --check`
