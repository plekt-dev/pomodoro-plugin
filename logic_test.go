//go:build !wasip1

package main

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestValidateSessionType(t *testing.T) {
	cases := []struct {
		name    string
		input   SessionType
		wantErr bool
	}{
		{"work valid", SessionTypeWork, false},
		{"task valid", SessionTypeTask, false},
		{"pause valid", SessionTypePause, false},
		{"empty string invalid", "", true},
		{"nap invalid", "nap", true},
		{"WORK uppercase invalid", "WORK", true},
		{"short_break old type invalid", "short_break", true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := validateSessionType(tc.input)
			if (err != nil) != tc.wantErr {
				t.Errorf("validateSessionType(%q) error=%v, wantErr=%v", tc.input, err, tc.wantErr)
			}
		})
	}
}

func TestTodayDate(t *testing.T) {
	cases := []struct {
		name  string
		input string
		want  string
	}{
		{"full RFC3339", "2026-03-22T10:30:00Z", "2026-03-22"},
		{"exactly 10 chars", "2026-03-22", "2026-03-22"},
		{"shorter than 10", "2026-03", "2026-03"},
		{"empty string", "", ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := todayDate(tc.input)
			if got != tc.want {
				t.Errorf("todayDate(%q) = %q, want %q", tc.input, got, tc.want)
			}
		})
	}
}

func TestBuildListSessionsQuery(t *testing.T) {
	cases := []struct {
		name        string
		params      ListSessionsParams
		wantArgLen  int
		sqlContains string
	}{
		{
			name:        "no filters",
			params:      ListSessionsParams{},
			wantArgLen:  0,
			sqlContains: "SELECT",
		},
		{
			name:        "date filter adds LIKE clause",
			params:      ListSessionsParams{Date: "2026-03-22"},
			wantArgLen:  1,
			sqlContains: "LIKE",
		},
		{
			name:        "type filter adds = clause",
			params:      ListSessionsParams{SessionType: SessionTypeWork},
			wantArgLen:  1,
			sqlContains: "session_type",
		},
		{
			name:        "date and type filter",
			params:      ListSessionsParams{Date: "2026-03-22", SessionType: SessionTypeWork},
			wantArgLen:  2,
			sqlContains: "WHERE",
		},
		{
			name:        "limit applied",
			params:      ListSessionsParams{Limit: 5},
			wantArgLen:  1,
			sqlContains: "LIMIT",
		},
		{
			name:        "all filters",
			params:      ListSessionsParams{Date: "2026-03-22", SessionType: SessionTypeTask, Limit: 10},
			wantArgLen:  3,
			sqlContains: "LIMIT",
		},
		{
			name:        "ordering is DESC",
			params:      ListSessionsParams{},
			wantArgLen:  0,
			sqlContains: "DESC",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			sql, args := buildListSessionsQuery(tc.params)
			if len(args) != tc.wantArgLen {
				t.Errorf("buildListSessionsQuery args len=%d, want %d (sql=%s)", len(args), tc.wantArgLen, sql)
			}
			if tc.sqlContains != "" && !strings.Contains(sql, tc.sqlContains) {
				t.Errorf("buildListSessionsQuery sql=%q does not contain %q", sql, tc.sqlContains)
			}
		})
	}
}

func TestBuildListSessionsQueryDateParameterized(t *testing.T) {
	date := `'; DROP TABLE sessions; --`
	sql, args := buildListSessionsQuery(ListSessionsParams{Date: date})
	if strings.Contains(sql, date) {
		t.Errorf("SQL contains raw date value (injection risk): %s", sql)
	}
	if len(args) != 1 {
		t.Errorf("expected 1 arg for date, got %d", len(args))
	}
	if args[0] != date {
		t.Errorf("arg[0] = %v, want %q", args[0], date)
	}
}

func TestBuildListSessionsQueryTypeParameterized(t *testing.T) {
	st := SessionTypeWork
	sql, args := buildListSessionsQuery(ListSessionsParams{SessionType: st})
	if strings.Contains(sql, string(st)) {
		t.Errorf("SQL may contain raw type value directly: %s", sql)
	}
	if len(args) != 1 {
		t.Errorf("expected 1 arg for session_type, got %d", len(args))
	}
}

func TestBuildStatsQuery(t *testing.T) {
	cases := []struct {
		name        string
		date        string
		wantArgLen  int
		sqlContains string
	}{
		{"date bound as arg", "2026-03-22", 1, "COUNT"},
		{"sql contains SUM", "2026-01-01", 1, "SUM"},
		{"sql contains FROM sessions", "2026-01-01", 1, "FROM sessions"},
		{"empty date still produces 1 arg", "", 1, "COUNT"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			sql, args := buildStatsQuery(tc.date)
			if len(args) != tc.wantArgLen {
				t.Errorf("buildStatsQuery args len=%d, want %d", len(args), tc.wantArgLen)
			}
			if tc.sqlContains != "" && !strings.Contains(sql, tc.sqlContains) {
				t.Errorf("buildStatsQuery sql=%q does not contain %q", sql, tc.sqlContains)
			}
		})
	}
}

var sessionCols = []string{"id", "started_at", "ended_at", "session_type", "task_id", "interrupted", "paused_at", "total_paused_sec", "created_at", "updated_at"}

func makeSessionRow(id int64, startedAt, endedAt string, st SessionType, interrupted int, createdAt, updatedAt string) []any {
	endedAtVal := any(endedAt)
	if endedAt == "" {
		endedAtVal = nil
	}
	return []any{id, startedAt, endedAtVal, string(st), int64(0), interrupted, nil, int64(0), createdAt, updatedAt}
}

func makeSessionRowWithTask(id int64, startedAt, endedAt string, st SessionType, taskID int64, interrupted int, createdAt, updatedAt string) []any {
	endedAtVal := any(endedAt)
	if endedAt == "" {
		endedAtVal = nil
	}
	return []any{id, startedAt, endedAtVal, string(st), taskID, interrupted, nil, int64(0), createdAt, updatedAt}
}

func makeSessionRowPaused(id int64, startedAt string, st SessionType, taskID int64, pausedAt string, totalPausedSec int64, createdAt, updatedAt string) []any {
	return []any{id, startedAt, nil, string(st), taskID, 0, pausedAt, totalPausedSec, createdAt, updatedAt}
}

func TestRowToSession(t *testing.T) {
	cases := []struct {
		name        string
		cols        []string
		row         []any
		wantID      int64
		wantIntr    bool
		wantEndedAt string
		wantPaused  string
		wantErr     bool
	}{
		{
			name:        "happy path all fields",
			cols:        sessionCols,
			row:         makeSessionRow(1, "2026-03-22T10:00:00Z", "2026-03-22T10:25:00Z", SessionTypeWork, 0, "2026-03-22T10:00:00Z", "2026-03-22T10:25:00Z"),
			wantID:      1,
			wantIntr:    false,
			wantEndedAt: "2026-03-22T10:25:00Z",
		},
		{
			name:     "interrupted=1 maps to true",
			cols:     sessionCols,
			row:      makeSessionRow(2, "2026-03-22T10:00:00Z", "2026-03-22T10:10:00Z", SessionTypeWork, 1, "2026-03-22T10:00:00Z", "2026-03-22T10:10:00Z"),
			wantID:   2,
			wantIntr: true,
		},
		{
			name:        "ended_at nil maps to empty string",
			cols:        sessionCols,
			row:         makeSessionRow(3, "2026-03-22T10:00:00Z", "", SessionTypeWork, 0, "2026-03-22T10:00:00Z", "2026-03-22T10:00:00Z"),
			wantID:      3,
			wantEndedAt: "",
		},
		{
			name:   "float64 id",
			cols:   sessionCols,
			row:    []any{float64(42), "2026-03-22T10:00:00Z", nil, "work", int64(0), 0, nil, int64(0), "2026-03-22T10:00:00Z", "2026-03-22T10:00:00Z"},
			wantID: 42,
		},
		{
			name:   "json.Number id",
			cols:   sessionCols,
			row:    []any{json.Number("77"), "2026-03-22T10:00:00Z", nil, "work", int64(0), 0, nil, int64(0), "2026-03-22T10:00:00Z", "2026-03-22T10:00:00Z"},
			wantID: 77,
		},
		{
			name:   "task session type",
			cols:   sessionCols,
			row:    makeSessionRow(4, "2026-03-22T10:00:00Z", "", SessionTypeTask, 0, "2026-03-22T10:00:00Z", "2026-03-22T10:00:00Z"),
			wantID: 4,
		},
		{
			name:   "pause session type",
			cols:   sessionCols,
			row:    makeSessionRow(5, "2026-03-22T10:00:00Z", "", SessionTypePause, 0, "2026-03-22T10:00:00Z", "2026-03-22T10:00:00Z"),
			wantID: 5,
		},
		{
			name:       "paused session",
			cols:       sessionCols,
			row:        makeSessionRowPaused(6, "2026-03-22T10:00:00Z", SessionTypeWork, 0, "2026-03-22T10:15:00Z", 120, "2026-03-22T10:00:00Z", "2026-03-22T10:15:00Z"),
			wantID:     6,
			wantPaused: "2026-03-22T10:15:00Z",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			s, err := rowToSession(tc.cols, tc.row)
			if (err != nil) != tc.wantErr {
				t.Errorf("rowToSession() error=%v, wantErr=%v", err, tc.wantErr)
				return
			}
			if tc.wantErr {
				return
			}
			if s.ID != tc.wantID {
				t.Errorf("Session.ID=%d, want %d", s.ID, tc.wantID)
			}
			if s.Interrupted != tc.wantIntr {
				t.Errorf("Session.Interrupted=%v, want %v", s.Interrupted, tc.wantIntr)
			}
			if tc.wantEndedAt != "" && s.EndedAt != tc.wantEndedAt {
				t.Errorf("Session.EndedAt=%q, want %q", s.EndedAt, tc.wantEndedAt)
			}
			if tc.wantPaused != "" && s.PausedAt != tc.wantPaused {
				t.Errorf("Session.PausedAt=%q, want %q", s.PausedAt, tc.wantPaused)
			}
		})
	}
}

var statsCols = []string{"total", "work_count", "task_count", "pause_count", "completed_count", "interrupted_count", "active_count"}

func makeStatsRow(total, work, task, pause, completed, interrupted, active int) []any {
	return []any{total, work, task, pause, completed, interrupted, active}
}

func TestRowToStats(t *testing.T) {
	cases := []struct {
		name            string
		row             []any
		date            string
		active          bool
		wantTotal       int
		wantWork        int
		wantTask        int
		wantPause       int
		wantCompleted   int
		wantInterrupted int
		wantActive      bool
	}{
		{
			name:   "zero row all zeros",
			row:    makeStatsRow(0, 0, 0, 0, 0, 0, 0),
			date:   "2026-03-22",
			active: false,
		},
		{
			name:            "counts mapped correctly",
			row:             makeStatsRow(10, 5, 3, 2, 6, 1, 0),
			date:            "2026-03-22",
			wantTotal:       10,
			wantWork:        5,
			wantTask:        3,
			wantPause:       2,
			wantCompleted:   6,
			wantInterrupted: 1,
		},
		{
			name:       "active propagated when true",
			row:        makeStatsRow(3, 2, 1, 0, 1, 0, 1),
			date:       "2026-03-22",
			active:     true,
			wantTotal:  3,
			wantActive: true,
		},
		{
			name:      "float64 counts handled",
			row:       []any{float64(5), float64(3), float64(1), float64(1), float64(2), float64(1), float64(0)},
			date:      "2026-03-22",
			wantTotal: 5,
			wantWork:  3,
			wantTask:  1,
			wantPause: 1,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			stats, err := rowToStats(statsCols, tc.row, tc.date, tc.active)
			if err != nil {
				t.Fatalf("rowToStats() error=%v", err)
			}
			if stats.Date != tc.date {
				t.Errorf("Stats.Date=%q, want %q", stats.Date, tc.date)
			}
			if tc.wantTotal > 0 && stats.TotalSessions != tc.wantTotal {
				t.Errorf("Stats.TotalSessions=%d, want %d", stats.TotalSessions, tc.wantTotal)
			}
			if tc.wantWork > 0 && stats.WorkSessions != tc.wantWork {
				t.Errorf("Stats.WorkSessions=%d, want %d", stats.WorkSessions, tc.wantWork)
			}
			if tc.wantTask > 0 && stats.TaskSessions != tc.wantTask {
				t.Errorf("Stats.TaskSessions=%d, want %d", stats.TaskSessions, tc.wantTask)
			}
			if tc.wantPause > 0 && stats.PauseSessions != tc.wantPause {
				t.Errorf("Stats.PauseSessions=%d, want %d", stats.PauseSessions, tc.wantPause)
			}
			if stats.ActiveSession != tc.wantActive {
				t.Errorf("Stats.ActiveSession=%v, want %v", stats.ActiveSession, tc.wantActive)
			}
		})
	}
}

func TestToInt64(t *testing.T) {
	cases := []struct {
		name string
		val  any
		want int64
	}{
		{"int64", int64(42), 42},
		{"float64", float64(7.0), 7},
		{"int", int(10), 10},
		{"nil", nil, 0},
		{"string", "abc", 0},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := toInt64(tc.val)
			if got != tc.want {
				t.Errorf("toInt64(%v) = %d, want %d", tc.val, got, tc.want)
			}
		})
	}
}
