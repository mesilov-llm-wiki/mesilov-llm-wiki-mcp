# Установка без Docker

Основной способ запуска — [Docker-образ](docker.md). Здесь описаны
готовые бинарники и сборка из исходников.

## Готовые бинарники

В [GitHub Releases](https://github.com/mesilov-llm-wiki/mesilov-llm-wiki-mcp/releases)
выберите файл под свою платформу.

| ОС | amd64 | arm64 |
|---|---|---|
| Linux | `llm-wiki-mcp-linux-amd64` | `llm-wiki-mcp-linux-arm64` |
| macOS | `llm-wiki-mcp-darwin-amd64` | `llm-wiki-mcp-darwin-arm64` |
| Windows | `llm-wiki-mcp-windows-amd64.exe` | — |

```sh
chmod +x ./llm-wiki-mcp-linux-amd64
./llm-wiki-mcp-linux-amd64 --wiki /srv/team
```

Версию скачанного файла покажет `./llm-wiki-mcp-linux-amd64 --version`.
В выпусках 0.2.0 и старше такого флага нет.

Для Windows используйте `.\llm-wiki-mcp-windows-amd64.exe --wiki C:\wiki`.

## Сборка из исходников

Нужен Go 1.27.5. Для автономной проверки подойдёт вики `testdata/wiki`.

```sh
go build -o ./llm-wiki-mcp ./cmd/llm-wiki-mcp
./llm-wiki-mcp --wiki testdata/wiki
```

Все пять бинарников собираются в `dist/` командой
`bash scripts/build-binaries.sh`. Сборка статическая, `CGO_ENABLED=0`.

## Подключение клиента

Из другого терминала проверьте `curl -i http://127.0.0.1:8080/healthz`
и подключите Streamable HTTP клиент к `http://127.0.0.1:8080/mcp`.
Каждый POST самодостаточен.

Для stdio передайте клиенту абсолютные пути к программе и вики:

```json
{"mcpServers":{"team":{"command":"/srv/llm-wiki-mcp","args":["--transport","stdio","--wiki","/srv/team"]}}}
```

Проверка через установленный MCP Inspector CLI:

```sh
mcp-inspector --cli --method tools/list -- ./llm-wiki-mcp --transport stdio --wiki testdata/wiki
mcp-inspector --cli --method tools/list --transport http http://127.0.0.1:8080/mcp
```
