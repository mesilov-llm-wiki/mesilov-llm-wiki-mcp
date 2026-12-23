# Spec Delta

## ADDED Requirements

### Requirement: Адреса страниц в комплекте развёртывания

Комплект SHALL принимать необязательную `WIKI_WEB_URL` — адрес просмотра
файлов репозитория без ветки. Базовый адрес сервера MUST собираться
из неё, ветки `WIKI_REF`, по которой git-sync забирает вики,
и `WIKI_SUBDIR`. Если `WIKI_REF` не задана, используется `HEAD`, то есть
ветка репозитория по умолчанию. Без `WIKI_WEB_URL` адреса страниц выключены.

#### Scenario: Ветка из настройки синхронизации

- **WHEN** заданы `WIKI_WEB_URL=https://github.com/team/wiki/blob`,
  `WIKI_REF=release/1` и `WIKI_SUBDIR=/docs`
- **THEN** сервер получает базовый адрес
  `https://github.com/team/wiki/blob/release/1/docs/`

#### Scenario: Ветка по умолчанию

- **WHEN** задана `WIKI_WEB_URL=https://github.com/team/wiki/blob`,
  а `WIKI_REF` и `WIKI_SUBDIR` не заданы
- **THEN** сервер получает базовый адрес
  `https://github.com/team/wiki/blob/HEAD/`

#### Scenario: Обновление без новой настройки

- **WHEN** оператор обновил комплект и не задал `WIKI_WEB_URL`
- **THEN** сервер запускается, строк `URL:` в его ответах нет
