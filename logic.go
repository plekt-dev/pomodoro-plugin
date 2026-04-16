package main

import (
	"encoding/json"
	"fmt"
	"strings"
)

func validateSessionType(t SessionType) error {
	switch t {
	case SessionTypeWork, SessionTypeTask, SessionTypePause:
		return nil
	}
	return fmt.Errorf("invalid session_type %q: must be work, task, or pause", t)
}

func todayDate(rfc3339 string) string {
	if len(rfc3339) >= 10 {
		return rfc3339[:10]
	}
	return rfc3339
}

const allSessionCols = "id, started_at, ended_at, session_type, task_id, project_id, interrupted, paused_at, total_paused_sec, created_at, updated_at"

func buildListSessionsQuery(params ListSessionsParams) (string, []any) {
	sql := "SELECT " + allSessionCols + " FROM sessions"
	var args []any
	var conditions []string

	if params.Date != "" {
		args = append(args, params.Date)
		conditions = append(conditions, fmt.Sprintf("started_at LIKE ?%d || '%%'", len(args)))
	}

	if params.SessionType != "" {
		args = append(args, string(params.SessionType))
		conditions = append(conditions, fmt.Sprintf("session_type = ?%d", len(args)))
	}

	if params.ProjectID != nil {
		args = append(args, *params.ProjectID)
		conditions = append(conditions, fmt.Sprintf("project_id = ?%d", len(args)))
	}

	if params.TaskID != nil {
		args = append(args, *params.TaskID)
		conditions = append(conditions, fmt.Sprintf("task_id = ?%d", len(args)))
	}

	if len(conditions) > 0 {
		sql += " WHERE " + strings.Join(conditions, " AND ")
	}

	sql += " ORDER BY started_at DESC"

	if params.Limit > 0 {
		args = append(args, params.Limit)
		sql += fmt.Sprintf(" LIMIT ?%d", len(args))
	}

	return sql, args
}

func buildStatsQuery(date string) (string, []any) {
	sql := `SELECT
  COUNT(*) AS total,
  SUM(CASE WHEN session_type='work' THEN 1 ELSE 0 END) AS work_count,
  SUM(CASE WHEN session_type='task' THEN 1 ELSE 0 END) AS task_count,
  SUM(CASE WHEN session_type='pause' THEN 1 ELSE 0 END) AS pause_count,
  SUM(CASE WHEN interrupted=0 AND ended_at IS NOT NULL THEN 1 ELSE 0 END) AS completed_count,
  SUM(CASE WHEN interrupted=1 THEN 1 ELSE 0 END) AS interrupted_count,
  SUM(CASE WHEN ended_at IS NULL THEN 1 ELSE 0 END) AS active_count
FROM sessions
WHERE started_at LIKE ?1 || '%'`
	return sql, []any{date}
}

func rowToSession(columns []string, row []any) (Session, error) {
	colIdx := make(map[string]int, len(columns))
	for i, c := range columns {
		colIdx[c] = i
	}

	getStr := func(col string) string {
		idx, ok := colIdx[col]
		if !ok || idx >= len(row) || row[idx] == nil {
			return ""
		}
		switch v := row[idx].(type) {
		case string:
			return v
		case []byte:
			return string(v)
		default:
			return fmt.Sprintf("%v", v)
		}
	}

	getInt64 := func(col string) int64 {
		idx, ok := colIdx[col]
		if !ok || idx >= len(row) || row[idx] == nil {
			return 0
		}
		switch v := row[idx].(type) {
		case int64:
			return v
		case int:
			return int64(v)
		case int32:
			return int64(v)
		case float64:
			return int64(v)
		case json.Number:
			n, _ := v.Int64()
			return n
		default:
			return 0
		}
	}

	interruptedRaw := getInt64("interrupted")

	var projectID *int64
	if pidIdx, ok := colIdx["project_id"]; ok && pidIdx < len(row) && row[pidIdx] != nil {
		pid := getInt64("project_id")
		projectID = &pid
	}

	return Session{
		ID:             getInt64("id"),
		StartedAt:      getStr("started_at"),
		EndedAt:        getStr("ended_at"),
		SessionType:    SessionType(getStr("session_type")),
		TaskID:         getInt64("task_id"),
		ProjectID:      projectID,
		Interrupted:    interruptedRaw != 0,
		PausedAt:       getStr("paused_at"),
		TotalPausedSec: getInt64("total_paused_sec"),
		CreatedAt:      getStr("created_at"),
		UpdatedAt:      getStr("updated_at"),
	}, nil
}

func rowToStats(columns []string, row []any, date string, active bool) (SessionStats, error) {
	colIdx := make(map[string]int, len(columns))
	for i, c := range columns {
		colIdx[c] = i
	}

	getInt := func(col string) int {
		idx, ok := colIdx[col]
		if !ok || idx >= len(row) || row[idx] == nil {
			return 0
		}
		switch v := row[idx].(type) {
		case int64:
			return int(v)
		case int:
			return v
		case int32:
			return int(v)
		case float64:
			return int(v)
		case json.Number:
			n, _ := v.Int64()
			return int(n)
		default:
			return 0
		}
	}

	return SessionStats{
		Date:             date,
		TotalSessions:    getInt("total"),
		WorkSessions:     getInt("work_count"),
		TaskSessions:     getInt("task_count"),
		PauseSessions:    getInt("pause_count"),
		CompletedCount:   getInt("completed_count"),
		InterruptedCount: getInt("interrupted_count"),
		ActiveSession:    active,
	}, nil
}

func formatDuration(totalSec int64) string {
	if totalSec < 60 {
		return fmt.Sprintf("%ds", totalSec)
	}
	hours := totalSec / 3600
	mins := (totalSec % 3600) / 60
	if hours > 0 {
		return fmt.Sprintf("%dh %dm", hours, mins)
	}
	return fmt.Sprintf("%dm", mins)
}

func toInt64(v any) int64 {
	switch val := v.(type) {
	case int64:
		return val
	case float64:
		return int64(val)
	case int:
		return int64(val)
	default:
		return 0
	}
}
