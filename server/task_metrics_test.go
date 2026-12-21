package server

import (
	"crypto/rand"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/wpsec/ARTEX-local/db"
	"github.com/wpsec/ARTEX-local/runner"
)

func TestTaskDetailMatchesListMetricsPostgresIntegration(t *testing.T) {
	pg := openSandboxIntegrationDB(t)
	if err := pg.EnsureLLMUsageTable(); err != nil {
		t.Fatal(err)
	}
	m := &Manager{pg: pg, tasks: make(map[string]*Task)}
	create := func(sources ...int64) *Task {
		t.Helper()
		row, err := pg.CreateTaskWithOptions("指标测试", "对照列表和详情", db.TaskCreateOptions{SourceTaskIDs: sources})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if _, err := pg.DeleteTaskCascade(row.ID, false, true); err != nil {
				t.Error(err)
			}
		})
		task := taskFromPG(row, pg.Exploration(row.ExplorationID), nil)
		m.tasks[task.ID] = task
		return task
	}
	task := create()
	id := mustTaskID(t, task.ID)
	child := create(id)
	if err := m.ApplyTaskPause(task.ID); err != nil {
		t.Fatal(err)
	}
	now := time.Now().Truncate(time.Second)
	task.runWindow = taskRunWindowState{policy: mustRunWindow(t, "08:00"), stopsAt: now.Add(-time.Minute)}
	if _, err := pg.Exec(`INSERT INTO exploration_nodes(exploration_id, kind, state) VALUES
		($1,'goal','met'), ($1,'goal','open'), ($1,'intent','running'), ($1,'intent','done')`, task.ExpID); err != nil {
		t.Fatal(err)
	}
	if _, err := pg.Exec(`INSERT INTO activity(exploration_id, kind, created_at) VALUES
		($1,'result',$2), ($1,'tool_result',$3)`, task.ExpID, now.Add(-time.Second), now); err != nil {
		t.Fatal(err)
	}
	if _, err := pg.Exec(`INSERT INTO findings(task_id, severity) VALUES
		($1,'critical'), ($1,'high'), ($1,'high'), ($1,'medium'), ($1,'low')`, id); err != nil {
		t.Fatal(err)
	}
	if err := pg.InsertLLMUsage(&db.LLMUsage{
		TaskID: task.ID, ExplorationID: task.ExpID, Status: "ok",
		InputTokens: 17, OutputTokens: 9, CacheRead: 3, CacheWrite: 2,
	}); err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		if _, err := pg.Exec(`DELETE FROM llm_usage WHERE task_id=$1`, task.ID); err != nil {
			t.Error(err)
		}
	})

	s := newAdmissionTestServer(t, m, nil)
	t.Cleanup(s.Close)
	s.observeTaskRunners(runner.SandboxMetrics{CollectedAt: now, Tasks: []runner.SandboxTaskMetric{
		{TaskID: id, Paused: true},
	}}, now)
	s.jwtKey = make([]byte, 32)
	if _, err := rand.Read(s.jwtKey); err != nil {
		t.Fatal(err)
	}
	token, err := signJWT(s.jwtKey)
	if err != nil {
		t.Fatal(err)
	}
	handler := s.Handler()
	get := func(path string, out any) {
		t.Helper()
		req := httptest.NewRequest(http.MethodGet, path, nil)
		req.Header.Set("Authorization", "Bearer "+token)
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("GET %s: HTTP %d", path, rec.Code)
		}
		if err := json.NewDecoder(rec.Body).Decode(out); err != nil {
			t.Fatal(err)
		}
	}

	check := func(wantLast int64, wantReport string) {
		t.Helper()
		var list struct {
			Tasks []TaskDTO `json:"tasks"`
		}
		get("/api/tasks", &list)
		var detail TaskDTO
		get("/api/tasks/"+task.ID, &detail)
		var listed TaskDTO
		for _, row := range list.Tasks {
			if row.ID == task.ID {
				listed = row
			}
		}
		for endpoint, dto := range map[string]TaskDTO{"list": listed, "detail": detail} {
			if dto.ID != task.ID || dto.Findings != (FindingSeverityDTO{Critical: 1, High: 2, Medium: 1, Low: 1}) ||
				dto.GoalsTotal != 2 || dto.GoalsMet != 1 || dto.InFlight != 1 || dto.LastActivity != wantLast {
				t.Errorf("%s: findings=%+v goals=%d/%d in_flight=%d last_activity=%d, want %d",
					endpoint, dto.Findings, dto.GoalsMet, dto.GoalsTotal, dto.InFlight, dto.LastActivity, wantLast)
			}
			if dto.Status != "paused" || dto.RunWindowStatus != "closed" || dto.ReportStatus != wantReport ||
				!dto.RunnerPaused || !dto.RunnerExists || dto.ArchiveBlockedBy != child.ID {
				t.Errorf("%s: status=%s window=%s report=%s frozen=%t blocker=%s",
					endpoint, dto.Status, dto.RunWindowStatus, dto.ReportStatus, dto.RunnerPaused, dto.ArchiveBlockedBy)
			}
			if dto.Tokens != (TokenTotalDTO{InputTokens: 17, OutputTokens: 9, CacheReadTokens: 3, CacheWriteTokens: 2}) {
				t.Errorf("%s: tokens=%+v", endpoint, dto.Tokens)
			}
		}
	}

	s.engine.lastAct.Store(task.ID, now.Unix()-1)
	check(now.Unix(), "writing")
	if _, err := pg.Exec(`WITH ready AS (
		UPDATE findings SET report='合成报告', report_evidence_version=evidence_version
		WHERE task_id=$1 RETURNING task_id, id, evidence_version
	)
	INSERT INTO finding_delivery_reports(task_id, finding_id, content, cvss_vector, evidence_version)
	SELECT task_id, id, '合成交付报告', '', evidence_version FROM ready`, id); err != nil {
		t.Fatal(err)
	}
	s.engine.lastAct.Store(task.ID, now.Unix()+1)
	check(now.Unix()+1, "complete")

	var empty TaskDTO
	get("/api/tasks/"+child.ID, &empty)
	if empty.ID != child.ID || empty.Findings != (FindingSeverityDTO{}) || empty.GoalsTotal != 0 ||
		empty.GoalsMet != 0 || empty.InFlight != 0 || empty.LastActivity != 0 || empty.Tokens != (TokenTotalDTO{}) {
		t.Error("未产生指标的关联任务不应继承来源任务的统计值")
	}
}
