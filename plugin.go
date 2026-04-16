//go:build wasip1

package main

import (
	"encoding/json"
	"fmt"

	pdk "github.com/extism/go-pdk"
)

//go:wasmimport mc_db query
func hostDBQuery(offset uint64) uint64

//go:wasmimport mc_db exec
func hostDBExec(offset uint64) uint64

//go:wasmimport mc_event emit
func hostEventEmit(offset uint64) uint64

//go:wasmimport mc_time now
func hostTimeNow(offset uint64) uint64

func callDBQuery(sql string, args []any) (dbQueryOutput, error) {
	input := dbQueryInput{SQL: sql, Args: args}
	inputBytes, err := json.Marshal(input)
	if err != nil {
		return dbQueryOutput{}, fmt.Errorf("marshal query input: %w", err)
	}
	mem := pdk.AllocateBytes(inputBytes)
	defer mem.Free()

	outOffset := hostDBQuery(mem.Offset())
	outMem := pdk.FindMemory(outOffset)
	outBytes := outMem.ReadBytes()

	var out dbQueryOutput
	if err := json.Unmarshal(outBytes, &out); err != nil {
		return dbQueryOutput{}, fmt.Errorf("unmarshal query output: %w", err)
	}
	return out, nil
}

func callDBExec(sql string, args []any) (dbExecOutput, error) {
	input := dbExecInput{SQL: sql, Args: args}
	inputBytes, err := json.Marshal(input)
	if err != nil {
		return dbExecOutput{}, fmt.Errorf("marshal exec input: %w", err)
	}
	mem := pdk.AllocateBytes(inputBytes)
	defer mem.Free()

	outOffset := hostDBExec(mem.Offset())
	outMem := pdk.FindMemory(outOffset)
	outBytes := outMem.ReadBytes()

	var out dbExecOutput
	if err := json.Unmarshal(outBytes, &out); err != nil {
		return dbExecOutput{}, fmt.Errorf("unmarshal exec output: %w", err)
	}
	return out, nil
}

func emitEvent(eventName string, payload any) {
	input := emitInput{EventName: eventName, Payload: payload}
	inputBytes, err := json.Marshal(input)
	if err != nil {
		return
	}
	mem := pdk.AllocateBytes(inputBytes)
	defer mem.Free()
	hostEventEmit(mem.Offset())
}

// WASM time.Now() is broken; ask the host instead.
func nowUTC() string {
	mem := pdk.AllocateBytes([]byte("{}"))
	defer mem.Free()
	outOffset := hostTimeNow(mem.Offset())
	outMem := pdk.FindMemory(outOffset)
	outBytes := outMem.ReadBytes()
	var result struct {
		Now string `json:"now"`
	}
	if err := json.Unmarshal(outBytes, &result); err != nil {
		return "1970-01-01T00:00:00Z"
	}
	return result.Now
}

// time package is unreliable in WASM; compute the diff via SQLite julianday.
func diffSeconds(from, to string) int64 {
	out, err := callDBQuery(
		"SELECT CAST((julianday(?1) - julianday(?2)) * 86400 AS INTEGER)",
		[]any{to, from},
	)
	if err != nil || len(out.Rows) == 0 || len(out.Rows[0]) == 0 {
		return 0
	}
	return toInt64(out.Rows[0][0])
}

func reloadSession(id int64) (Session, error) {
	out, err := callDBQuery(
		"SELECT "+allSessionCols+" FROM sessions WHERE id = ?1",
		[]any{id},
	)
	if err != nil {
		return Session{}, fmt.Errorf("db query error: %w", err)
	}
	if len(out.Rows) == 0 {
		return Session{}, fmt.Errorf("session not found")
	}
	return rowToSession(out.Columns, out.Rows[0])
}

func findActiveSession() (*Session, error) {
	out, err := callDBQuery(
		"SELECT "+allSessionCols+" FROM sessions WHERE ended_at IS NULL LIMIT 1",
		nil,
	)
	if err != nil {
		return nil, fmt.Errorf("db query error: %w", err)
	}
	if len(out.Rows) == 0 {
		return nil, nil
	}
	s, err := rowToSession(out.Columns, out.Rows[0])
	if err != nil {
		return nil, err
	}
	return &s, nil
}

func findActiveSessionForTask(taskID int64) (*Session, error) {
	out, err := callDBQuery(
		"SELECT "+allSessionCols+" FROM sessions WHERE ended_at IS NULL AND task_id = ?1 LIMIT 1",
		[]any{taskID},
	)
	if err != nil {
		return nil, fmt.Errorf("db query error: %w", err)
	}
	if len(out.Rows) == 0 {
		return nil, nil
	}
	s, err := rowToSession(out.Columns, out.Rows[0])
	if err != nil {
		return nil, err
	}
	return &s, nil
}

func findAllActiveSessions() ([]Session, error) {
	out, err := callDBQuery(
		"SELECT "+allSessionCols+" FROM sessions WHERE ended_at IS NULL ORDER BY started_at ASC",
		nil,
	)
	if err != nil {
		return nil, fmt.Errorf("db query error: %w", err)
	}
	var sessions []Session
	for _, row := range out.Rows {
		s, err := rowToSession(out.Columns, row)
		if err != nil {
			return nil, err
		}
		sessions = append(sessions, s)
	}
	return sessions, nil
}

//go:wasmexport start_session
func startSession() int32 {
	var params StartSessionParams
	if err := json.Unmarshal([]byte(pdk.InputString()), &params); err != nil {
		pdk.OutputString(fmt.Sprintf("invalid input: %s", err))
		return 1
	}

	if err := validateSessionType(params.SessionType); err != nil {
		pdk.OutputString(err.Error())
		return 1
	}

	// Check per-task: only one active session per task_id
	if params.TaskID > 0 {
		active, err := findActiveSessionForTask(params.TaskID)
		if err != nil {
			pdk.OutputString(err.Error())
			return 1
		}
		if active != nil {
			pdk.OutputString("a session is already active for this task")
			return 1
		}
	} else {
		// Non-task sessions (work/pause): only one global
		active, err := findActiveSession()
		if err != nil {
			pdk.OutputString(err.Error())
			return 1
		}
		if active != nil && active.TaskID == 0 {
			pdk.OutputString("a non-task session is already active")
			return 1
		}
	}

	now := nowUTC()
	var taskIDVal any
	if params.TaskID > 0 {
		taskIDVal = params.TaskID
	}
	var projectIDVal any
	if params.ProjectID != nil {
		projectIDVal = *params.ProjectID
	}

	execOut, err := callDBExec(
		"INSERT INTO sessions (started_at, ended_at, session_type, task_id, project_id, interrupted, paused_at, total_paused_sec, created_at, updated_at) VALUES (?1, NULL, ?2, ?3, ?4, 0, NULL, 0, ?5, ?6)",
		[]any{now, string(params.SessionType), taskIDVal, projectIDVal, now, now},
	)
	if err != nil {
		pdk.OutputString(fmt.Sprintf("db exec error: %s", err))
		return 1
	}

	s, err := reloadSession(execOut.LastInsertID)
	if err != nil {
		pdk.OutputString(err.Error())
		return 1
	}

	emitEvent("pomodoro.started", map[string]any{
		"session_id":   s.ID,
		"session_type": string(s.SessionType),
		"started_at":   s.StartedAt,
		"task_id":      s.TaskID,
	})

	resultBytes, _ := json.Marshal(StartSessionResult{Session: s})
	pdk.OutputString(string(resultBytes))
	return 0
}

//go:wasmexport stop_session
func stopSession() int32 {
	var params StopSessionParams
	if err := json.Unmarshal([]byte(pdk.InputString()), &params); err != nil {
		pdk.OutputString(fmt.Sprintf("invalid input: %s", err))
		return 1
	}

	var active *Session
	var err error
	if params.TaskID > 0 {
		active, err = findActiveSessionForTask(params.TaskID)
	} else {
		active, err = findActiveSession()
	}
	if err != nil {
		pdk.OutputString(err.Error())
		return 1
	}
	if active == nil {
		pdk.OutputString("no active session")
		return 1
	}

	now := nowUTC()
	interruptedInt := 0
	if params.Interrupted {
		interruptedInt = 1
	}

	// If paused, account for current pause duration.
	totalPaused := active.TotalPausedSec
	if active.PausedAt != "" {
		totalPaused += diffSeconds(active.PausedAt, now)
	}

	_, err = callDBExec(
		"UPDATE sessions SET ended_at=?1, interrupted=?2, paused_at=NULL, total_paused_sec=?3, updated_at=?4 WHERE id=?5",
		[]any{now, interruptedInt, totalPaused, now, active.ID},
	)
	if err != nil {
		pdk.OutputString(fmt.Sprintf("db exec error: %s", err))
		return 1
	}

	updated, err := reloadSession(active.ID)
	if err != nil {
		pdk.OutputString(err.Error())
		return 1
	}

	eventName := "pomodoro.completed"
	if params.Interrupted {
		eventName = "pomodoro.interrupted"
	}
	emitEvent(eventName, map[string]any{
		"session_id":   updated.ID,
		"session_type": string(updated.SessionType),
		"started_at":   updated.StartedAt,
		"ended_at":     now,
		"task_id":      updated.TaskID,
	})

	resultBytes, _ := json.Marshal(StopSessionResult{Session: updated})
	pdk.OutputString(string(resultBytes))
	return 0
}

//go:wasmexport pause_session
func pauseSession() int32 {
	var params PauseResumeParams
	_ = json.Unmarshal([]byte(pdk.InputString()), &params)

	var active *Session
	var err error
	if params.TaskID > 0 {
		active, err = findActiveSessionForTask(params.TaskID)
	} else {
		active, err = findActiveSession()
	}
	if err != nil {
		pdk.OutputString(err.Error())
		return 1
	}
	if active == nil {
		pdk.OutputString("no active session")
		return 1
	}
	if active.PausedAt != "" {
		pdk.OutputString("session is already paused")
		return 1
	}

	now := nowUTC()
	_, err = callDBExec(
		"UPDATE sessions SET paused_at=?1, updated_at=?2 WHERE id=?3",
		[]any{now, now, active.ID},
	)
	if err != nil {
		pdk.OutputString(fmt.Sprintf("db exec error: %s", err))
		return 1
	}

	updated, err := reloadSession(active.ID)
	if err != nil {
		pdk.OutputString(err.Error())
		return 1
	}

	resultBytes, _ := json.Marshal(PauseResumeResult{Session: updated})
	pdk.OutputString(string(resultBytes))
	return 0
}

//go:wasmexport resume_session
func resumeSession() int32 {
	var params PauseResumeParams
	_ = json.Unmarshal([]byte(pdk.InputString()), &params)

	var active *Session
	var err error
	if params.TaskID > 0 {
		active, err = findActiveSessionForTask(params.TaskID)
	} else {
		active, err = findActiveSession()
	}
	if err != nil {
		pdk.OutputString(err.Error())
		return 1
	}
	if active == nil {
		pdk.OutputString("no active session")
		return 1
	}
	if active.PausedAt == "" {
		pdk.OutputString("session is not paused")
		return 1
	}

	now := nowUTC()
	pausedDuration := diffSeconds(active.PausedAt, now)
	newTotalPaused := active.TotalPausedSec + pausedDuration

	_, err = callDBExec(
		"UPDATE sessions SET paused_at=NULL, total_paused_sec=?1, updated_at=?2 WHERE id=?3",
		[]any{newTotalPaused, now, active.ID},
	)
	if err != nil {
		pdk.OutputString(fmt.Sprintf("db exec error: %s", err))
		return 1
	}

	updated, err := reloadSession(active.ID)
	if err != nil {
		pdk.OutputString(err.Error())
		return 1
	}

	resultBytes, _ := json.Marshal(PauseResumeResult{Session: updated})
	pdk.OutputString(string(resultBytes))
	return 0
}

//go:wasmexport get_current
func getCurrent() int32 {
	active, err := findActiveSession()
	if err != nil {
		pdk.OutputString(err.Error())
		return 1
	}
	if active == nil {
		resultBytes, _ := json.Marshal(GetCurrentResult{Active: false})
		pdk.OutputString(string(resultBytes))
		return 0
	}

	resultBytes, _ := json.Marshal(GetCurrentResult{Active: true, Session: *active})
	pdk.OutputString(string(resultBytes))
	return 0
}

//go:wasmexport list_sessions
func listSessions() int32 {
	var params ListSessionsParams
	if err := json.Unmarshal([]byte(pdk.InputString()), &params); err != nil {
		pdk.OutputString(fmt.Sprintf("invalid input: %s", err))
		return 1
	}

	sql, args := buildListSessionsQuery(params)
	out, err := callDBQuery(sql, args)
	if err != nil {
		pdk.OutputString(fmt.Sprintf("db query error: %s", err))
		return 1
	}

	sessions := make([]Session, 0, len(out.Rows))
	for _, row := range out.Rows {
		s, rowErr := rowToSession(out.Columns, row)
		if rowErr != nil {
			pdk.OutputString(fmt.Sprintf("row scan error: %s", rowErr))
			return 1
		}
		sessions = append(sessions, s)
	}

	result := ListSessionsResult{Sessions: sessions, Total: len(sessions)}
	resultBytes, _ := json.Marshal(result)
	pdk.OutputString(string(resultBytes))
	return 0
}

//go:wasmexport get_stats
func getStats() int32 {
	var params GetStatsParams
	if err := json.Unmarshal([]byte(pdk.InputString()), &params); err != nil {
		pdk.OutputString(fmt.Sprintf("invalid input: %s", err))
		return 1
	}

	if params.Date == "" {
		params.Date = todayDate(nowUTC())
	}

	activeOut, err := callDBQuery(
		"SELECT COUNT(*) FROM sessions WHERE ended_at IS NULL AND started_at LIKE ?1 || '%'",
		[]any{params.Date},
	)
	if err != nil {
		pdk.OutputString(fmt.Sprintf("db query error: %s", err))
		return 1
	}
	activeCount := int64(0)
	if len(activeOut.Rows) > 0 && len(activeOut.Rows[0]) > 0 {
		activeCount = toInt64(activeOut.Rows[0][0])
	}

	statsSql, statsArgs := buildStatsQuery(params.Date)
	statsOut, err := callDBQuery(statsSql, statsArgs)
	if err != nil {
		pdk.OutputString(fmt.Sprintf("db query error: %s", err))
		return 1
	}
	if len(statsOut.Rows) == 0 {
		resultBytes, _ := json.Marshal(GetStatsResult{Stats: SessionStats{Date: params.Date, ActiveSession: activeCount > 0}})
		pdk.OutputString(string(resultBytes))
		return 0
	}

	stats, err := rowToStats(statsOut.Columns, statsOut.Rows[0], params.Date, activeCount > 0)
	if err != nil {
		pdk.OutputString(fmt.Sprintf("row scan error: %s", err))
		return 1
	}

	resultBytes, _ := json.Marshal(GetStatsResult{Stats: stats})
	pdk.OutputString(string(resultBytes))
	return 0
}

//go:wasmexport get_pomodoro_status
func getPomodoroStatus() int32 {
	now := nowUTC()
	date := todayDate(now)

	countOut, err := callDBQuery(
		"SELECT COUNT(*) FROM sessions WHERE session_type IN ('work','task') AND interrupted=0 AND ended_at IS NOT NULL AND started_at LIKE ?1 || '%'",
		[]any{date},
	)
	if err != nil {
		pdk.OutputString(fmt.Sprintf("db query error: %s", err))
		return 1
	}
	workCount := int64(0)
	if len(countOut.Rows) > 0 && len(countOut.Rows[0]) > 0 {
		workCount = toInt64(countOut.Rows[0][0])
	}

	active, err := findActiveSession()
	if err != nil {
		pdk.OutputString(err.Error())
		return 1
	}

	widget := WidgetStatusResult{
		Date:      date,
		WorkCount: int(workCount),
		Status:    "idle",
	}
	if active != nil {
		if active.PausedAt != "" {
			widget.Status = "paused"
		} else {
			widget.Status = "running"
		}
		widget.Type = string(active.SessionType)
		widget.StartedAt = active.StartedAt
	}
	resultBytes, _ := json.Marshal(widget)
	pdk.OutputString(string(resultBytes))
	return 0
}

//go:wasmexport get_sessions_page
func getSessionsPage() int32 {
	var input struct {
		ProjectID *int64 `json:"project_id,omitempty"`
	}
	_ = json.Unmarshal([]byte(pdk.InputString()), &input)

	allActive, err := findAllActiveSessions()
	if err != nil {
		pdk.OutputString(err.Error())
		return 1
	}

	var activeInfo *ActiveInfo
	var activeTimers []ActiveInfo
	for _, a := range allActive {
		// Filter by project_id if provided
		if input.ProjectID != nil {
			pid := int64(0)
			if a.ProjectID != nil {
				pid = *a.ProjectID
			}
			if pid != *input.ProjectID {
				continue
			}
		}
		info := ActiveInfo{
			ID:             a.ID,
			SessionType:    string(a.SessionType),
			StartedAt:      a.StartedAt,
			TaskID:         a.TaskID,
			Paused:         a.PausedAt != "",
			PausedAt:       a.PausedAt,
			TotalPausedSec: a.TotalPausedSec,
		}
		activeTimers = append(activeTimers, info)
		if activeInfo == nil {
			activeInfo = &info
		}
	}

	historySQL := "SELECT " + allSessionCols + " FROM sessions WHERE ended_at IS NOT NULL"
	var historyArgs []any
	if input.ProjectID != nil {
		historySQL += " AND project_id = ?1"
		historyArgs = append(historyArgs, *input.ProjectID)
	}
	historySQL += " ORDER BY started_at DESC LIMIT 50"
	historyOut, err := callDBQuery(historySQL, historyArgs)
	if err != nil {
		pdk.OutputString(fmt.Sprintf("db query error: %s", err))
		return 1
	}

	sessions := make([]Session, 0, len(historyOut.Rows))
	for _, row := range historyOut.Rows {
		s, rowErr := rowToSession(historyOut.Columns, row)
		if rowErr != nil {
			pdk.OutputString(fmt.Sprintf("row scan error: %s", rowErr))
			return 1
		}
		sessions = append(sessions, s)
	}

	// Compute daily totals.
	date := todayDate(nowUTC())
	totalsOut, err := callDBQuery(
		"SELECT session_type, SUM(MAX(0, CAST((julianday(ended_at) - julianday(started_at)) * 86400 AS INTEGER) - COALESCE(total_paused_sec, 0))) as net_sec, COUNT(*) as cnt FROM sessions WHERE ended_at IS NOT NULL AND interrupted=0 AND started_at LIKE ?1 || '%' GROUP BY session_type",
		[]any{date},
	)
	var totals DailyTotals
	if err == nil {
		for _, row := range totalsOut.Rows {
			if len(row) < 3 {
				continue
			}
			st := fmt.Sprintf("%v", row[0])
			sec := toInt64(row[1])
			cnt := toInt64(row[2])
			if sec < 0 {
				sec = 0
			}
			switch st {
			case "work":
				totals.WorkSec = sec
			case "task":
				totals.TaskSec = sec
			case "pause":
				totals.PauseSec = sec
			}
			totals.Count += int(cnt)
		}
	}

	result := PageDataResult{Active: activeInfo, ActiveTimers: activeTimers, Sessions: sessions, Totals: &totals}
	resultBytes, _ := json.Marshal(result)
	pdk.OutputString(string(resultBytes))
	return 0
}

//go:wasmexport get_task_pomodoro_badges
func getTaskPomodoroBadges() int32 {
	result := map[string]any{}

	// Per-task total tracked time (completed work/task sessions).
	statsOut, err := callDBQuery(
		"SELECT task_id, COUNT(*) as cnt, SUM(MAX(0, CAST((julianday(ended_at) - julianday(started_at)) * 86400 AS INTEGER) - COALESCE(total_paused_sec, 0))) as net_sec FROM sessions WHERE task_id IS NOT NULL AND task_id > 0 AND ended_at IS NOT NULL AND session_type IN (?1, ?2) GROUP BY task_id",
		[]any{"work", "task"},
	)
	if err != nil {
		pdk.OutputString(fmt.Sprintf("db query error: %s", err))
		return 1
	}

	items := map[string]map[string]string{}
	for _, row := range statsOut.Rows {
		if len(row) < 3 {
			continue
		}
		taskID := toInt64(row[0])
		netSec := toInt64(row[2])
		if taskID == 0 || netSec < 0 {
			continue
		}
		text := formatDuration(netSec)
		items[fmt.Sprintf("%d", taskID)] = map[string]string{
			"text":          text,
			"variant":       "work",
			"completed_sec": fmt.Sprintf("%d", netSec),
		}
	}
	if len(items) > 0 {
		result["items"] = items
	}

	// Active session badges for all tasks with running timers.
	activeSessions, err := findAllActiveSessions()
	if err != nil {
		pdk.OutputString(fmt.Sprintf("db query error: %s", err))
		return 1
	}
	for _, active := range activeSessions {
		if active.TaskID == 0 {
			continue
		}
		key := fmt.Sprintf("%d", active.TaskID)
		if items == nil {
			items = map[string]map[string]string{}
		}
		existing := items[key]
		prefix := "⏱ "
		if active.PausedAt != "" {
			prefix = "⏸ "
		}
		if existing != nil {
			existing["text"] = prefix + existing["text"]
			existing["variant"] = string(active.SessionType)
			existing["started_at"] = active.StartedAt
			existing["total_paused_sec"] = fmt.Sprintf("%d", active.TotalPausedSec)
			if active.PausedAt != "" {
				existing["paused_at"] = active.PausedAt
			}
		} else {
			badge := map[string]string{
				"text":             prefix + "active",
				"variant":          string(active.SessionType),
				"started_at":       active.StartedAt,
				"total_paused_sec": fmt.Sprintf("%d", active.TotalPausedSec),
			}
			if active.PausedAt != "" {
				badge["paused_at"] = active.PausedAt
			}
			items[key] = badge
		}
	}
	if len(items) > 0 {
		result["items"] = items
	}

	resultBytes, _ := json.Marshal(result)
	pdk.OutputString(string(resultBytes))
	return 0
}

//go:wasmexport get_task_pomodoro_actions
func getTaskPomodoroActions() int32 {
	activeSessions, err := findAllActiveSessions()
	if err != nil {
		pdk.OutputString(fmt.Sprintf("db query error: %s", err))
		return 1
	}

	result := map[string]any{}
	// Build set of task IDs with active timers
	activeTaskIDs := map[int64]bool{}
	for _, s := range activeSessions {
		if s.TaskID > 0 {
			activeTaskIDs[s.TaskID] = true
		}
	}

	if len(activeTaskIDs) > 0 {
		items := map[string]any{}
		for taskID := range activeTaskIDs {
			items[fmt.Sprintf("%d", taskID)] = map[string]string{
				"action": "stop_timer",
				"label":  "■ Stop",
				"icon":   "stop",
			}
		}
		result["items"] = items
	}
	// All tasks without active timer get Start button
	result["all"] = map[string]string{
		"action": "start_timer",
		"label":  "▶ Timer",
		"icon":   "play",
	}

	resultBytes, _ := json.Marshal(result)
	pdk.OutputString(string(resultBytes))
	return 0
}

//go:wasmexport on_project_deleted
func onProjectDeleted() int32 {
	var payload struct {
		ProjectID int64 `json:"project_id"`
	}
	if err := json.Unmarshal([]byte(pdk.InputString()), &payload); err != nil {
		pdk.OutputString(fmt.Sprintf("invalid input: %s", err))
		return 1
	}

	now := nowUTC()
	_, err := callDBExec(
		"UPDATE sessions SET project_id = NULL, updated_at = ?1 WHERE project_id = ?2",
		[]any{now, payload.ProjectID},
	)
	if err != nil {
		pdk.OutputString(fmt.Sprintf("db exec error: %s", err))
		return 1
	}

	pdk.OutputString("{}")
	return 0
}

func main() {}
