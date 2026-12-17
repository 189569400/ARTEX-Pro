package server

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/wpsec/ARTEX-local/db"
	"github.com/wpsec/ARTEX-local/notify"
)

func tokenRecoveryChannel(t *testing.T, pg *db.DB, taskID int64) (*fakeWebhook, int64) {
	t.Helper()
	t.Setenv(notify.AllowLocalTargetsEnv, "1")
	hook := newFakeWebhook(t)
	config, err := json.Marshal(map[string]string{"webhook": hook.URL})
	if err != nil {
		t.Fatal(err)
	}
	filter, err := json.Marshal(notify.Filter{TaskIDs: []int64{taskID}})
	if err != nil {
		t.Fatal(err)
	}
	id, err := pg.SaveNotificationChannel(t.Context(), &db.NotificationChannel{
		Name: "限额暂停补存测试", Kind: notify.KindDingTalk, Config: config, Filter: filter,
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if _, err := pg.Exec("DELETE FROM notification_channels WHERE id=$1", id); err != nil {
			t.Errorf("清理临时通知渠道失败: %v", err)
		}
	})
	return hook, id
}

func TestTaskTokenPauseRecoversAfterWriteFailure(t *testing.T) {
	for _, tc := range []struct {
		name    string
		kind    string
		restore bool
	}{
		{"at_limit", "token_limit_reached", false},
		{"missing_usage", "token_usage_unavailable", false},
		{"on_startup", "token_limit_reached", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, task := newTokenPauseFixture(t)
			s.ctx, s.cancel = context.WithCancel(s.ctx)
			pg := s.m.pg
			id := mustTaskID(t, task.ID)
			hook, channel := tokenRecoveryChannel(t, pg, id)
			var recordErr error
			if tc.kind == "token_usage_unavailable" {
				recordErr = errors.New("模拟用量记录失败")
			} else if err := pg.InsertLLMUsage(&db.LLMUsage{TaskID: task.ID, ExplorationID: task.ExpID, InputTokens: 5, Status: "ok"}); err != nil {
				t.Fatal(err)
			}

			// 仅让当前测试连接拒绝写入，保留账本读取和任务状态查询。
			pg.SetMaxOpenConns(1)
			if _, err := pg.Exec("SET default_transaction_read_only = on"); err != nil {
				t.Fatal(err)
			}
			if tc.restore {
				s.restoreTaskTokenBudgets([]*Task{task})
			} else {
				s.taskTokenUsageRecorded(task.ID, recordErr)
			}
			before, err := pg.GetTask(id)
			if _, resetErr := pg.Exec("RESET default_transaction_read_only"); resetErr != nil {
				t.Fatal(resetErr)
			}
			if err != nil || before == nil || before.Paused {
				t.Fatalf("未能模拟暂停写入失败: %v", err)
			}
			if state := task.lifecycleSnapshot(); !state.Paused || state.Queued || state.TokenPauseKind != tc.kind {
				t.Fatal("写入失败后仍应立即在本地暂停并保留原因")
			}
			deadline := time.Now().Add(4 * time.Second)
			for {
				stored, err := pg.GetTask(id)
				if err != nil || stored == nil {
					t.Fatalf("查询任务失败: %v", err)
				}
				if stored.Paused && !stored.Queued && stored.TokenPauseKind == tc.kind {
					break
				}
				if time.Now().After(deadline) {
					t.Fatal("数据库恢复可写后没有自动补存暂停状态")
				}
				time.Sleep(25 * time.Millisecond)
			}
			s.taskTokenUsageRecorded(task.ID, recordErr)
			var events int
			if err := pg.QueryRow(`SELECT count(*) FROM notification_events
				WHERE snapshot->>'task_id'=$1 AND snapshot->>'llm_error_kind'=$2`, task.ID, tc.kind).Scan(&events); err != nil || events != 1 {
				t.Fatalf("自动补存后应只有一条对应原因的通知，实际 %d 条，错误 %v", events, err)
			}
			fixture := &notifyFixture{pg: pg, n: newNotifier(s)}
			for range 2 {
				fixture.deliver(t, channel, "")
			}
			if got := hook.count(); got != 1 {
				t.Fatalf("本地接收端应收到一条补发通知，实际 %d 条", got)
			}
		})
	}
}

func TestTaskTokenPauseRetryRespectsLaterChanges(t *testing.T) {
	s, task := newTokenPauseFixture(t)
	id := mustTaskID(t, task.ID)
	const kind = "token_limit_reached"
	if err := s.m.ApplyTaskPause(task.ID); err != nil {
		t.Fatal(err)
	}
	task.updateLifecycle(func(state *taskLifecycleState) { markTaskTokenPaused(state, kind) })
	if changed, err := s.m.pg.RaisePausedTaskTokenLimit(t.Context(), id, 5, 10); err != nil || !changed {
		t.Fatalf("模拟其他会话调额失败: %v", err)
	}
	if done, err := s.retryTokenPause(task, kind, 5, 5); !done || err != nil {
		t.Fatalf("过期额度的补写应结束: %v", err)
	}
	stored, err := s.m.pg.GetTask(id)
	if err != nil || stored == nil || !stored.Paused || stored.TokenLimit != 10 || stored.TokenPauseKind != "" {
		t.Fatalf("旧暂停不能覆盖数据库中的新额度: %v", err)
	}
	if err := s.m.SetTaskPaused(task.ID, false); err != nil {
		t.Fatal(err)
	}
	task.updateLifecycle(func(state *taskLifecycleState) { state.TokenLimit = 10 })
	if done, err := s.retryTokenPause(task, "token_usage_unavailable", 0, 10); !done || err != nil {
		t.Fatalf("用户已继续后旧补写应结束: %v", err)
	}
	stored, err = s.m.pg.GetTask(id)
	if err != nil || stored == nil || stored.Paused {
		t.Fatalf("旧补写不能重新暂停已继续的任务: %v", err)
	}
}

func TestTaskTokenPauseRetryPreservesReviewAfterRaise(t *testing.T) {
	s, task := newTokenPauseFixture(t)
	id := mustTaskID(t, task.ID)
	if err := s.m.ApplyTaskPause(task.ID); err != nil {
		t.Fatal(err)
	}
	const kind = "token_usage_unavailable"
	task.updateLifecycle(func(state *taskLifecycleState) { markTaskTokenPaused(state, kind) })
	if code, msg := s.savePausedTaskTokenLimit(t.Context(), task.ID, id, 5, 10); code != 200 {
		t.Fatal(msg)
	}
	if done, err := s.retryTokenPause(task, kind, 0, 5); !done || err != nil {
		t.Fatalf("调额后补存失败: %v", err)
	}
	stored, err := s.m.pg.GetTask(id)
	if err != nil || stored == nil || !stored.Paused || stored.TokenLimit != 10 || stored.TokenPauseKind != kind {
		t.Fatalf("调额后仍须保存待核对的暂停原因: %v", err)
	}
}

func TestTaskTokenPauseRetryStopsOnShutdown(t *testing.T) {
	s, task := newTokenPauseFixture(t)
	s.ctx, s.cancel = context.WithCancel(s.ctx)
	const kind = "token_usage_unavailable"
	task.updateLifecycle(func(state *taskLifecycleState) { markTaskTokenPaused(state, kind) })
	s.scheduleTokenPauseRetry(task, kind, 0, 5)
	s.Close()
	stored, err := s.m.pg.GetTask(mustTaskID(t, task.ID))
	if err != nil || stored == nil || stored.Paused {
		t.Fatalf("服务关闭应取消尚未执行的重试: %v", err)
	}
}
