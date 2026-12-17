package sandbox

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/wpsec/ARTEX-local/runner"
)

func lifecycleRequest(t *testing.T, ctx context.Context, signer *runner.Signer, pause bool) *http.Request {
	t.Helper()
	path, issue := "/v1/tasks/resume", signer.IssueTaskResume
	if pause {
		path, issue = "/v1/tasks/pause", signer.IssueTaskPause
	}
	claim, err := issue(42, 30*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	body, err := json.Marshal(map[string]string{"capability": claim})
	if err != nil {
		t.Fatal(err)
	}
	return httptest.NewRequestWithContext(ctx, http.MethodPost, path, bytes.NewReader(body))
}

type changingResumeResolver struct {
	*lifecycleResolver
	afterResume string
	lookupErr   error
}

func (f *changingResumeResolver) Lookup(ctx context.Context, taskID int64) (string, bool, error) {
	if f.state.Paused {
		return f.fakeResolver.Lookup(ctx, taskID)
	}
	return f.afterResume, f.afterResume != "", f.lookupErr
}

func TestSandboxGatewayRejectsChangedEndpointAfterUnfreeze(t *testing.T) {
	receiver := httptest.NewServer(http.NotFoundHandler())
	defer receiver.Close()
	for _, tc := range []struct {
		name string
		next string
		err  error
	}{
		{"changed", receiver.URL + "/changed", nil},
		{"missing", "", nil},
		{"unconfirmed", "", errors.New("模拟容器身份核对失败")},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var events []string
			resolver := &changingResumeResolver{
				lifecycleResolver: &lifecycleResolver{
					fakeResolver: &fakeResolver{endpoint: receiver.URL},
					state:        taskRunnerContainerState{Exists: true, Running: true, Paused: true},
					events:       &events,
				},
				afterResume: tc.next, lookupErr: tc.err,
			}
			signer, gateway := newSandboxServer(t, resolver)
			forwarded := false
			gateway.http.Transport = artifactResponseTransport(func(*http.Request) (*http.Response, error) {
				forwarded = true
				return &http.Response{StatusCode: http.StatusNoContent, Body: http.NoBody}, nil
			})
			response := httptest.NewRecorder()
			gateway.ServeHTTP(response, lifecycleRequest(t, t.Context(), signer, false))
			if forwarded || response.Code != http.StatusBadGateway || !resolver.state.Paused ||
				len(events) != 2 || events[0] != "docker-resume" || events[1] != "docker-pause" {
				t.Fatalf("解冻后地址失效应拒绝转发并重新冻结，转发=%v 状态码=%d 操作=%v", forwarded, response.Code, events)
			}
		})
	}
}

func TestSandboxGatewayOverlappingLifecycleRequests(t *testing.T) {
	for _, tc := range []struct {
		name         string
		firstPause   bool
		secondPause  bool
		secondStatus int
	}{
		{name: "恢复中再次恢复", secondStatus: http.StatusConflict},
		{name: "暂停中尝试恢复", firstPause: true, secondStatus: http.StatusConflict},
		{name: "暂停优先于未完成的恢复", secondPause: true, secondStatus: http.StatusNoContent},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var events []string
			backend := httptest.NewServer(http.NotFoundHandler())
			defer backend.Close()
			resolver := &lifecycleResolver{
				fakeResolver: &fakeResolver{endpoint: backend.URL},
				state:        taskRunnerContainerState{Exists: true, Running: true, Paused: !tc.firstPause},
				events:       &events,
			}
			signer, gateway := newSandboxServer(t, resolver)
			first := lifecycleRequest(t, t.Context(), signer, tc.firstPause)
			second := lifecycleRequest(t, t.Context(), signer, tc.secondPause)
			secondResponse := httptest.NewRecorder()
			// 固定第二次请求到达的时刻，覆盖 Docker 操作与 Runner 确认之间的空隙。
			firstForward := true
			gateway.http.Transport = artifactResponseTransport(func(_ *http.Request) (*http.Response, error) {
				status := http.StatusNoContent
				if firstForward {
					firstForward = false
					gateway.ServeHTTP(secondResponse, second)
					if !tc.secondPause {
						status = http.StatusServiceUnavailable
					}
				}
				return &http.Response{StatusCode: status, Body: http.NoBody}, nil
			})
			response := httptest.NewRecorder()
			gateway.ServeHTTP(response, first)
			if secondResponse.Code != tc.secondStatus || response.Code < 400 || !resolver.state.Paused {
				t.Fatalf("首次=%d 并发=%d 已冻结=%v 操作=%v", response.Code, secondResponse.Code, resolver.state.Paused, events)
			}
			retry := httptest.NewRecorder()
			gateway.ServeHTTP(retry, lifecycleRequest(t, t.Context(), signer, false))
			if retry.Code != http.StatusNoContent || resolver.state.Paused {
				t.Fatalf("先前操作结束后应可重新恢复: %d", retry.Code)
			}
		})
	}
}

func TestTaskControlKeepsUnrelatedTasksIndependent(t *testing.T) {
	s := &Server{}
	first, finishFirst := s.beginTaskControl(t.Context(), 41, false)
	other, finishOther := s.beginTaskControl(t.Context(), 42, false)
	if finishFirst == nil || finishOther == nil {
		t.Fatal("无关任务的恢复不应互相阻塞")
	}
	_, finishPause := s.beginTaskControl(t.Context(), 41, true)
	var parallel sync.WaitGroup
	for range 32 {
		parallel.Go(func() {
			_, finish := s.beginTaskControl(t.Context(), 41, true)
			if finish == nil {
				t.Error("同一任务的保护性暂停不能被拒绝")
				return
			}
			defer finish()
			if _, resume := s.beginTaskControl(t.Context(), 41, false); resume != nil {
				resume()
				t.Error("仍有暂停请求时不能恢复")
			}
		})
	}
	if first.Err() == nil || other.Err() != nil {
		t.Fatal("暂停应只取消同一任务尚未确认的恢复")
	}
	finishFirst()
	parallel.Wait()
	finishPause()
	finishOther()
	if len(s.controls) != 0 {
		t.Fatal("操作结束后仍保留任务控制状态")
	}
}

type recoveryResolver struct {
	*lifecycleResolver
	failResumeCheck bool
	failFreeze      bool
	freezeAttempts  int
}

func (r *recoveryResolver) TaskRunnerState(ctx context.Context, taskID int64) (taskRunnerContainerState, error) {
	if err := ctx.Err(); err != nil {
		return taskRunnerContainerState{}, err
	}
	return r.lifecycleResolver.TaskRunnerState(ctx, taskID)
}

func (r *recoveryResolver) Resume(ctx context.Context, taskID int64) error {
	if err := r.lifecycleResolver.Resume(ctx, taskID); err != nil {
		return err
	}
	if r.failResumeCheck {
		return errors.New("解除冻结后的状态检查失败")
	}
	return nil
}

func (r *recoveryResolver) Pause(ctx context.Context, taskID int64) error {
	r.freezeAttempts++
	if err := ctx.Err(); err != nil {
		return err
	}
	if deadline, ok := ctx.Deadline(); !ok || time.Until(deadline) > taskRunnerControlTimeout {
		return errors.New("保护性冻结缺少独立的超时限制")
	}
	if r.failFreeze {
		return errors.New("冻结未确认")
	}
	return r.lifecycleResolver.Pause(ctx, taskID)
}

func TestSandboxGatewayFreezesAfterInterruptedControl(t *testing.T) {
	for _, tc := range []struct {
		name            string
		pause           bool
		preCancelled    bool
		invalidAck      bool
		failResumeCheck bool
		failFreeze      bool
	}{
		{name: "暂停等待时请求取消", pause: true},
		{name: "暂停检查前请求取消", pause: true, preCancelled: true},
		{name: "恢复检查前请求取消", preCancelled: true},
		{name: "暂停缺少有效确认", pause: true, invalidAck: true},
		{name: "恢复缺少有效确认", invalidAck: true},
		{name: "解除冻结后请求取消"},
		{name: "解除冻结后状态检查失败", failResumeCheck: true},
		{name: "重新冻结也失败", failResumeCheck: true, failFreeze: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			backend := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				if tc.invalidAck {
					w.WriteHeader(http.StatusOK)
					return
				}
				cancel()
				w.WriteHeader(http.StatusServiceUnavailable)
			}))
			defer backend.Close()
			var events []string
			resolver := &recoveryResolver{
				lifecycleResolver: &lifecycleResolver{
					fakeResolver: &fakeResolver{endpoint: backend.URL},
					state:        taskRunnerContainerState{Exists: true, Running: true, Paused: !tc.pause},
					events:       &events,
				},
				failResumeCheck: tc.failResumeCheck, failFreeze: tc.failFreeze,
			}
			signer, gateway := newSandboxServer(t, resolver)
			w := httptest.NewRecorder()
			if tc.preCancelled {
				cancel()
			}
			gateway.ServeHTTP(w, lifecycleRequest(t, ctx, signer, tc.pause))
			wantAttempts := 1
			if tc.preCancelled && !tc.pause {
				wantAttempts = 0
			}
			if w.Code < 400 || resolver.freezeAttempts != wantAttempts || resolver.state.Paused != !tc.failFreeze {
				t.Fatalf("状态码=%d，冻结尝试=%d，已冻结=%v，操作=%v", w.Code, resolver.freezeAttempts, resolver.state.Paused, events)
			}
			if tc.invalidAck && w.Code != http.StatusBadGateway {
				t.Fatalf("收到无效确认后返回状态码 %d，期望 502", w.Code)
			}
			if len(resolver.ensure) != 0 {
				t.Fatal("暂停保护不得创建新容器")
			}
		})
	}
}
