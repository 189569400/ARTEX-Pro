package server

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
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

func TestValidTaskTokenLimitMatchesJavaScriptIntegerRange(t *testing.T) {
	tests := []struct {
		name  string
		limit int64
		want  bool
	}{
		{name: "unlimited", limit: 0, want: true},
		{name: "positive", limit: 1, want: true},
		{name: "maximum exact integer", limit: maxExactTaskTokens, want: true},
		{name: "negative", limit: -1, want: false},
		{name: "above maximum exact integer", limit: maxExactTaskTokens + 1, want: false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := validTaskTokenLimit(tt.limit); got != tt.want {
				t.Fatalf("validTaskTokenLimit(%d)=%t want %t", tt.limit, got, tt.want)
			}
		})
	}
}

func TestFitTaskLLMRequestToTokenBudget(t *testing.T) {
	t.Parallel()
	baseRequest := llm.CompletionRequest{
		System:   []string{"system instruction"},
		Messages: []llm.Message{llm.UserText(strings.Repeat("request content ", 40))},
	}
	inputReserve := taskLLMInputTokenReserve(&baseRequest)
	if inputReserve <= 0 {
		t.Fatalf("input reserve=%d, want positive estimate plus safety margin", inputReserve)
	}
	tests := []struct {
		name       string
		configured int
		remaining  int64 // total remaining budget, including this request's estimated input
		want       int
		fits       bool
	}{
		{name: "unset cap uses budget after reserving input", remaining: inputReserve + 900, want: 900, fits: true},
		{name: "unset cap is bounded for a large budget", remaining: inputReserve + 20000, want: maxTaskLLMOutputTokens, fits: true},
		{name: "larger cap is reduced after reserving input", configured: 4096, remaining: inputReserve + 1200, want: 1200, fits: true},
		{name: "smaller cap is retained", configured: 256, remaining: inputReserve + 1200, want: 256, fits: true},
		{name: "input estimate leaves no output budget", configured: 256, remaining: inputReserve, want: 256, fits: false},
		{name: "zero remaining rejects request", configured: 256, want: 256, fits: false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			request := baseRequest
			request.MaxTokens = tt.configured
			fits := fitTaskLLMRequestToTokenBudget(&request, tt.remaining)
			if fits != tt.fits {
				t.Fatalf("request fits=%t want %t", fits, tt.fits)
			}
			if request.MaxTokens != tt.want {
				t.Fatalf("MaxTokens=%d want %d", request.MaxTokens, tt.want)
			}
		})
	}
}

func TestTaskLLMRequestTokenReservationUsesInputAndOutputBounds(t *testing.T) {
	request := llm.CompletionRequest{
		System:   []string{"system instruction"},
		Messages: []llm.Message{llm.UserText(strings.Repeat("request content ", 40))},
	}
	inputReserve := taskLLMInputTokenReserve(&request)
	request.MaxTokens = maxTaskLLMOutputTokens

	if got, want := taskLLMRequestTokenReservation(&request), inputReserve+maxTaskLLMOutputTokens; got != want {
		t.Fatalf("reservation=%d want input reserve plus output cap %d", got, want)
	}
}

func TestTaskTokenBudgetPausesBeforeRequestWhenInputCannotFit(t *testing.T) {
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

	request := llm.CompletionRequest{
		System: []string{"system prompt"}, Messages: []llm.Message{llm.UserText(strings.Repeat("request text ", 32))},
		MaxTokens: 512,
	}
	inputReserve := taskLLMInputTokenReserve(&request)
	task, err := m.CreateTaskWithOptions("token budget preflight", "pause before an input cannot fit", db.TaskCreateOptions{TokenLimit: inputReserve})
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

	release, err := s.admitTaskTokenCall(ctx, task.ID, &request)
	if !errors.Is(err, errTaskTokenBudgetInsufficient) || release != nil {
		t.Fatalf("admission release=%v err=%v, want preflight pause", release != nil, err)
	}
	if request.MaxTokens != 512 {
		t.Fatalf("rejected request was modified: MaxTokens=%d", request.MaxTokens)
	}
	current, exists := m.Task(task.ID)
	if !exists || !current.lifecycleSnapshot().Paused {
		t.Fatalf("task was not paused before the request: task=%+v", current)
	}
	var summary string
	if err := m.pg.QueryRow(`SELECT snapshot->>'summary' FROM notification_events WHERE snapshot->>'task_id'=$1 ORDER BY id DESC LIMIT 1`, task.ID).Scan(&summary); err != nil {
		t.Fatalf("read preflight notification: %v", err)
	}
	if !strings.Contains(summary, "发出请求前") {
		t.Fatalf("notification does not explain that the provider call was withheld: %q", summary)
	}
	var usageRows int
	if err := m.pg.QueryRow(`SELECT count(*) FROM llm_usage WHERE task_id=$1`, task.ID).Scan(&usageRows); err != nil {
		t.Fatalf("read task usage: %v", err)
	}
	if usageRows != 0 {
		t.Fatalf("provider usage was recorded despite preflight rejection: rows=%d", usageRows)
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

	req := httptest.NewRequest(http.MethodPut, "/", strings.NewReader(`{"revision":0,"window":{"end":"08:00","time_zone":"UTC"}}`))
	req.SetPathValue("id", task.ID)
	response := httptest.NewRecorder()
	s.updateTaskRunWindow(response, req)
	if response.Code != http.StatusOK || !task.lifecycleSnapshot().Paused || task.windowSnapshot().revision != 1 {
		t.Fatalf("调整定时安排应保存新版本并保留额度暂停，状态码 %d", response.Code)
	}
	persisted, err := m.pg.GetTask(taskID)
	if err != nil || persisted == nil || !persisted.Paused {
		t.Fatalf("更新定时安排后数据库应保留暂停状态: %v", err)
	}
}

func TestRaisePausedTaskTokenLimitRejectsInvalidOrStaleChanges(t *testing.T) {
	s, _, request := trafficEvidenceServer(t)
	task, err := s.m.CreateTaskWithOptions("额度调整", "保留进度", db.TaskCreateOptions{TokenLimit: 1000})
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if _, err := s.m.DeleteTask(task.ID, DeleteTaskOptions{}); err != nil {
			t.Errorf("清理任务失败: %v", err)
		}
	}()
	path := "/api/tasks/" + task.ID + "/token-limit"
	valid := `{"expected_token_limit":1000,"token_limit":2500}`
	if res := request(http.MethodPut, path, valid); res.Code != http.StatusConflict {
		t.Fatalf("非暂停任务调额返回 %d", res.Code)
	}
	if err := s.m.ApplyTaskPause(task.ID); err != nil {
		t.Fatal(err)
	}
	if err := s.m.pg.InsertLLMUsage(&db.LLMUsage{TaskID: task.ID, ExplorationID: task.ExpID, InputTokens: 1100, Status: "ok"}); err != nil {
		t.Fatal(err)
	}
	for _, body := range []string{
		`{"token_limit":2000}`,
		`{"expected_token_limit":1000,"token_limit":0}`,
		`{"expected_token_limit":1000,"token_limit":999}`,
		`{"expected_token_limit":1000,"token_limit":1356}`,
		`{"expected_token_limit":1000,"token_limit":9007199254740992}`,
	} {
		if res := request(http.MethodPut, path, body); res.Code != http.StatusBadRequest {
			t.Fatalf("非法调整返回 %d", res.Code)
		}
	}
	id, err := parseTaskID(task.ID)
	if err != nil {
		t.Fatal(err)
	}
	// 另一个写入者已经改变持久化状态，本进程的任务快照还未刷新。
	if err := s.m.pg.SetStatus(id, "done"); err != nil {
		t.Fatal(err)
	}
	if res := request(http.MethodPut, path, valid); res.Code != http.StatusConflict {
		t.Fatalf("过期调整返回 %d", res.Code)
	}
	stored, err := s.m.pg.GetTask(id)
	if err != nil || stored == nil || stored.TokenLimit != 1000 || task.currentTokenLimit() != 1000 {
		t.Fatalf("调额失败后原上限应保留: %v", err)
	}
}
