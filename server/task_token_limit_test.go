package server

import (
	"context"
	"errors"
	"strconv"
	"testing"

	"github.com/Autumn-27/norma/llm"
	"github.com/wpsec/ARTEX-local/db"
	"github.com/wpsec/ARTEX-local/notify"
)

func TestTaskTokenUsageUnavailablePausesInMemory(t *testing.T) {
	task := &Task{ID: "17", TokenLimit: 10, Status: "running"}
	m := &Manager{tasks: map[string]*Task{task.ID: task}}
	s := &Server{
		m: m, engine: NewEngine(m),
		chatBusy: map[string]bool{}, chatCancel: map[string]context.CancelCauseFunc{},
	}

	s.taskTokenUsageRecorded(task.ID, errors.New("usage ledger unavailable"))

	if !task.lifecycleSnapshot().Paused || !s.engine.IsPaused(task.ID) {
		t.Fatal("task kept running when Token usage could not be verified")
	}
}

func TestCapTaskLLMOutputTokens(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name       string
		configured int
		remaining  int64
		want       int
	}{
		{name: "unset cap uses remaining budget", remaining: 900, want: 900},
		{name: "larger cap is reduced", configured: 4096, remaining: 1200, want: 1200},
		{name: "smaller cap is retained", configured: 256, remaining: 1200, want: 256},
		{name: "zero remaining leaves request unchanged", configured: 256, want: 256},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			request := llm.CompletionRequest{MaxTokens: tt.configured}
			capTaskLLMOutputTokens(&request, tt.remaining)
			if request.MaxTokens != tt.want {
				t.Fatalf("MaxTokens=%d want %d", request.MaxTokens, tt.want)
			}
		})
	}
}

func TestTaskTokenBudgetPausesAndCreatesAlertAtLimit(t *testing.T) {
	m, err := NewManager(t.TempDir(), "")
	if err != nil {
		t.Skipf("postgres unavailable (%v) — skipping", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	s := &Server{
		m: m, engine: NewEngine(m), ctx: ctx, cancel: cancel,
		chatBusy: map[string]bool{}, chatCancel: map[string]context.CancelCauseFunc{},
	}
	s.lifecycleMu.Lock()
	s.closing = true
	s.lifecycleMu.Unlock()
	defer m.Close()
	defer s.Close()

	task, err := m.CreateTaskWithOptions("token budget", "pause at limit", db.TaskCreateOptions{TokenLimit: 5})
	if err != nil {
		t.Fatal(err)
	}
	taskID, err := strconv.ParseInt(task.ID, 10, 64)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if _, err := m.pg.Exec(`DELETE FROM notification_events WHERE snapshot->>'task_id'=$1`, task.ID); err != nil {
			t.Errorf("delete task notification: %v", err)
		}
		if _, err := m.pg.Exec(`DELETE FROM llm_usage WHERE task_id=$1`, task.ID); err != nil {
			t.Errorf("delete task usage: %v", err)
		}
		if err := m.pg.DeleteTask(taskID); err != nil {
			t.Errorf("delete task: %v", err)
		}
	}()

	for _, usage := range []*db.LLMUsage{
		{TaskID: task.ID, ExplorationID: task.ExpID, InputTokens: 2, OutputTokens: 2, CacheRead: 2, Status: "ok"},
		{TaskID: task.ID, ExplorationID: task.ExpID, InputTokens: 1, CacheRead: 1, Status: "ok"},
	} {
		if err := m.pg.InsertLLMUsage(usage); err != nil {
			t.Fatal(err)
		}
		if total, err := m.pg.TaskLLMTokenTotal(task.ID); err != nil {
			t.Fatal(err)
		} else if usage.OutputTokens == 2 && total >= task.TokenLimit {
			t.Fatalf("cache tokens were counted twice: total=%d limit=%d task=%d", total, task.TokenLimit, taskID)
		}
		s.taskTokenUsageRecorded(task.ID, nil)
	}

	current, exists := m.Task(task.ID)
	if !exists || !current.lifecycleSnapshot().Paused {
		t.Fatalf("task was not paused at token limit: task=%+v", current)
	}
	var eventKind, summary string
	if err := m.pg.QueryRow(`SELECT kind, snapshot->>'summary' FROM notification_events
WHERE snapshot->>'task_id'=$1 ORDER BY id DESC LIMIT 1`, task.ID).Scan(&eventKind, &summary); err != nil {
		t.Fatalf("read token-limit notification: %v", err)
	}
	if eventKind != notify.EventTaskLLMError || summary == "" {
		t.Fatalf("unexpected task notification: kind=%q summary=%q", eventKind, summary)
	}
}
