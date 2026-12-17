//go:build budget_e2e

package server

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/wpsec/ARTEX-local/agent"
	"github.com/wpsec/ARTEX-local/runner"
	"github.com/wpsec/ARTEX-local/sandbox"
)

var budgetDockerImage = flag.String("budget-docker-image", "", "指定本地已有的镜像，同时验收沙箱冻结")

// 只接入生命周期操作，不给合成任务提供宿主机命令或文件工具。
type budgetDockerRunner struct {
	agent.WorkerCommandRunner
	supervisor     *sandbox.DockerSupervisor
	instance       string
	image          string
	taskID         atomic.Int64
	closeRequested atomic.Bool
}

func newBudgetDockerRunner(t *testing.T, image string) *budgetDockerRunner {
	t.Helper()
	out, err := exec.CommandContext(t.Context(), "docker", "image", "inspect", "--format", "{{.Id}}", "--", image).Output()
	if err != nil {
		t.Fatalf("找不到本机验收镜像: %v", err)
	}
	r := &budgetDockerRunner{image: strings.TrimSpace(string(out)), instance: "budget-" + uuid.NewString()}
	// 预置容器没有出口地址，冻结时仍需由实际的管理接口确认关闭。数据面不监听。
	local := httptest.NewServer(http.NotFoundHandler())
	t.Cleanup(local.Close)
	adminToken := uuid.NewString()
	proxy, err := sandbox.NewEgressProxy(sandbox.EgressProxyConfig{
		ListenAddr: "127.0.0.1:0", AdminAddr: "127.0.0.1:0", UpstreamAddr: "127.0.0.1:0",
		PolicyEndpoint: local.URL, PolicyToken: uuid.NewString(), AdminToken: adminToken,
		TrafficProxyURL: local.URL, ProtectedCIDRs: []string{"127.0.0.0/8"},
	})
	if err != nil {
		t.Fatal(err)
	}
	handler := proxy.AdminHandler()
	admin := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if id := r.taskID.Load(); id > 0 && req.Method == http.MethodDelete &&
			req.URL.Path == "/v1/registrations/"+strconv.FormatInt(id, 10) &&
			req.URL.Query().Get("supervisor") == r.instance && req.URL.Query().Get("close_active") == "true" {
			r.closeRequested.Store(true)
		}
		handler.ServeHTTP(w, req)
	}))
	t.Cleanup(admin.Close)
	dir := t.TempDir()
	r.supervisor, err = sandbox.NewDockerSupervisor(sandbox.Config{
		Instance: r.instance, Image: r.image, Network: "none",
		PublicKeyPath: filepath.Join(dir, "unused.pub"), EgressProxyCAPath: filepath.Join(dir, "unused.crt"),
		EgressProxyURL: local.URL, EgressAdminURL: admin.URL, EgressAdminToken: adminToken,
		CPU: "0.5", Memory: "64m", PIDs: 16,
	})
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func (*budgetDockerRunner) UsesDedicatedWorkerRunner() bool { return true }

func (r *budgetDockerRunner) CheckDedicatedRunner(ctx context.Context) error {
	return exec.CommandContext(ctx, "docker", "image", "inspect", "--format", "{{.Id}}", r.image).Run()
}

func (r *budgetDockerRunner) name(id int64) string {
	return fmt.Sprintf("artex-sandbox-%s-%d", r.instance, id)
}

func (r *budgetDockerRunner) ResumeTask(ctx context.Context, id int64) error {
	if !r.taskID.CompareAndSwap(0, id) && r.taskID.Load() != id {
		return errors.New("验收容器只允许绑定一个任务")
	}
	return r.supervisor.Resume(ctx, id)
}

func (r *budgetDockerRunner) startBeforeUsage(t *testing.T, parent context.Context) error {
	// 冷启动耗时独立于恢复操作的 5 秒期限。模型必须等容器实际运行后才能返回用量。
	id := r.taskID.Load()
	if id <= 0 {
		return errors.New("合成任务尚未通过首次准入")
	}
	ctx, cancel := context.WithTimeout(parent, 25*time.Second)
	defer cancel()
	task := strconv.FormatInt(id, 10)
	if err := exec.CommandContext(ctx, "docker", "run", "--detach", "--rm", "--pull=never", "--network=none",
		"--read-only", "--cap-drop=ALL", "--security-opt=no-new-privileges", "--user=65534:65534",
		"--cpus=0.5", "--memory=64m", "--pids-limit=16", "--name", r.name(id), "--label", "io.artex.sandbox=worker-runner",
		"--label", "io.artex.supervisor="+r.instance, "--label", "io.artex.task-id="+task,
		"--entrypoint=sleep", r.image, "120").Run(); err != nil {
		return err
	}
	t.Cleanup(func() {
		cleanup, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := exec.CommandContext(cleanup, "docker", "stop", "--timeout=1", r.name(id)).Run(); err != nil {
			t.Errorf("结束验收容器失败: %v", err)
		}
	})
	state, err := r.supervisor.TaskRunnerState(ctx, id)
	if err != nil || !state.Exists || !state.Running || state.Paused {
		return fmt.Errorf("验收容器初始状态异常: %+v, %v", state, err)
	}
	return nil
}

func (r *budgetDockerRunner) PauseTask(ctx context.Context, id int64) error {
	return r.supervisor.Pause(ctx, id)
}

func (r *budgetDockerRunner) SandboxMetrics(ctx context.Context) (runner.SandboxMetrics, error) {
	// 预置容器没有经过 Supervisor.Start，依据实时检查产生该任务的采样。
	id := r.taskID.Load()
	metrics := runner.SandboxMetrics{CollectedAt: time.Now()}
	if id == 0 {
		return metrics, nil
	}
	state, err := r.supervisor.TaskRunnerState(ctx, id)
	if err != nil {
		return metrics, err
	}
	if state.Exists && state.Running {
		metrics.Tasks = []runner.SandboxTaskMetric{{TaskID: id, Paused: state.Paused}}
	}
	return metrics, nil
}

func (r *budgetDockerRunner) checkFrozen(t *testing.T, s *Server, id int64) {
	t.Helper()
	task, ok := s.m.Task(strconv.FormatInt(id, 10))
	if !ok || r.taskID.Load() != id || !task.AntiHoneypotEnabled {
		t.Fatal("浏览器任务与隔离容器不匹配")
	}
	if _, err := s.applyTaskControl(task, "resume"); !errors.Is(err, errTaskTokenLimitReached) {
		t.Fatalf("额度耗尽时应拦截恢复请求: %v", err)
	}
	if !r.closeRequested.Load() {
		t.Fatal("额度耗尽后出口网关未收到该任务的连接关闭请求")
	}
	state, err := r.supervisor.TaskRunnerState(t.Context(), id)
	if err != nil || !state.Exists || !state.Running || !state.Paused {
		t.Fatalf("额度触顶后容器未冻结: %+v, %v", state, err)
	}
	dto := TaskDTO{Status: s.resolvedTaskStatus(task)}
	s.applyTaskRunnerLifecycle(&dto, task, time.Now())
	if !s.engine.IsPaused(task.ID) || !dto.RunnerPaused || dto.RunnerActive || dto.Status != "paused" {
		t.Fatalf("任务状态与容器冻结不一致: status=%s runner_paused=%v runner_active=%v", dto.Status, dto.RunnerPaused, dto.RunnerActive)
	}
}
