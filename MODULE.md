# pomodoro-plugin

Timers for humans, MCP for agents. Work, task, and pause sessions with
pause-resume, per-task stats, and live badges on kanban cards.

A general-purpose time tracker for Plekt. Seven MCP tools so any compatible
AI client can start, stop, pause, resume, and report alongside you. Renders
live timer badges and Start/Stop buttons directly inside tasks-plugin's
kanban via extension points.

## Overview

- **Version:** 1.0.0
- **License:** MIT
- **Optional dependencies:** `projects-plugin`, `tasks-plugin`
- **Frontend:** `plugin.js`, `plugin.css` (page-scoped)

## Schema

Single table `sessions`:

| Column                                  | Notes                                                          |
|-----------------------------------------|----------------------------------------------------------------|
| `id`                                    | INTEGER PK                                                     |
| `started_at` / `ended_at` / `paused_at` | TEXT RFC3339 UTC                                               |
| `session_type`                          | `work` (generic), `task` (requires `task_id`), `pause`         |
| `task_id`                               | Optional link to tasks-plugin                                  |
| `project_id`                            | Optional link to projects-plugin, cleared on `project.deleted` |
| `interrupted`                           | 0/1                                                            |
| `total_paused_sec`                      | Accumulated pause time, subtracted from duration               |
| `created_at` / `updated_at`             |                                                                |

Only one active (non-terminated) session at a time. Pause/resume supported.

## MCP Tools (7)

| Tool             | Purpose                                                                           |
|------------------|-----------------------------------------------------------------------------------|
| `start_session`  | Start. Requires `session_type`. Fails if another is active                        |
| `stop_session`   | Stop active session. Optional `task_id` to target a specific task timer           |
| `pause_session`  | Pause active session                                                              |
| `resume_session` | Resume a paused session                                                           |
| `get_current`    | Fetch currently active session, if any                                            |
| `list_sessions`  | Filters: `date`, `session_type`, `project_id`, `task_id`, `limit`                 |
| `get_stats`      | Aggregated totals for a date (default today): `work_sec`, `task_sec`, `pause_sec` |

The MCP tool descriptions explicitly instruct agents to call `start_session`
before working on a task and `stop_session` after, so time tracking stays
accurate when agents drive the loop.

## Events

**Emits:** `pomodoro.started`, `pomodoro.completed`, `pomodoro.interrupted`.

**Subscribes:** `task.completed` (passive), `project.deleted` (clears
`project_id` on affected sessions).

## Extension points (into tasks-plugin)

The plugin registers two extensions into tasks-plugin's kanban:

- `task-card-badge` -> `get_task_pomodoro_badges`: live timer badge on task cards
- `task-card-actions` -> `get_task_pomodoro_actions`: Start/Stop Timer buttons

These are additional WASM exports (`get_task_pomodoro_badges`,
`get_task_pomodoro_actions`), not MCP tools. They are called by the core
extension renderer.

## Build

```bash
GOOS=wasip1 GOARCH=wasm go build -buildmode=c-shared -o plugin.wasm .
```

Requires the Extism Go PDK (`github.com/extism/go-pdk`).
