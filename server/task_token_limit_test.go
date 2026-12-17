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

func TestTaskTokenBudgetUsesOnlyRecordedUsageAndKeepsRequestUnchanged(t *testing.T) {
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
		System: []string{"system prompt"}, Messages: []llm.Message{llm.UserText(strings.Repeat("request text ", 4096))},
		MaxTokens: 512,
	}
	task, err := m.CreateTaskWithOptions("token budget accounting", "count only recorded usage", db.TaskCreateOptions{TokenLimit: 1})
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
	if err != nil || release == nil {
		t.Fatalf("admission release=%v err=%v, want call admitted below the actual-use limit", release != nil, err)
	}
	release()
	if request.MaxTokens != 512 {
		t.Fatalf("admission changed the request: MaxTokens=%d", request.MaxTokens)
	}
	if err := m.pg.InsertLLMUsage(&db.LLMUsage{TaskID: task.ID, ExplorationID: task.ExpID, InputTokens: 3, OutputTokens: 2, Status: "ok"}); err != nil {
		t.Fatal(err)
	}
	s.taskTokenUsageRecorded(task.ID, nil)
	current, exists := m.Task(task.ID)
	if !exists || !current.lifecycleSnapshot().Paused {
		t.Fatalf("task was not paused after actual usage exceeded the limit: task=%+v", current)
	}
	if total, err := m.pg.TaskLLMTokenTotal(task.ID); err != nil || total != 5 {
		t.Fatalf("actual usage total=%d err=%v, want 5", total, err)
	}
}

func TestTaskTokenBudgetPausesAndCreatesAlertAtLimit(t *testing.T) {
	m, err := NewManager(t.TempDir(), "")
	if err != nil {
		t.Skipf("postgres unavailable (%v) — skipping", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	runnerLifecycle := &taskRunnerLifecycleFake{}
	s := &Server{
		m: m, engine: NewEngine(m), ctx: ctx, cancel: cancel,
		chatBusy: map[string]bool{}, chatCancel: map[string]context.CancelCauseFunc{},
		workerCommandRunner: &dedicatedTaskRunnerLifecycleFake{taskRunnerLifecycleFake: runnerLifecycle},
	}
	s.lifecycleMu.Lock()
	s.closing = true
	s.lifecycleMu.Unlock()
	defer m.Close()
	defer s.Close()

	previous := m.AntiHoneypotEnabled()
	if err := m.pg.SetBool(settingAntiHoneypotEnabled, true); err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := m.pg.SetBool(settingAntiHoneypotEnabled, previous); err != nil {
			t.Errorf("恢复测试前的隔离设置失败: %v", err)
		}
	}()
	antiHoneypotEnabled := true
	task, err := m.CreateTaskWithOptions("token budget", "pause at limit", db.TaskCreateOptions{
		TokenLimit: 5, AntiHoneypotEnabledOverride: &antiHoneypotEnabled,
	})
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
	if runnerLifecycle.pausedTaskID != taskID {
		t.Fatalf("sandbox runner pause task id=%d, want %d", runnerLifecycle.pausedTaskID, taskID)
	}
	if got := current.lifecycleSnapshot().SandboxError; got != "" {
		t.Fatalf("successful sandbox pause retained lifecycle error %q", got)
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

func TestTaskTokenBudgetRestoreWithoutLedger(t *testing.T) {
	s := &Server{m: &Manager{}}
	for _, status := range []string{"running", "stopping", "stopped", "done", "failed", "timeout"} {
		task := &Task{ID: "17", TokenLimit: 10, Status: status, Queued: true, QueuedAt: 42}
		s.restoreTaskTokenBudgets([]*Task{task})
		state := task.lifecycleSnapshot()
		if status == "running" {
			if !state.Paused || state.Queued || state.QueuedAt != 0 {
				t.Fatal("用量无法核实时应在本地暂停并退出队列")
			}
		} else if state.Paused || !state.Queued || state.QueuedAt != 42 {
			t.Errorf("重启核账不应改变 %s 任务状态", status)
		}
	}
}

func TestTaskTokenBudgetReconcilesRecordedUsageOnRestart(t *testing.T) {
	dir := t.TempDir()
	m, err := NewManager(dir, "")
	if err != nil {
		t.Skipf("postgres unavailable (%v) — skipping", err)
	}
	defer m.Close()

	// 模拟用量已经提交，但进程尚未来得及执行记账回调。
	cases := []struct {
		name      string
		limit     int64
		queued    bool
		wantPause bool
		id        string
	}{
		{name: "刚好触顶", limit: 5, wantPause: true},
		{name: "排队期间超额", limit: 4, queued: true, wantPause: true},
		{name: "还有一个 Token", limit: 6, queued: true},
		{name: "不限额", queued: true},
	}
	for i := range cases {
		tc := &cases[i]
		task, err := m.pg.CreateTaskWithOptions(tc.name, "重启核账", db.TaskCreateOptions{TokenLimit: tc.limit})
		if err != nil {
			t.Fatal(err)
		}
		tc.id = strconv.FormatInt(task.ID, 10)
		defer func() {
			if _, err := m.pg.Exec(`DELETE FROM notification_events WHERE snapshot->>'task_id'=$1`, tc.id); err != nil {
				t.Errorf("清理测试通知失败: %v", err)
			}
			if _, err := m.pg.Exec(`DELETE FROM llm_usage WHERE task_id=$1`, tc.id); err != nil {
				t.Errorf("清理测试用量失败: %v", err)
			}
			if err := m.pg.DeleteTask(task.ID); err != nil {
				t.Errorf("清理测试任务失败: %v", err)
			}
		}()
		if tc.queued {
			if err := m.pg.Enqueue(task.ID, "bootstrap"); err != nil {
				t.Fatal(err)
			}
		}
		if err := m.pg.InsertLLMUsage(&db.LLMUsage{TaskID: tc.id, ExplorationID: task.ExplorationID,
			InputTokens: 3, OutputTokens: 2, CacheRead: 2, Status: "ok"}); err != nil {
			t.Fatal(err)
		}
	}

	for attempt := 1; attempt <= 2; attempt++ {
		t.Run("启动"+strconv.Itoa(attempt), func(t *testing.T) {
			reloaded, err := NewManager(dir, "")
			if err != nil {
				t.Fatal(err)
			}
			defer reloaded.Close()
			s := newAdmissionTestServer(t, reloaded, func(*Task) bool { return false })
			defer s.Close()
			s.restoreTaskRuntimes()
			for _, tc := range cases {
				task, ok := reloaded.Task(tc.id)
				if !ok {
					t.Fatalf("%s 未加载", tc.name)
				}
				state := task.lifecycleSnapshot()
				wantQueued := tc.queued && !tc.wantPause
				if state.Paused != tc.wantPause || state.Queued != wantQueued || !s.engine.IsPaused(tc.id) {
					t.Errorf("%s 恢复后 paused=%t queued=%t enginePaused=%t", tc.name, state.Paused, state.Queued, s.engine.IsPaused(tc.id))
				}
				var events int
				if err := m.pg.QueryRow(`SELECT count(*) FROM notification_events
					WHERE snapshot->>'task_id'=$1 AND snapshot->>'llm_error_kind'='token_limit_reached'`, tc.id).Scan(&events); err != nil {
					t.Fatal(err)
				}
				if tc.wantPause && events != 1 || !tc.wantPause && events != 0 {
					t.Errorf("%s 触顶事件数为 %d", tc.name, events)
				}
			}
		})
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
		`{"expected_token_limit":1000,"token_limit":1100}`,
		`{"expected_token_limit":1000,"token_limit":9007199254740992}`,
	} {
		if res := request(http.MethodPut, path, body); res.Code != http.StatusBadRequest {
			t.Fatalf("非法调整返回 %d", res.Code)
		}
	}
	if res := request(http.MethodPut, path, `{"expected_token_limit":1000,"token_limit":1101}`); res.Code != http.StatusOK {
		t.Fatalf("刚好高于实际用量的上限调整返回 %d", res.Code)
	}
	id, err := parseTaskID(task.ID)
	if err != nil {
		t.Fatal(err)
	}
	// 另一个写入者已经改变持久化状态，本进程的任务快照还未刷新。
	if err := s.m.pg.SetStatus(id, "done"); err != nil {
		t.Fatal(err)
	}
	stale := `{"expected_token_limit":1101,"token_limit":2500}`
	if res := request(http.MethodPut, path, stale); res.Code != http.StatusConflict {
		t.Fatalf("过期调整返回 %d", res.Code)
	}
	stored, err := s.m.pg.GetTask(id)
	if err != nil || stored == nil || stored.TokenLimit != 1101 || task.currentTokenLimit() != 1101 {
		t.Fatalf("调额失败后原上限应保留: %v", err)
	}
}
