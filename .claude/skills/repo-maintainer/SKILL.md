---
name: repo-maintainer
description: Обязательный процесс разработки mesilov-llm-wiki-mcp. Use for any work in this repository — a change request, a bug, a feature, planning a milestone, an OpenSpec change, implementing an issue, a pull request, a review or a release. Covers GitHub issues, SemVer milestones, OpenSpec with issue traceability, and one git worktree per issue (bin/worktree-start, bin/worktree-finish).
---

# Мейнтейнер mesilov-llm-wiki-mcp

Веди каждое изменение по одной цепочке:
issue → milestone → worktree → комментарий в issue и draft PR → OpenSpec change →
готовый PR → merge → удаление worktree.

Скилл не разрешает внешние действия сам по себе. Создание issue и PR, push,
merge, тег и изменение настроек GitHub выполняй только в рамках поручения
пользователя. Поручение взять issue в работу разрешает отметить её начало:
комментарий в issue, push ветки `issue/<N>` и draft PR (раздел 5). Merge оно
не разрешает. Готовый PR ещё не merge, а merge ещё не релиз.

Репозиторий: `mesilov-llm-wiki/mesilov-llm-wiki-mcp`, основная ветка `main`.

## 1. Запросы на изменения — GitHub issues

Любое изменение начинается с issue. Если пользователь просит изменение,
а issue нет, сначала оформи её и получи номер. Без номера не создавай
worktree, OpenSpec change и PR.

- Одна issue — одна логическая единица работы. Большой запрос разбей
  на несколько issue.
- Текст issue: проблема, предложение, критерии приёмки. Пиши по-русски.
- Метка по типу: `enhancement` — продуктовая фича, `bug` — дефект,
  `documentation` — документация и процесс.
- Перед созданием проверь дубликаты: `gh issue list --search "<слова>"`.
- Issue без milestone — входящий запрос, а не запланированная работа.

## 2. Milestones по SemVer

Milestone — это объём будущего релиза. Название совпадает с тегом:
`vMAJOR.MINOR.PATCH`, например `v0.2.0`.

- Продуктовые фичи собирай в логические milestones следующей minor-версии.
  В одном milestone — фичи, которые вместе дают пользователю законченный
  результат.
- Исправления дефектов без новых возможностей идут в patch-milestone
  (`v0.2.1`).
- Несовместимое изменение контракта MCP-инструментов, флагов CLI или
  образа поднимает major. До `v1.0.0` оно поднимает minor и явно
  отмечается в issue.
- Документация и процесс milestone не требуют, если не входят в релиз.

Назначить: `gh issue edit <N> --milestone v0.2.0`.
Список: `gh api repos/{owner}/{repo}/milestones -q '.[].title'`.

Релиз ведут по issue из шаблона `.github/ISSUE_TEMPLATE/release.md`
в том же milestone. Его выпускают, когда остальные issue milestone закрыты,
а кандидат `vX.Y.Z-rc.N` проверен на стенде
[llm-wiki-demo-team](https://github.com/mesilov-llm-wiki/llm-wiki-demo-team):
новые возможности работают, прежние не сломаны. Порядок —
в `docs/development.md`, «Кандидат на стенде».
PR выпуска ссылается на свою issue через `Refs #<N>`, а не `Closes #<N>`:
её закрывают после публикации и проверки. Тег `vX.Y.Z` на `main`
запускает `.github/workflows/release.yml`: бинарники и образ
`ghcr.io/mesilov-llm-wiki/mcp`. Любой тег, в том числе
кандидата, ставь только по прямой команде пользователя. После релиза закрой milestone.

## 3. Изменения кода — через OpenSpec с трассировкой на issue

Изменения в `cmd/`, `internal/`, `Dockerfile`, `go.mod`, в скриптах сборки
и релиза, в CI и в поведении образа проходят через OpenSpec change:

1. `/opsx:propose` (скилл `openspec-propose`) — proposal, specs, design,
   tasks. Только планирование. Покажи артефакты пользователю и дождись
   согласия.
2. `/opsx:apply` (`openspec-apply-change`) — реализация по `tasks.md`.
3. `/opsx:archive` (`openspec-archive-change`) — в той же ветке, когда
   задачи выполнены и проверки прошли. Так `openspec/specs/` в `main`
   совпадает с кодом.

Трассировка обязательна. Сразу под заголовком `proposal.md` укажи строку

```markdown
Issue: mesilov-llm-wiki/mesilov-llm-wiki-mcp#<N>
```

Если change закрывает несколько issue, перечисли их через запятую. Это же
правило записано в `openspec/config.yaml`. Имя change — kebab-case
с глаголом: `run-image-as-nonroot`.

Без OpenSpec, но с issue, идут изменения, которые не меняют поведение
продукта: README, CHANGELOG, `AGENTS.md`, скиллы в `.claude/skills/`,
инструменты процесса в `bin/`, тесты без изменения поведения.

## 4. Работа в worktree

Каждая issue — свой worktree `.worktree/issue-<N>` и ветка `issue/<N>`.
Основная копия репозитория общая для параллельных сессий. Не переключай
в ней ветки, не коммить и не правь там файлы.

| Действие | Команда |
| --- | --- |
| Начать или продолжить issue | `bin/worktree-start <N>` |
| Удалить worktree после merge | `bin/worktree-finish <N>` (из основной копии) |
| Посмотреть worktree | `git worktree list` |

`worktree-start` проверяет, что issue открыта, создаёт ветку от свежего
`origin/main` или продолжает существующую `issue/<N>` и печатает путь
последней строкой. Повторный вызов безопасен.

`worktree-finish` удаляет worktree и локальную ветку, только если worktree
чистый и ветка влита в `origin/main` (merge, squash или rebase). Иначе он
ничего не удаляет. Отказ не обходи через `git worktree remove --force` или
`git branch -D`: сообщи пользователю причину. Игнорируемые файлы worktree,
например `runs/`, удаляются вместе с ним.

Встроенные worktree агентов (`claude --worktree`, `EnterWorktree`,
`.claude/worktrees/`) не используй.

## 5. Начало работы видно на GitHub

Другие сессии и люди узнают, что issue занята, из комментария и draft PR.
Сделай оба шага сразу после `bin/worktree-start <N>`, до плана и кода.
Команды запускай внутри `.worktree/issue-<N>`.

Сначала проверь, не отмечена ли работа раньше:

```sh
gh issue view <N> --comments
gh pr list --head issue/<N> --state open
```

Если комментарий или PR уже есть, второй не создавай. Если они появились
не в твоей сессии, сначала выясни у пользователя, не идёт ли работа
параллельно.

1. Комментарий в issue. Путь к worktree указывай от корня репозитория,
   без домашнего каталога:

   ```sh
   gh issue comment <N> --body 'В работе. Worktree: `.worktree/issue-<N>`, ветка: `issue/<N>`.'
   ```

2. Draft PR. GitHub не открывает PR без коммитов, поэтому в новой ветке
   начни с пустого:

   ```sh
   git commit --allow-empty -m "Start #<N>: <что будет сделано>"
   git push -u origin issue/<N>
   gh pr create --draft --base main --head issue/<N> --title "<результат>" --body "<текст>"
   ```

   В теле — что планируется и `Closes #<N>`. Milestone PR совпадает
   с milestone issue: `--milestone <vX.Y.Z>`.

Если работу прекратили, не закончив, напиши об этом в issue и закрой
draft PR.

## 6. Полный цикл issue

1. Issue есть и, если это продуктовая работа, стоит в milestone.
2. `bin/worktree-start <N>`, дальше все команды внутри `.worktree/issue-<N>`.
3. Комментарий в issue и draft PR (раздел 5).
4. OpenSpec change с `Issue: ...#<N>`, если меняется код (раздел 3).
5. Реализация и проверки из `AGENTS.md`, плюс `git diff --check`.
6. Коммиты с понятным сообщением о результате. Только свой scope.
   Отправляй их в ветку по ходу работы: `git push`.
7. Когда всё готово, обнови тело PR (что изменилось, как проверено,
   `Closes #<N>`) и сними черновик: `gh pr ready <PR>`.
8. Дождись зелёного CI: `gh pr checks <PR> --watch`. Красный CI исправляй
   в той же ветке.
9. Merge — только по поручению пользователя.
10. После merge: `cd <основная копия> && bin/worktree-finish <N>`.
    Проверь, что issue закрылась.
