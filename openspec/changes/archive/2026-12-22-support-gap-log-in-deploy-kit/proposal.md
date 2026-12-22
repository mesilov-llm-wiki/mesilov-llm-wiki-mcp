# Proposal

Issue: mesilov-llm-wiki/mesilov-llm-wiki-mcp#30

## Why

Владелец вики узнаёт из журнала `report_gap`, каких страниц не хватает,
но комплект `deploy/` его не поддерживает. Одной переменной не обойтись:
корневая файловая система контейнера только для чтения, а новый именованный
том принадлежит root, поэтому сервер с UID 65533 не может создать журнал.

## What Changes

- В образе появляется пустой каталог `/logs` с правом записи для
  пользователя образа (65532) и пользователя комплекта (65533). Новый
  именованный том, подключённый в `/logs`, наследует эти права.
- Новый подключаемый файл `deploy/compose.gaps.yml` включает `report_gap`
  и хранит журнал в томе `logs`. Том общий для журналов сервера, он
  понадобится и журналу аналитики (#33).
- `docs/deploy.md` описывает для владельца вики включение, чтение,
  хранение, очистку и разбор журнала.
- `scripts/smoke_image.py` и `scripts/smoke_deploy.py` проверяют права,
  запись и сохранность журнала.

Вне рамок: текст памятки `report_gap` (#29), журнал аналитики (#33),
ротация и обезличивание на стороне сервера.

## Capabilities

### New Capabilities

Нет.

### Modified Capabilities

- `server-distribution`: каталог журналов в образе и журнал пробелов
  в комплекте развёртывания.

## Impact

`Dockerfile`, `deploy/compose.gaps.yml`, `deploy/.env.example`,
`scripts/smoke_image.py`, `scripts/smoke_deploy.py`,
`scripts/test_distribution.py`, `docs/deploy.md`, `docs/docker.md`,
`docs/development.md`, `CHANGELOG.md`. Код сервера не меняется.

`compose.gaps.yml` требует образ новее 0.2.0. Без этого файла комплект
работает как раньше.
