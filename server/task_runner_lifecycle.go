package server

import (
	"context"
	"errors"
	"fmt"
	"log"
	"strconv"
	"time"

	"github.com/wpsec/ARTEX-local/agent"
	"github.com/wpsec/ARTEX-local/db"
	"github.com/wpsec/ARTEX-local/runner"
)

const taskRunnerCloseTimeout = 5 * time.Second

type taskRunnerSnapshot struct {
	observedAt            time.Time
	active                map[int64]struct{}
	paused                map[int64]struct{}
	deploymentMemoryBytes *uint64
}

func (s *Server) observeTaskRunners(metrics runner.SandboxMetrics, observedAt time.Time) {
	active := make(map[int64]struct{}, len(metrics.Tasks))
	paused := make(map[int64]struct{}, len(metrics.Tasks))
	for _, metric := range metrics.Tasks {
		if metric.DestroyedAt == nil {
			active[metric.TaskID] = struct{}{}
			if metric.Paused {
				paused[metric.TaskID] = struct{}{}
			}
		}
	}
	s.taskRunners.Store(&taskRunnerSnapshot{
		observedAt: observedAt, active: active, paused: paused, deploymentMemoryBytes: metrics.DeploymentMemoryBytes,
	})
}

func (s *Server) taskRunnerSnapshotAt(now time.Time) *taskRunnerSnapshot {
	if s == nil {
		return nil
	}
	snapshot := s.taskRunners.Load()
	if snapshot == nil {
		return nil
	}
	age := now.Sub(snapshot.observedAt)
	if age < 0 || age > 2*sandboxMetricsPollInterval {
		return nil
	}
	return snapshot
}

func (s *Server) taskRunnerExists(taskID int64, now time.Time) bool {
	snapshot := s.taskRunnerSnapshotAt(now)
	if snapshot == nil {
		return false
	}
	_, ok := snapshot.active[taskID]
	return ok
}

func taskRunnerUnfrozen(exists, frozen bool) bool {
	return exists && !frozen
}

func (s *Server) taskRunnerFrozen(taskID int64, now time.Time) bool {
	snapshot := s.taskRunnerSnapshotAt(now)
	if snapshot == nil {
		return false
	}
	_, ok := snapshot.paused[taskID]
	return ok
}

func taskRunnerPaused(status string, active, frozen bool, sandboxError string) bool {
	return status == "paused" && active && frozen && sandboxError == ""
}

func taskRunnerReleaseExpected(task *Task, commandRunner agent.WorkerCommandRunner) bool {
	if task == nil {
		return false
	}
	_, hasCauseAwareCloser := commandRunner.(agent.TaskCommandCloserWithCause)
	_, hasCloser := commandRunner.(agent.TaskCommandCloser)
	return task.AntiHoneypotEnabled || hasCauseAwareCloser || hasCloser || agent.IsDedicatedWorkerCommandRunner(commandRunner)
}

func stoppedTaskStatus(status string, requiresSandbox bool, released, runnerExists bool) string {
	if status == "stopped" && (runnerExists || (requiresSandbox && !released)) {
		return "stopping"
	}
	return status
}

func (s *Server) applyTaskRunnerLifecycle(dto *TaskDTO, task *Task, now time.Time) {
	if s == nil || dto == nil || task == nil {
		return
	}
	taskID, err := strconv.ParseInt(task.ID, 10, 64)
	if err != nil || taskID <= 0 {
		return
	}

	runnerExists := s.taskRunnerExists(taskID, now)
	requiresSandbox := taskRunnerReleaseExpected(task, s.workerCommandRunner)
	if dto.Status == "paused" || dto.Status == "sandbox_lifecycle_error" ||
		dto.Status == "stopping" || (dto.Status == "stopped" && (requiresSandbox || runnerExists)) {
		if s.m != nil {
			if pg := s.m.PG(); pg != nil {
				released, queryErr := pg.TaskSandboxRunnerReleased(taskID)
				if queryErr != nil {
					log.Printf("[tasks] runner lifecycle task=%s: %v", task.ID, queryErr)
				} else {
					dto.RunnerReleased = released
				}
			}
		}
	}
	if runnerExists {
		// A newer live Supervisor snapshot takes precedence over an older release marker.
		dto.RunnerReleased = false
	}
	dto.Status = stoppedTaskStatus(dto.Status, requiresSandbox, dto.RunnerReleased, runnerExists)
	dto.RunnerExists = !isTerminalStatus(dto.Status) && !dto.RunnerReleased && runnerExists
	frozen := s.taskRunnerFrozen(taskID, now)
	dto.RunnerActive = taskRunnerUnfrozen(dto.RunnerExists, frozen)
	dto.RunnerPaused = taskRunnerPaused(dto.Status, dto.RunnerExists, frozen, dto.SandboxError)
}

// closeTaskRunner releases a task-owned Runner synchronously so an operator can
// retry a failed explicit stop instead of assuming the execution boundary ended.
func (s *Server) closeTaskRunner(ctx context.Context, taskID int64, cause string) error {
	if s == nil || taskID <= 0 {
		return nil
	}
	if s.workerCommandRunner == nil {
		if s.taskRunnerExists(taskID, time.Now()) {
			return errors.New("Runner is active but the Sandbox Supervisor is unavailable")
		}
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, taskRunnerCloseTimeout)
	defer cancel()
	if closer, ok := s.workerCommandRunner.(agent.TaskCommandCloserWithCause); ok {
		return closer.CloseTaskWithCause(ctx, taskID, cause)
	}
	if closer, ok := s.workerCommandRunner.(agent.TaskCommandCloser); ok {
		return closer.CloseTask(ctx, taskID)
	}
	if agent.IsDedicatedWorkerCommandRunner(s.workerCommandRunner) {
		return errors.New("dedicated Runner does not support sandbox release")
	}
	if s.taskRunnerExists(taskID, time.Now()) {
		return errors.New("Runner is active but the command runner has no sandbox release control")
	}
	return nil
}

// 蜜罐隔离任务从旧配置恢复时，不能把兼容 Runner 的空操作视为生命周期确认。
func (s *Server) requireDedicatedSandboxLifecycle(task *Task, state string) error {
	if task == nil || !task.AntiHoneypotEnabled || (s != nil && agent.IsDedicatedWorkerCommandRunner(s.workerCommandRunner)) {
		return nil
	}
	return fmt.Errorf("蜜罐对抗任务未配置专用 Worker Runner，无法确认沙箱已%s", state)
}

func (s *Server) closeTaskRunnerForTask(ctx context.Context, task *Task, taskID int64, cause string) error {
	if err := s.requireDedicatedSandboxLifecycle(task, "释放"); err != nil {
		return err
	}
	return s.closeTaskRunner(ctx, taskID, cause)
}

func (s *Server) pauseTaskRunner(ctx context.Context, taskID int64) error {
	if s == nil || taskID <= 0 || s.workerCommandRunner == nil {
		return nil
	}
	pauser, ok := s.workerCommandRunner.(agent.TaskCommandPauser)
	if !ok {
		if agent.IsDedicatedWorkerCommandRunner(s.workerCommandRunner) {
			return errors.New("dedicated Runner does not support sandbox pause")
		}
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, taskRunnerCloseTimeout)
	defer cancel()
	if err := pauser.PauseTask(ctx, taskID); err != nil {
		return fmt.Errorf("pause task sandbox: %w", err)
	}
	return nil
}

func (s *Server) pauseTaskSandbox(ctx context.Context, task *Task) error {
	if task == nil {
		return nil
	}
	if err := s.requireDedicatedSandboxLifecycle(task, "冻结"); err != nil {
		setTaskSandboxError(task, err)
		return err
	}
	if s == nil || s.workerCommandRunner == nil {
		var err error
		if task.AntiHoneypotEnabled {
			err = errors.New("Sandbox Supervisor 不可用，无法确认沙箱已冻结")
		}
		setTaskSandboxError(task, err)
		return err
	}
	taskID, err := strconv.ParseInt(task.ID, 10, 64)
	if err != nil || taskID <= 0 {
		err = fmt.Errorf("invalid task id for sandbox pause")
	} else {
		err = s.pauseTaskRunner(ctx, taskID)
	}
	if err == nil {
		s.refreshTaskRunnerSnapshot(ctx)
	}
	setTaskSandboxError(task, err)
	return err
}

func (s *Server) resumeTaskRunner(ctx context.Context, taskID int64) error {
	if s == nil || taskID <= 0 || s.workerCommandRunner == nil {
		return nil
	}
	resumer, ok := s.workerCommandRunner.(agent.TaskCommandResumer)
	if !ok {
		if agent.IsDedicatedWorkerCommandRunner(s.workerCommandRunner) {
			return errors.New("dedicated Runner does not support sandbox resume")
		}
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, taskRunnerCloseTimeout)
	defer cancel()
	if err := resumer.ResumeTask(ctx, taskID); err != nil {
		return fmt.Errorf("resume task sandbox: %w", err)
	}
	return nil
}

func (s *Server) resumeTaskSandbox(ctx context.Context, task *Task) error {
	if task == nil {
		return nil
	}
	if err := s.requireDedicatedSandboxLifecycle(task, "恢复"); err != nil {
		setTaskSandboxError(task, err)
		return err
	}
	if s == nil || s.workerCommandRunner == nil {
		var err error
		if task.AntiHoneypotEnabled {
			err = errors.New("Sandbox Supervisor 不可用，无法确认沙箱已恢复")
		}
		setTaskSandboxError(task, err)
		return err
	}
	taskID, err := strconv.ParseInt(task.ID, 10, 64)
	if err != nil || taskID <= 0 {
		err = fmt.Errorf("invalid task id for sandbox resume")
	} else {
		err = s.resumeTaskRunner(ctx, taskID)
	}
	if err == nil {
		s.refreshTaskRunnerSnapshot(ctx)
	}
	setTaskSandboxError(task, err)
	return err
}

func (s *Server) refreshTaskRunnerSnapshot(parent context.Context) {
	if s == nil {
		return
	}
	provider, ok := s.workerCommandRunner.(agent.DedicatedWorkerRunnerMetrics)
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(parent, 2*time.Second)
	defer cancel()
	metrics, err := provider.SandboxMetrics(ctx)
	if err != nil {
		log.Printf("[sandbox] 刷新 Runner 生命周期状态失败: %v", err)
		return
	}
	s.observeTaskRunners(metrics, time.Now())
}

func setTaskSandboxError(task *Task, err error) {
	if task == nil {
		return
	}
	task.updateLifecycle(func(state *taskLifecycleState) {
		if err != nil {
			state.SandboxError = err.Error()
		} else {
			state.SandboxError = ""
		}
	})
}

func (s *Server) confirmIntegrityRunnerRelease(taskID int64) error {
	if s == nil || s.m == nil || s.m.PG() == nil || s.engine == nil || s.engine.runnerTaskClose == nil {
		return errors.New("Sandbox Supervisor 无法确认完整性告警后的 Runner 回收")
	}
	ctx, cancel := context.WithTimeout(context.Background(), taskRunnerCloseTimeout)
	defer cancel()
	if err := s.engine.runnerTaskClose(taskID, runner.TaskDestructionCauseHoneypotDetected); err != nil {
		return fmt.Errorf("回收完整性异常的 Runner 失败: %w", err)
	}
	if err := s.m.PG().SetTaskSandboxRunnerReleasedContext(ctx, taskID, true); err != nil {
		return err
	}
	if _, err := s.m.PG().AppendTaskSecurityEventContext(ctx, db.TaskSecurityEventInput{
		TaskID: taskID, Source: "worker_runner", EventType: "runner_integrity_released",
		Severity: "info", Detail: "classification=runner_cleanup_confirmed",
	}); err != nil {
		return fmt.Errorf("记录 Runner 完整性回收确认失败: %w", err)
	}
	return nil
}
