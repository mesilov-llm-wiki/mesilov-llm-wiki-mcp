# Proposal

Issue: mesilov-llm-wiki/mesilov-llm-wiki-mcp#49

## Why

Чтобы поставить вики, администратор клонирует весь репозиторий сервера ради
каталогов `deploy/proxy` и `deploy/wiki`. В 0.3.0 комплект всё равно ставится
заново, поэтому удобно сразу дать его отдельным файлом выпуска.

## What Changes

- К каждому выпуску, включая предварительные, прикладывается
  `llm-wiki-deploy-vX.Y.Z.tar.gz` с `proxy/`, `wiki/` и `README.md`.
- Если версия в комплекте не совпадает с тегом, выпуск останавливается
  до публикации образа и файлов.
- CI собирает архив на каждом PR и проверяет состав, повторяемость
  и `docker compose config` распакованного комплекта.
- Установка и обновление в `docs/deploy.md` начинаются с архива, а не
  с `git clone`.

Вне рамок: отдельный репозиторий комплекта, подпись архива, скрипт установки,
архивы для уже вышедших версий.

## Capabilities

### New Capabilities

Нет.

### Modified Capabilities

- `server-distribution`: архив комплекта в составе выпуска.

## Impact

Новые `scripts/build-deploy-archive.sh` и `deploy/README.md`. Меняются
`release.yml`, `check.yml`, `scripts/test_distribution.py`, `docs/deploy.md`,
`docs/development.md`, `CHANGELOG.md`. Сервер, образ и файлы Compose
не меняются.
