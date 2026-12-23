# Spec Delta

## ADDED Requirements

### Requirement: Адрес файла при чтении

Если задан базовый адрес из `server-runtime`, блок чтения каждого файла
SHALL содержать сразу после первой строки отдельную строку `URL:` с полным
адресом. Это относится и к пакетному чтению, и к неотдаваемым файлам. Для
каталога адрес MUST NOT выводиться. Строка адреса MUST NOT уменьшать предел
текста файла, менять оценку `okf_scan` или блок `okf-scan`.

#### Scenario: Одна страница

- **WHEN** базовый адрес — `https://github.com/team/wiki/blob/main/`
  и клиент читает `knowledge/api/limits.md`
- **THEN** после шапки идёт строка
  `URL: https://github.com/team/wiki/blob/main/knowledge/api/limits.md`

#### Scenario: Пакет страниц

- **WHEN** клиент читает две страницы через `paths`
- **THEN** блок каждой страницы содержит её собственный адрес,
  и те же строки есть в `structuredContent.content`

#### Scenario: Документ

- **WHEN** клиент читает `raw/2026-11-11-api-limits/original.pdf`
- **THEN** ответ содержит адрес файла и не содержит его содержимого

#### Scenario: Каталог

- **WHEN** клиент читает `knowledge`
- **THEN** в ответе нет строки `URL:`
