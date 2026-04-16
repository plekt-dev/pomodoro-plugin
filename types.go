package main

type SessionType string

const (
	SessionTypeWork  SessionType = "work"
	SessionTypeTask  SessionType = "task"
	SessionTypePause SessionType = "pause"
)

type Session struct {
	ID             int64       `json:"id"`
	StartedAt      string      `json:"started_at"`
	EndedAt        string      `json:"ended_at,omitempty"`
	SessionType    SessionType `json:"session_type"`
	TaskID         int64       `json:"task_id,omitempty"`
	ProjectID      *int64      `json:"project_id,omitempty"`
	Interrupted    bool        `json:"interrupted"`
	PausedAt       string      `json:"paused_at,omitempty"`
	TotalPausedSec int64       `json:"total_paused_sec"`
	CreatedAt      string      `json:"created_at"`
	UpdatedAt      string      `json:"updated_at"`
}

type StartSessionParams struct {
	SessionType SessionType `json:"session_type"`
	TaskID      int64       `json:"task_id,omitempty"`
	ProjectID   *int64      `json:"project_id,omitempty"`
}

type StartSessionResult struct {
	Session Session `json:"session"`
}

type StopSessionParams struct {
	TaskID      int64 `json:"task_id,omitempty"`
	Interrupted bool  `json:"interrupted"`
}

type PauseResumeParams struct {
	TaskID int64 `json:"task_id,omitempty"`
}

type StopSessionResult struct {
	Session Session `json:"session"`
}

type PauseResumeResult struct {
	Session Session `json:"session"`
}

type GetCurrentResult struct {
	Active  bool    `json:"active"`
	Session Session `json:"session,omitempty"`
}

type ListSessionsParams struct {
	Date        string      `json:"date,omitempty"`
	SessionType SessionType `json:"session_type,omitempty"`
	ProjectID   *int64      `json:"project_id,omitempty"`
	TaskID      *int64      `json:"task_id,omitempty"`
	Limit       int         `json:"limit,omitempty"`
}

type ListSessionsResult struct {
	Sessions []Session `json:"sessions"`
	Total    int       `json:"total"`
}

type GetStatsParams struct {
	Date string `json:"date,omitempty"`
}

type SessionStats struct {
	Date             string `json:"date"`
	TotalSessions    int    `json:"total_sessions"`
	WorkSessions     int    `json:"work_sessions"`
	TaskSessions     int    `json:"task_sessions"`
	PauseSessions    int    `json:"pause_sessions"`
	CompletedCount   int    `json:"completed_count"`
	InterruptedCount int    `json:"interrupted_count"`
	ActiveSession    bool   `json:"active_session"`
}

type GetStatsResult struct {
	Stats SessionStats `json:"stats"`
}

type PomodoroStatusItem struct {
	Date          string   `json:"date"`
	WorkCount     int      `json:"work_count"`
	ActiveSession *Session `json:"active_session"`
}

type PomodoroStatusResult struct {
	Status PomodoroStatusItem `json:"status"`
}

type WidgetStatusResult struct {
	Date      string `json:"date"`
	WorkCount int    `json:"work_count"`
	Status    string `json:"status"`
	Type      string `json:"type,omitempty"`
	StartedAt string `json:"started_at,omitempty"`
}

type PageDataResult struct {
	Active       *ActiveInfo  `json:"active"`
	ActiveTimers []ActiveInfo `json:"active_timers"`
	Sessions     []Session    `json:"sessions"`
	Totals       *DailyTotals `json:"totals,omitempty"`
}

type DailyTotals struct {
	WorkSec  int64 `json:"work_sec"`
	TaskSec  int64 `json:"task_sec"`
	PauseSec int64 `json:"pause_sec"`
	Count    int   `json:"count"`
}

type ActiveInfo struct {
	ID             int64  `json:"id"`
	SessionType    string `json:"session_type"`
	StartedAt      string `json:"started_at"`
	TaskID         int64  `json:"task_id,omitempty"`
	Paused         bool   `json:"paused,omitempty"`
	PausedAt       string `json:"paused_at,omitempty"`
	TotalPausedSec int64  `json:"total_paused_sec"`
}

type dbQueryInput struct {
	SQL  string `json:"sql"`
	Args []any  `json:"args"`
}

type dbQueryOutput struct {
	Columns []string `json:"columns"`
	Rows    [][]any  `json:"rows"`
}

type dbExecInput struct {
	SQL  string `json:"sql"`
	Args []any  `json:"args"`
}

type dbExecOutput struct {
	RowsAffected int64 `json:"rows_affected"`
	LastInsertID int64 `json:"last_insert_id"`
}

type emitInput struct {
	EventName string `json:"event_name"`
	Payload   any    `json:"payload"`
}
