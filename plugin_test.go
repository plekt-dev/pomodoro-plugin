//go:build !wasip1

package main

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

type hostCallFunc func(namespace, name string, input []byte) ([]byte, error)

func doCallDBQuery(hc hostCallFunc, sql string, args []any) (dbQueryOutput, error) {
	input := dbQueryInput{SQL: sql, Args: args}
	inputBytes, _ := json.Marshal(input)
	outputBytes, err := hc("mc_db", "query", inputBytes)
	if err != nil {
		return dbQueryOutput{}, fmt.Errorf("mc_db query: %w", err)
	}
	var out dbQueryOutput
	if err := json.Unmarshal(outputBytes, &out); err != nil {
		return dbQueryOutput{}, fmt.Errorf("unmarshal query output: %w", err)
	}
	return out, nil
}

func doCallDBExec(hc hostCallFunc, sql string, args []any) (dbExecOutput, error) {
	input := dbExecInput{SQL: sql, Args: args}
	inputBytes, _ := json.Marshal(input)
	outputBytes, err := hc("mc_db", "exec", inputBytes)
	if err != nil {
		return dbExecOutput{}, fmt.Errorf("mc_db exec: %w", err)
	}
	var out dbExecOutput
	if err := json.Unmarshal(outputBytes, &out); err != nil {
		return dbExecOutput{}, fmt.Errorf("unmarshal exec output: %w", err)
	}
	return out, nil
}

func doEmitEvent(hc hostCallFunc, eventName string, payload any) {
	input := emitInput{EventName: eventName, Payload: payload}
	inputBytes, _ := json.Marshal(input)
	_, _ = hc("mc_event", "emit", inputBytes)
}

func doStartSession(hc hostCallFunc, params StartSessionParams, now string) (StartSessionResult, error) {
	if err := validateSessionType(params.SessionType); err != nil {
		return StartSessionResult{}, err
	}

	// Per-task check: only one active session per task_id
	if params.TaskID > 0 {
		activeOut, err := doCallDBQuery(hc, "SELECT "+allSessionCols+" FROM sessions WHERE ended_at IS NULL AND task_id = ?1 LIMIT 1", []any{params.TaskID})
		if err != nil {
			return StartSessionResult{}, fmt.Errorf("db query error: %w", err)
		}
		if len(activeOut.Rows) > 0 {
			return StartSessionResult{}, fmt.Errorf("a session is already active for this task")
		}
	} else {
		activeOut, err := doCallDBQuery(hc, "SELECT "+allSessionCols+" FROM sessions WHERE ended_at IS NULL LIMIT 1", nil)
		if err != nil {
			return StartSessionResult{}, fmt.Errorf("db query error: %w", err)
		}
		if len(activeOut.Rows) > 0 {
			s, _ := rowToSession(activeOut.Columns, activeOut.Rows[0])
			if s.TaskID == 0 {
				return StartSessionResult{}, fmt.Errorf("a non-task session is already active")
			}
		}
	}

	var taskIDVal any
	if params.TaskID > 0 {
		taskIDVal = params.TaskID
	}

	execOut, err := doCallDBExec(hc,
		"INSERT INTO sessions (started_at, ended_at, session_type, task_id, interrupted, paused_at, total_paused_sec, created_at, updated_at) VALUES (?1, NULL, ?2, ?3, 0, NULL, 0, ?4, ?5)",
		[]any{now, string(params.SessionType), taskIDVal, now, now},
	)
	if err != nil {
		return StartSessionResult{}, fmt.Errorf("db exec error: %w", err)
	}

	reloadOut, err := doCallDBQuery(hc,
		"SELECT "+allSessionCols+" FROM sessions WHERE id = ?1",
		[]any{execOut.LastInsertID},
	)
	if err != nil {
		return StartSessionResult{}, fmt.Errorf("db query error: %w", err)
	}
	if len(reloadOut.Rows) == 0 {
		return StartSessionResult{}, fmt.Errorf("session not found after insert")
	}
	s, err := rowToSession(reloadOut.Columns, reloadOut.Rows[0])
	if err != nil {
		return StartSessionResult{}, fmt.Errorf("row scan error: %w", err)
	}

	doEmitEvent(hc, "pomodoro.started", map[string]any{
		"session_id":   s.ID,
		"session_type": string(s.SessionType),
		"started_at":   s.StartedAt,
		"task_id":      s.TaskID,
	})

	return StartSessionResult{Session: s}, nil
}

func doStopSession(hc hostCallFunc, params StopSessionParams, now string) (StopSessionResult, error) {
	var sql string
	var args []any
	if params.TaskID > 0 {
		sql = "SELECT " + allSessionCols + " FROM sessions WHERE ended_at IS NULL AND task_id = ?1 LIMIT 1"
		args = []any{params.TaskID}
	} else {
		sql = "SELECT " + allSessionCols + " FROM sessions WHERE ended_at IS NULL LIMIT 1"
	}
	activeOut, err := doCallDBQuery(hc, sql, args)
	if err != nil {
		return StopSessionResult{}, fmt.Errorf("db query error: %w", err)
	}
	if len(activeOut.Rows) == 0 {
		return StopSessionResult{}, fmt.Errorf("no active session")
	}

	s, err := rowToSession(activeOut.Columns, activeOut.Rows[0])
	if err != nil {
		return StopSessionResult{}, fmt.Errorf("row scan error: %w", err)
	}

	interruptedInt := 0
	if params.Interrupted {
		interruptedInt = 1
	}

	_, err = doCallDBExec(hc,
		"UPDATE sessions SET ended_at=?1, interrupted=?2, paused_at=NULL, total_paused_sec=?3, updated_at=?4 WHERE id=?5",
		[]any{now, interruptedInt, s.TotalPausedSec, now, s.ID},
	)
	if err != nil {
		return StopSessionResult{}, fmt.Errorf("db exec error: %w", err)
	}

	reloadOut, err := doCallDBQuery(hc,
		"SELECT "+allSessionCols+" FROM sessions WHERE id = ?1",
		[]any{s.ID},
	)
	if err != nil {
		return StopSessionResult{}, fmt.Errorf("db query error: %w", err)
	}
	if len(reloadOut.Rows) == 0 {
		return StopSessionResult{}, fmt.Errorf("session not found after update")
	}
	updated, err := rowToSession(reloadOut.Columns, reloadOut.Rows[0])
	if err != nil {
		return StopSessionResult{}, fmt.Errorf("row scan error: %w", err)
	}

	eventName := "pomodoro.completed"
	if params.Interrupted {
		eventName = "pomodoro.interrupted"
	}
	doEmitEvent(hc, eventName, map[string]any{
		"session_id":   updated.ID,
		"session_type": string(updated.SessionType),
	})

	return StopSessionResult{Session: updated}, nil
}

func doGetCurrent(hc hostCallFunc) (GetCurrentResult, error) {
	out, err := doCallDBQuery(hc,
		"SELECT "+allSessionCols+" FROM sessions WHERE ended_at IS NULL LIMIT 1",
		nil,
	)
	if err != nil {
		return GetCurrentResult{}, fmt.Errorf("db query error: %w", err)
	}
	if len(out.Rows) == 0 {
		return GetCurrentResult{Active: false}, nil
	}
	s, err := rowToSession(out.Columns, out.Rows[0])
	if err != nil {
		return GetCurrentResult{}, fmt.Errorf("row scan error: %w", err)
	}
	return GetCurrentResult{Active: true, Session: s}, nil
}

func doListSessions(hc hostCallFunc, params ListSessionsParams) (ListSessionsResult, error) {
	sql, args := buildListSessionsQuery(params)
	out, err := doCallDBQuery(hc, sql, args)
	if err != nil {
		return ListSessionsResult{}, err
	}
	sessions := make([]Session, 0, len(out.Rows))
	for _, row := range out.Rows {
		s, rowErr := rowToSession(out.Columns, row)
		if rowErr != nil {
			return ListSessionsResult{}, rowErr
		}
		sessions = append(sessions, s)
	}
	return ListSessionsResult{Sessions: sessions, Total: len(sessions)}, nil
}

type capturedEmits struct {
	events []emitInput
}

func (c *capturedEmits) capture(namespace, name string, input []byte) ([]byte, error) {
	if namespace == "mc_event" && name == "emit" {
		var ev emitInput
		_ = json.Unmarshal(input, &ev)
		c.events = append(c.events, ev)
	}
	return []byte("{}"), nil
}

type mockDB struct {
	queryRows  [][]any
	queryCols  []string
	execResult dbExecOutput
	queryErr   error
	execErr    error
	queryCount int
	secondRows [][]any
	thirdRows  [][]any
}

func (m *mockDB) call(namespace, name string, input []byte) ([]byte, error) {
	switch namespace + "::" + name {
	case "mc_db::query":
		if m.queryErr != nil {
			return nil, m.queryErr
		}
		rows := m.queryRows
		if m.queryCount == 1 && m.secondRows != nil {
			rows = m.secondRows
		} else if m.queryCount >= 2 && m.thirdRows != nil {
			rows = m.thirdRows
		}
		m.queryCount++
		out := dbQueryOutput{Columns: m.queryCols, Rows: rows}
		b, _ := json.Marshal(out)
		return b, nil
	case "mc_db::exec":
		if m.execErr != nil {
			return nil, m.execErr
		}
		b, _ := json.Marshal(m.execResult)
		return b, nil
	case "mc_event::emit":
		return []byte("{}"), nil
	default:
		return nil, fmt.Errorf("unknown host call: %s::%s", namespace, name)
	}
}

const testNow = "2026-03-22T10:00:00Z"
const testNow2 = "2026-03-22T10:25:00Z"

func TestStartSession(t *testing.T) {
	workRow := makeSessionRow(1, testNow, "", SessionTypeWork, 0, testNow, testNow)
	taskRow := makeSessionRowWithTask(2, testNow, "", SessionTypeTask, 42, 0, testNow, testNow)

	cases := []struct {
		name       string
		params     StartSessionParams
		activeRows [][]any
		reloadRows [][]any
		execResult dbExecOutput
		execErr    error
		queryErr   error
		wantErr    bool
		errHas     string
		wantType   SessionType
	}{
		{
			name:       "valid work session",
			params:     StartSessionParams{SessionType: SessionTypeWork},
			activeRows: [][]any{},
			reloadRows: [][]any{workRow},
			execResult: dbExecOutput{LastInsertID: 1, RowsAffected: 1},
			wantType:   SessionTypeWork,
		},
		{
			name:       "valid task session with task_id",
			params:     StartSessionParams{SessionType: SessionTypeTask, TaskID: 42},
			activeRows: [][]any{},
			reloadRows: [][]any{taskRow},
			execResult: dbExecOutput{LastInsertID: 2, RowsAffected: 1},
			wantType:   SessionTypeTask,
		},
		{
			name:       "valid pause session",
			params:     StartSessionParams{SessionType: SessionTypePause},
			activeRows: [][]any{},
			reloadRows: [][]any{makeSessionRow(3, testNow, "", SessionTypePause, 0, testNow, testNow)},
			execResult: dbExecOutput{LastInsertID: 3, RowsAffected: 1},
			wantType:   SessionTypePause,
		},
		{
			name:    "invalid type nap",
			params:  StartSessionParams{SessionType: "nap"},
			wantErr: true,
			errHas:  "invalid session_type",
		},
		{
			name:       "already active non-task session",
			params:     StartSessionParams{SessionType: SessionTypeWork},
			activeRows: [][]any{workRow},
			wantErr:    true,
			errHas:     "already active",
		},
		{
			name:       "db exec error",
			params:     StartSessionParams{SessionType: SessionTypeWork},
			activeRows: [][]any{},
			execErr:    fmt.Errorf("db exec error"),
			wantErr:    true,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if tc.params.SessionType == "nap" {
				_, err := doStartSession(func(_, _ string, _ []byte) ([]byte, error) {
					return []byte("{}"), nil
				}, tc.params, testNow)
				if err == nil {
					t.Fatal("expected error but got nil")
				}
				if tc.errHas != "" && !strings.Contains(err.Error(), tc.errHas) {
					t.Errorf("error %q should contain %q", err.Error(), tc.errHas)
				}
				return
			}

			m := &mockDB{
				queryRows:  tc.activeRows,
				secondRows: tc.reloadRows,
				queryCols:  sessionCols,
				execResult: tc.execResult,
				execErr:    tc.execErr,
				queryErr:   tc.queryErr,
			}
			result, err := doStartSession(m.call, tc.params, testNow)
			if (err != nil) != tc.wantErr {
				t.Fatalf("doStartSession() error=%v, wantErr=%v", err, tc.wantErr)
			}
			if tc.wantErr {
				if tc.errHas != "" && (err == nil || !strings.Contains(err.Error(), tc.errHas)) {
					t.Errorf("error %v should contain %q", err, tc.errHas)
				}
				return
			}
			if result.Session.SessionType != tc.wantType {
				t.Errorf("Session.SessionType=%q, want %q", result.Session.SessionType, tc.wantType)
			}
		})
	}
}

func TestStartSessionEmitsEvent(t *testing.T) {
	em := &capturedEmits{}
	workRow := makeSessionRow(1, testNow, "", SessionTypeWork, 0, testNow, testNow)
	m := &mockDB{
		queryRows:  [][]any{},
		secondRows: [][]any{workRow},
		queryCols:  sessionCols,
		execResult: dbExecOutput{LastInsertID: 1, RowsAffected: 1},
	}
	hc := func(ns, name string, input []byte) ([]byte, error) {
		if ns == "mc_event" {
			return em.capture(ns, name, input)
		}
		return m.call(ns, name, input)
	}

	_, err := doStartSession(hc, StartSessionParams{SessionType: SessionTypeWork}, testNow)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(em.events) != 1 {
		t.Fatalf("expected 1 event, got %d", len(em.events))
	}
	if em.events[0].EventName != "pomodoro.started" {
		t.Errorf("event name=%q, want pomodoro.started", em.events[0].EventName)
	}
}

func TestStopSession(t *testing.T) {
	activeRow := makeSessionRow(1, testNow, "", SessionTypeWork, 0, testNow, testNow)
	completedRow := makeSessionRow(1, testNow, testNow2, SessionTypeWork, 0, testNow, testNow2)
	interruptedRow := makeSessionRow(1, testNow, testNow2, SessionTypeWork, 1, testNow, testNow2)

	cases := []struct {
		name       string
		params     StopSessionParams
		activeRows [][]any
		reloadRows [][]any
		execErr    error
		wantErr    bool
		errHas     string
		wantIntr   bool
	}{
		{
			name:       "stops as completed",
			params:     StopSessionParams{Interrupted: false},
			activeRows: [][]any{activeRow},
			reloadRows: [][]any{completedRow},
		},
		{
			name:       "stops as interrupted",
			params:     StopSessionParams{Interrupted: true},
			activeRows: [][]any{activeRow},
			reloadRows: [][]any{interruptedRow},
			wantIntr:   true,
		},
		{
			name:       "no active session",
			params:     StopSessionParams{},
			activeRows: [][]any{},
			wantErr:    true,
			errHas:     "no active session",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			m := &mockDB{
				queryRows:  tc.activeRows,
				secondRows: tc.reloadRows,
				queryCols:  sessionCols,
				execErr:    tc.execErr,
			}
			result, err := doStopSession(m.call, tc.params, testNow2)
			if (err != nil) != tc.wantErr {
				t.Fatalf("doStopSession() error=%v, wantErr=%v", err, tc.wantErr)
			}
			if tc.wantErr {
				if tc.errHas != "" && !strings.Contains(err.Error(), tc.errHas) {
					t.Errorf("error %v should contain %q", err, tc.errHas)
				}
				return
			}
			if result.Session.Interrupted != tc.wantIntr {
				t.Errorf("Session.Interrupted=%v, want %v", result.Session.Interrupted, tc.wantIntr)
			}
		})
	}
}

func TestGetCurrent(t *testing.T) {
	activeRow := makeSessionRow(1, testNow, "", SessionTypeWork, 0, testNow, testNow)

	cases := []struct {
		name       string
		queryRows  [][]any
		queryErr   error
		wantActive bool
		wantErr    bool
	}{
		{"active session", [][]any{activeRow}, nil, true, false},
		{"idle", [][]any{}, nil, false, false},
		{"db error", nil, fmt.Errorf("db error"), false, true},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			m := &mockDB{queryRows: tc.queryRows, queryCols: sessionCols, queryErr: tc.queryErr}
			result, err := doGetCurrent(m.call)
			if (err != nil) != tc.wantErr {
				t.Fatalf("doGetCurrent() error=%v, wantErr=%v", err, tc.wantErr)
			}
			if tc.wantErr {
				return
			}
			if result.Active != tc.wantActive {
				t.Errorf("Active=%v, want %v", result.Active, tc.wantActive)
			}
		})
	}
}

func TestListSessions(t *testing.T) {
	row1 := makeSessionRow(1, testNow, testNow2, SessionTypeWork, 0, testNow, testNow2)
	row2 := makeSessionRow(2, testNow, "", SessionTypeTask, 0, testNow, testNow)

	cases := []struct {
		name      string
		params    ListSessionsParams
		rows      [][]any
		queryErr  error
		wantTotal int
		wantErr   bool
	}{
		{"returns 2 rows", ListSessionsParams{}, [][]any{row1, row2}, nil, 2, false},
		{"type filter", ListSessionsParams{SessionType: SessionTypeWork}, [][]any{row1}, nil, 1, false},
		{"empty result", ListSessionsParams{}, [][]any{}, nil, 0, false},
		{"db error", ListSessionsParams{}, nil, fmt.Errorf("db error"), 0, true},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			m := &mockDB{queryRows: tc.rows, queryCols: sessionCols, queryErr: tc.queryErr}
			result, err := doListSessions(m.call, tc.params)
			if (err != nil) != tc.wantErr {
				t.Fatalf("doListSessions() error=%v, wantErr=%v", err, tc.wantErr)
			}
			if tc.wantErr {
				return
			}
			if result.Total != tc.wantTotal {
				t.Errorf("Total=%d, want %d", result.Total, tc.wantTotal)
			}
		})
	}
}

// doGetTaskPomodoroActions mirrors the get_task_pomodoro_actions wasm export
// logic with injected host calls for testability.
func doGetTaskPomodoroActions(hc hostCallFunc) (map[string]any, error) {
	// Find all active sessions (mirrors findAllActiveSessions)
	out, err := doCallDBQuery(hc,
		"SELECT "+allSessionCols+" FROM sessions WHERE ended_at IS NULL ORDER BY started_at ASC",
		nil,
	)
	if err != nil {
		return nil, fmt.Errorf("db query error: %w", err)
	}

	activeTaskIDs := map[int64]bool{}
	for _, row := range out.Rows {
		s, err := rowToSession(out.Columns, row)
		if err != nil {
			return nil, err
		}
		if s.TaskID > 0 {
			activeTaskIDs[s.TaskID] = true
		}
	}

	result := map[string]any{}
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
	// All tasks get Start button (items override for specific tasks)
	result["all"] = map[string]string{
		"action": "start_timer",
		"label":  "▶ Timer",
		"icon":   "play",
	}

	return result, nil
}

// Full 11-column session cols matching allSessionCols (includes project_id).
var fullSessionCols = []string{"id", "started_at", "ended_at", "session_type", "task_id", "project_id", "interrupted", "paused_at", "total_paused_sec", "created_at", "updated_at"}

func makeFullSessionRow(id int64, startedAt, endedAt string, st SessionType, taskID int64, projectID int64, interrupted int, createdAt, updatedAt string) []any {
	endedAtVal := any(endedAt)
	if endedAt == "" {
		endedAtVal = nil
	}
	var projectIDVal any
	if projectID > 0 {
		projectIDVal = projectID
	}
	return []any{id, startedAt, endedAtVal, string(st), taskID, projectIDVal, interrupted, nil, int64(0), createdAt, updatedAt}
}

func TestGetTaskPomodoroActions_ActiveTaskSession(t *testing.T) {
	// Active task session with task_id=42 -> should return stop_timer for that task + start_timer for all
	activeRow := makeFullSessionRow(1, testNow, "", SessionTypeTask, 42, 0, 0, testNow, testNow)
	m := &mockDB{
		queryRows: [][]any{activeRow},
		queryCols: fullSessionCols,
	}
	result, err := doGetTaskPomodoroActions(m.call)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	items, ok := result["items"].(map[string]any)
	if !ok {
		t.Fatalf("expected 'items' key in result, got %v", result)
	}

	taskAction, ok := items["42"].(map[string]string)
	if !ok {
		t.Fatalf("expected items['42'] to be map[string]string, got %v", items["42"])
	}
	if taskAction["action"] != "stop_timer" {
		t.Errorf("action=%q, want 'stop_timer'", taskAction["action"])
	}

	// Should also have "all" key for Start on other tasks
	allAction, ok := result["all"].(map[string]string)
	if !ok {
		t.Fatalf("expected 'all' key in result, got %v", result)
	}
	if allAction["action"] != "start_timer" {
		t.Errorf("all action=%q, want 'start_timer'", allAction["action"])
	}
}

func TestGetTaskPomodoroActions_NoActiveSession(t *testing.T) {
	m := &mockDB{
		queryRows: [][]any{},
		queryCols: fullSessionCols,
	}
	result, err := doGetTaskPomodoroActions(m.call)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	allAction, ok := result["all"].(map[string]string)
	if !ok {
		t.Fatalf("expected 'all' key in result, got %v", result)
	}
	if allAction["action"] != "start_timer" {
		t.Errorf("action=%q, want 'start_timer'", allAction["action"])
	}

	if _, hasItems := result["items"]; hasItems {
		t.Error("should not have 'items' key when there is no active session")
	}
}

func TestGetTaskPomodoroActions_MultipleActiveTimers(t *testing.T) {
	// Two active task sessions: task 42 and task 99
	row1 := makeFullSessionRow(1, testNow, "", SessionTypeTask, 42, 0, 0, testNow, testNow)
	row2 := makeFullSessionRow(2, testNow, "", SessionTypeTask, 99, 0, 0, testNow, testNow)
	m := &mockDB{
		queryRows: [][]any{row1, row2},
		queryCols: fullSessionCols,
	}
	result, err := doGetTaskPomodoroActions(m.call)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	items, ok := result["items"].(map[string]any)
	if !ok {
		t.Fatalf("expected 'items' key, got %v", result)
	}
	if len(items) != 2 {
		t.Errorf("expected 2 items, got %d", len(items))
	}
	for _, key := range []string{"42", "99"} {
		action, ok := items[key].(map[string]string)
		if !ok {
			t.Errorf("expected items[%q], got nil", key)
			continue
		}
		if action["action"] != "stop_timer" {
			t.Errorf("items[%q].action=%q, want 'stop_timer'", key, action["action"])
		}
	}

	// all key still present for other tasks
	if _, hasAll := result["all"]; !hasAll {
		t.Error("should have 'all' key for start_timer on other tasks")
	}
}

func TestGetTaskPomodoroActions_ActiveWorkSession_NoTaskID(t *testing.T) {
	// Active work session with task_id=0 -> no items, but all still present
	activeRow := makeFullSessionRow(1, testNow, "", SessionTypeWork, 0, 0, 0, testNow, testNow)
	m := &mockDB{
		queryRows: [][]any{activeRow},
		queryCols: fullSessionCols,
	}
	result, err := doGetTaskPomodoroActions(m.call)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if _, hasItems := result["items"]; hasItems {
		t.Error("should not have 'items' key for work session without task_id")
	}
	// all is always present now
	if _, hasAll := result["all"]; !hasAll {
		t.Error("should have 'all' key")
	}
}

func TestGetTaskPomodoroActions_DBError(t *testing.T) {
	m := &mockDB{
		queryErr:  fmt.Errorf("db failure"),
		queryCols: fullSessionCols,
	}
	_, err := doGetTaskPomodoroActions(m.call)
	if err == nil {
		t.Error("expected error")
	}
	if !strings.Contains(err.Error(), "db") {
		t.Errorf("error %q should mention db", err.Error())
	}
}

func TestStartSession_MultipleTaskTimers(t *testing.T) {
	// Starting a task timer on task 42 should succeed even if task 99 has an active timer
	task99Row := makeSessionRowWithTask(1, testNow, "", SessionTypeTask, 99, 0, testNow, testNow)
	task42Row := makeSessionRowWithTask(2, testNow, "", SessionTypeTask, 42, 0, testNow, testNow)
	m := &mockDB{
		queryRows:  [][]any{},          // no active session for task 42
		secondRows: [][]any{task42Row}, // reload after insert
		queryCols:  sessionCols,
		execResult: dbExecOutput{LastInsertID: 2, RowsAffected: 1},
	}
	result, err := doStartSession(m.call, StartSessionParams{SessionType: SessionTypeTask, TaskID: 42}, testNow)
	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if result.Session.TaskID != 42 {
		t.Errorf("TaskID=%d, want 42", result.Session.TaskID)
	}

	// But starting another timer on same task 42 should fail
	m2 := &mockDB{
		queryRows: [][]any{task42Row}, // active session exists for task 42
		queryCols: sessionCols,
	}
	_, err = doStartSession(m2.call, StartSessionParams{SessionType: SessionTypeTask, TaskID: 42}, testNow)
	if err == nil {
		t.Fatal("expected error for duplicate task timer")
	}
	if !strings.Contains(err.Error(), "already active for this task") {
		t.Errorf("error %q should mention 'already active for this task'", err.Error())
	}

	_ = task99Row
}

func TestStopSession_PerTask(t *testing.T) {
	task42Row := makeFullSessionRow(1, testNow, "", SessionTypeTask, 42, 0, 0, testNow, testNow)
	completedRow := makeFullSessionRow(1, testNow, testNow2, SessionTypeTask, 42, 0, 0, testNow, testNow2)

	// Stop with task_id=42 should find and stop only that task's session
	m := &mockDB{
		queryRows:  [][]any{task42Row},
		secondRows: [][]any{completedRow},
		queryCols:  fullSessionCols,
	}
	result, err := doStopSession(m.call, StopSessionParams{TaskID: 42}, testNow2)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result.Session.EndedAt == "" {
		t.Error("expected ended_at to be set")
	}
}

func TestStopSession_PerTask_NotFound(t *testing.T) {
	// Trying to stop task 99 when no active session for it
	m := &mockDB{
		queryRows: [][]any{},
		queryCols: fullSessionCols,
	}
	_, err := doStopSession(m.call, StopSessionParams{TaskID: 99}, testNow2)
	if err == nil {
		t.Fatal("expected error")
	}
	if !strings.Contains(err.Error(), "no active session") {
		t.Errorf("error %q should mention 'no active session'", err.Error())
	}
}

func TestListSessions_TaskIDFilter(t *testing.T) {
	taskID := int64(42)
	params := ListSessionsParams{TaskID: &taskID}
	sql, args := buildListSessionsQuery(params)
	if !strings.Contains(sql, "task_id = ?1") {
		t.Errorf("expected task_id filter in SQL, got %q", sql)
	}
	if len(args) != 1 || args[0] != int64(42) {
		t.Errorf("expected args=[42], got %v", args)
	}
}

func TestFormatDuration(t *testing.T) {
	cases := []struct {
		sec  int64
		want string
	}{
		{0, "0s"},
		{30, "30s"},
		{60, "1m"},
		{90, "1m"},
		{3600, "1h 0m"},
		{3661, "1h 1m"},
		{7200, "2h 0m"},
		{1500, "25m"},
	}
	for _, tc := range cases {
		t.Run(fmt.Sprintf("%ds", tc.sec), func(t *testing.T) {
			got := formatDuration(tc.sec)
			if got != tc.want {
				t.Errorf("formatDuration(%d) = %q, want %q", tc.sec, got, tc.want)
			}
		})
	}
}
