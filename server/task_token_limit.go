package server

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net/http"
	"sync"
	"time"

	"github.com/Autumn-27/norma/llm"
	"github.com/wpsec/ARTEX-local/agent"
	"github.com/wpsec/ARTEX-local/db"
	"github.com/wpsec/ARTEX-local/sidequestion"
)

const (
	minTaskTokenReserve    = 256
	maxTaskLLMOutputTokens = 8192
	maxExactTaskTokens     = 1<<53 - 1
)

var (
	errTaskTokenLimitReached       = errors.New("任务 Token 上限已达到，任务已自动暂停")
	errTaskTokenUsageUnavailable   = errors.New("无法确认任务 Token 用量，任务已暂停")
	errTaskTokenBudgetInsufficient = errors.New("剩余 Token 预算不足以容纳下一次请求，任务已自动暂停")
)

func (t *Task) currentTokenLimit() int64 {
	t.lifecycleMu.RLock()
	defer t.lifecycleMu.RUnlock()
	return t.TokenLimit
}

func validTaskTokenLimit(limit int64) bool {
	return limit >= 0 && limit <= maxExactTaskTokens
}

func isTaskTokenBudgetError(err error) bool {
	return errors.Is(err, errTaskTokenLimitReached) ||
		errors.Is(err, errTaskTokenBudgetInsufficient) ||
		errors.Is(err, errTaskTokenUsageUnavailable)
}

// Waiters retain the entry so one task cannot split across separate gates.
type taskTokenGateEntry struct {
	slot chan struct{}
	refs int
}

func (s *Server) admitTaskTokenCall(ctx context.Context, taskID string, request *llm.CompletionRequest) (func(), error) {
	task, exists := s.m.Task(taskID)
	if !exists || task.currentTokenLimit() <= 0 {
		return nil, nil
	}

	release, err := s.acquireTaskTokenGate(ctx, taskID)
	if err != nil {
		return nil, err
	}
	remaining, enabled, err := s.taskTokenBudgetRemaining(taskID)
	if err != nil {
		release()
		return nil, err
	}
	if enabled {
		if !fitTaskLLMRequestToTokenBudget(request, remaining) {
			used := task.currentTokenLimit() - remaining
			if used < 0 {
				used = 0
			}
			s.pauseTaskForTokenLimit(task, "token_budget_insufficient", used)
			release()
			return nil, errTaskTokenBudgetInsufficient
		}
	}
	return release, nil
}

func (s *Server) admitTaskTokenCallWithReservation(ctx context.Context, taskID string, request *llm.CompletionRequest) (int64, func(), error) {
	task, exists := s.m.Task(taskID)
	if !exists || task.currentTokenLimit() <= 0 {
		return 0, nil, nil
	}
	release, err := s.acquireTaskTokenGate(ctx, taskID)
	if err != nil {
		return 0, nil, err
	}
	remaining, enabled, err := s.taskTokenBudgetRemaining(taskID)
	if err != nil {
		release()
		return 0, nil, err
	}
	if !enabled {
		return 0, release, nil
	}
	if !fitTaskLLMRequestToTokenBudget(request, remaining) {
		used := task.currentTokenLimit() - remaining
		if used < 0 {
			used = 0
		}
		s.pauseTaskForTokenLimit(task, "token_budget_insufficient", used)
		release()
		return 0, nil, errTaskTokenBudgetInsufficient
	}
	if s.m.pg == nil {
		s.pauseTaskForTokenLimit(task, "token_usage_unavailable", 0)
		release()
		return 0, nil, errTaskTokenUsageUnavailable
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	reservationTokens := taskLLMRequestTokenReservation(request)
	reservationID, err := s.m.pg.BeginTaskLLMUsageReservation(ctx, taskID, reservationTokens)
	if err != nil {
		s.pauseTaskForTokenLimit(task, "token_usage_unavailable", 0)
		release()
		return 0, nil, errTaskTokenUsageUnavailable
	}
	return reservationID, release, nil
}

func fitTaskLLMRequestToTokenBudget(request *llm.CompletionRequest, remaining int64) bool {
	if request == nil || remaining <= 0 {
		return false
	}
	inputReserve := taskLLMInputTokenReserve(request)
	if inputReserve >= remaining {
		return false
	}
	remaining -= inputReserve
	maxInt := int64(^uint(0) >> 1)
	if remaining > maxInt {
		remaining = maxInt
	}
	limit := int(remaining)
	if request.MaxTokens <= 0 {
		request.MaxTokens = limit
		if request.MaxTokens > maxTaskLLMOutputTokens {
			request.MaxTokens = maxTaskLLMOutputTokens
		}
	} else if request.MaxTokens > limit {
		request.MaxTokens = limit
	}
	return request.MaxTokens > 0
}

func taskLLMRequestTokenReservation(request *llm.CompletionRequest) int64 {
	if request == nil || request.MaxTokens <= 0 {
		return 0
	}
	inputReserve := taskLLMInputTokenReserve(request)
	outputReserve := int64(request.MaxTokens)
	maxInt64 := int64(^uint64(0) >> 1)
	if inputReserve > maxInt64-outputReserve {
		return maxInt64
	}
	return inputReserve + outputReserve
}

func taskLLMInputTokenReserve(request *llm.CompletionRequest) int64 {
	if request == nil {
		return 0
	}
	estimated := int64(sidequestion.EstimateInputTokens(*request))
	if estimated < 0 {
		return int64(^uint64(0) >> 1)
	}
	margin := estimated / 4
	if margin < minTaskTokenReserve {
		margin = minTaskTokenReserve
	}
	maxInt64 := int64(^uint64(0) >> 1)
	if estimated > maxInt64-margin {
		return maxInt64
	}
	return estimated + margin
}

func (s *Server) acquireTaskTokenGate(ctx context.Context, taskID string) (func(), error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if taskID == "" {
		return nil, nil
	}

	s.taskTokenGateMu.Lock()
	if s.taskTokenGates == nil {
		s.taskTokenGates = make(map[string]*taskTokenGateEntry)
	}
	entry := s.taskTokenGates[taskID]
	if entry == nil {
		entry = &taskTokenGateEntry{slot: make(chan struct{}, 1)}
		s.taskTokenGates[taskID] = entry
	}
	entry.refs++
	s.taskTokenGateMu.Unlock()

	releaseReference := func() {
		s.taskTokenGateMu.Lock()
		entry.refs--
		if entry.refs == 0 && s.taskTokenGates[taskID] == entry {
			delete(s.taskTokenGates, taskID)
		}
		s.taskTokenGateMu.Unlock()
	}

	select {
	case <-ctx.Done():
		releaseReference()
		return nil, ctx.Err()
	case entry.slot <- struct{}{}:
		if err := ctx.Err(); err != nil {
			<-entry.slot
			releaseReference()
			return nil, err
		}
	}

	var once sync.Once
	return func() {
		once.Do(func() {
			<-entry.slot
			releaseReference()
		})
	}, nil
}

func (s *Server) taskTokenUsageRecorded(taskID string, recordErr error) {
	if err := s.checkTaskTokenBudget(taskID, recordErr); err != nil && !isTaskTokenBudgetError(err) {
		log.Printf("[task-token] task %s 检查 Token 上限失败: %v", taskID, err)
	}
}

func (s *Server) checkTaskTokenBudget(taskID string, recordErr error) error {
	t, exists := s.m.Task(taskID)
	if !exists || t.currentTokenLimit() <= 0 {
		return nil
	}
	if recordErr != nil {
		s.pauseTaskForTokenLimit(t, "token_usage_unavailable", 0)
		return errTaskTokenUsageUnavailable
	}
	_, _, err := s.taskTokenBudgetRemaining(taskID)
	return err
}

func (s *Server) taskTokenBudgetRemaining(taskID string) (int64, bool, error) {
	t, exists := s.m.Task(taskID)
	if !exists {
		return 0, false, nil
	}
	limit := t.currentTokenLimit()
	if limit <= 0 {
		return 0, false, nil
	}
	used, err := s.readTaskTokenUsage(t, limit)
	if errors.Is(err, errTaskTokenLimitReached) {
		s.pauseTaskForTokenLimit(t, "token_limit_reached", used)
		return 0, true, err
	}
	if err != nil {
		s.pauseTaskForTokenLimit(t, "token_usage_unavailable", 0)
		return 0, true, err
	}
	return limit - used, true, nil
}

func (s *Server) checkTaskResumeBudget(t *Task) error {
	limit := t.currentTokenLimit()
	if limit <= 0 {
		return nil
	}
	used, err := s.readTaskTokenUsage(t, limit)
	if err != nil {
		return err
	}
	// 更短的请求仍可能适合剩余预算，只有任何请求都无法容纳时才拒绝继续。
	if limit-used <= minTaskTokenReserve {
		return errTaskTokenBudgetInsufficient
	}
	return nil
}

// 继续任务时已持有 concMu，读账本不能再次暂停任务或触发第二次通知。
func (s *Server) readTaskTokenUsage(t *Task, limit int64) (int64, error) {
	if s.m.pg == nil {
		return 0, errTaskTokenUsageUnavailable
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	used, err := s.m.pg.TaskLLMTokenTotalContext(ctx, t.ID)
	if err != nil || used < 0 {
		return 0, errTaskTokenUsageUnavailable
	}
	if used >= limit {
		return used, errTaskTokenLimitReached
	}
	return used, nil
}

func (s *Server) pauseTaskForTokenLimit(t *Task, errorKind string, used int64) bool {
	if t == nil || s.engine.IsDeleting(t.ID) {
		return false
	}
	s.concMu.Lock()
	defer s.concMu.Unlock()
	current, exists := s.m.Task(t.ID)
	if !exists || current != t || s.engine.IsDeleting(t.ID) {
		return false
	}
	lifecycle := t.lifecycleSnapshot()
	if lifecycle.Paused || isTerminalStatus(lifecycle.Status) || (errorKind == "token_limit_reached" && used < lifecycle.TokenLimit) {
		return false
	}
	if s.m.pg == nil {
		log.Printf("[task-token] task %s 用量存储不可用，暂停状态无法持久化", t.ID)
		s.pauseTaskInMemory(t)
		return false
	}
	ctx, cancel := context.WithTimeout(s.ctx, 5*time.Second)
	defer cancel()
	changed, err := s.m.ApplyTaskTokenLimitPause(ctx, t.ID, used, lifecycle.TokenLimit, errorKind)
	if err != nil {
		log.Printf("[task-token] task %s 自动暂停持久化失败: %v", t.ID, err)
		s.pauseTaskInMemory(t)
		return false
	}
	if !changed {
		return false
	}
	s.engine.Pause(t.ID, agent.AbortLLMUnavailable)
	s.cancelTaskChat(t.ID, agent.AbortChatLLMUnavailable)
	summary := "任务 Token 用量无法确认，已自动暂停。"
	if errorKind == "token_limit_reached" {
		summary = "任务已达到 Token 上限，已自动暂停。"
	} else if errorKind == "token_budget_insufficient" {
		summary = "Token 剩余额度不足以容纳下一次请求，任务已在发出请求前自动暂停。"
	}
	s.engine.emitActivity(t, db.Activity{Worker: "system", Kind: "text", IsError: true, Summary: summary})
	s.goBackground(s.reconcileConcurrency)
	return true
}

func (s *Server) pauseTaskInMemory(t *Task) {
	t.updateLifecycle(func(state *taskLifecycleState) {
		state.Paused = true
		state.Queued = false
		state.QueuedAt = 0
	})
	if s.engine != nil {
		s.engine.Pause(t.ID, agent.AbortLLMUnavailable)
	}
	s.cancelTaskChat(t.ID, agent.AbortChatLLMUnavailable)
}

func (s *Server) raiseTaskTokenLimit(w http.ResponseWriter, r *http.Request) {
	if s.pg(w) == nil {
		return
	}
	id := r.PathValue("id")
	taskID, err := parseTaskID(id)
	if err != nil {
		writeErr(w, http.StatusBadRequest, "无效的任务编号")
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 4096)
	var req struct {
		Expected int64 `json:"expected_token_limit"`
		Limit    int64 `json:"token_limit"`
	}
	if err := decode(r, &req); err != nil || req.Expected <= 0 || req.Limit <= req.Expected || req.Limit > maxExactTaskTokens {
		writeErr(w, http.StatusBadRequest, "请填写高于当前上限的有效 Token 总额度")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	// 模型请求在持有任务额度锁时可能因超额而获取 concMu，修改额度必须保持相同的加锁顺序。
	release, err := s.acquireTaskTokenGate(ctx, id)
	if err != nil {
		writeErr(w, http.StatusConflict, "任务仍在结算用量，请稍后重试")
		return
	}
	defer release()
	if code, message := s.savePausedTaskTokenLimit(ctx, id, taskID, req.Expected, req.Limit); code != http.StatusOK {
		writeErr(w, code, message)
		return
	}
	writeJSON(w, http.StatusOK, map[string]int64{"token_limit": req.Limit})
}

func (s *Server) savePausedTaskTokenLimit(ctx context.Context, id string, taskID, expected, limit int64) (int, string) {
	s.concMu.Lock()
	defer s.concMu.Unlock()
	task, ok := s.m.Task(id)
	if !ok || s.engine.IsDeleting(id) {
		return http.StatusNotFound, "任务不存在或已删除"
	}
	s.m.taskStateMu.Lock()
	defer s.m.taskStateMu.Unlock()
	state := task.lifecycleSnapshot()
	if !state.Paused || isTerminalStatus(state.Status) || state.TokenLimit != expected {
		return http.StatusConflict, "任务状态或上限已变更，请刷新后重试"
	}
	used, err := s.m.pg.TaskLLMTokenTotalContext(ctx, id)
	if err != nil || used < 0 {
		return http.StatusServiceUnavailable, "无法读取任务用量，请稍后重试"
	}
	if limit-used <= minTaskTokenReserve {
		return http.StatusBadRequest, fmt.Sprintf("新上限需覆盖已用量，并至少留出 %d 个 Token", minTaskTokenReserve+1)
	}
	changed, err := s.m.pg.RaisePausedTaskTokenLimit(ctx, taskID, expected, limit)
	if err != nil {
		log.Printf("[task] task_id=%s 保存 Token 上限失败 %v", id, err)
		return http.StatusInternalServerError, "保存 Token 上限失败"
	}
	if !changed {
		return http.StatusConflict, "任务状态或上限已变更，请刷新后重试"
	}
	task.updateLifecycle(func(state *taskLifecycleState) {
		state.TokenLimit = limit
	})
	return http.StatusOK, ""
}
