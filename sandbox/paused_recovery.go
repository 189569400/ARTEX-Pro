package sandbox

import (
	"context"
	"errors"
	"fmt"
	"net"
	"strconv"
	"strings"
	"time"
)

const pausedRunnerFormat = taskContainerOwnershipFormat + `|{{.State.Running}}|{{.State.Paused}}{{range $name, $net := .NetworkSettings.Networks}}|{{$name}}|{{$net.NetworkID}}|{{$net.IPAddress}}{{end}}`

// 单次批量复查避免为每个任务再启动多个 Docker 进程。额外的网络接口会产生多余字段，必须拒绝。
func (s *DockerSupervisor) verifyPausedRunners(ctx context.Context, runners []pausedTaskRunner) error {
	if len(runners) == 0 || ctx.Err() != nil {
		return ctx.Err()
	}
	args := []string{"container", "inspect", "--format", pausedRunnerFormat}
	expected := make(map[string]pausedTaskRunner, len(runners))
	for _, task := range runners {
		if _, duplicate := expected[task.containerID]; duplicate || !validDockerID(task.containerID) {
			return errors.New("invalid or duplicate paused task sandbox identity")
		}
		name, err := s.sandboxName(task.taskID)
		if err != nil {
			return err
		}
		args = append(args, name)
		expected[task.containerID] = task
	}
	output, err := s.command.Run(ctx, "docker", args...)
	if err != nil {
		return fmt.Errorf("recheck paused task sandboxes: %w", err)
	}
	for _, line := range strings.Split(strings.TrimSpace(string(output)), "\n") {
		fields := strings.Split(line, "|")
		task, ok := expected[fields[0]]
		if !ok || len(fields) != 9 || fields[1] != "worker-runner" || fields[2] != s.cfg.Instance ||
			fields[3] != strconv.FormatInt(task.taskID, 10) || fields[4] != "true" || fields[5] != "true" {
			return errors.New("paused task sandbox identity or freeze state changed during recovery")
		}
		name := s.cfg.Network
		if task.network != nil {
			name = task.network.Name
			if fields[7] != task.network.ID {
				return fmt.Errorf("task %d network changed during recovery", task.taskID)
			}
		}
		ip := net.ParseIP(fields[8])
		if fields[6] != name || !validDockerID(fields[7]) || ip == nil ||
			"http://"+net.JoinHostPort(ip.String(), runnerPort) != task.endpoint {
			return fmt.Errorf("task %d network endpoint changed during recovery", task.taskID)
		}
		delete(expected, task.containerID)
	}
	if len(expected) != 0 {
		return errors.New("paused task sandbox list is incomplete after recovery")
	}
	return ctx.Err()
}

func (s *DockerSupervisor) rollbackPausedRegistrations(ctx context.Context, attempted []pausedTaskRunner, cause error) error {
	// 启动超时后仍需撤销本轮登记，不能据旧容器信息去断网或删除。
	cleanup := context.WithoutCancel(ctx)
	deadline := time.Now().Add(taskRunnerControlTimeout)
	failures := []error{cause}
	for i, task := range attempted {
		// 慢请求不能耗尽整批预算，提前完成的请求把剩余时间留给后续任务。
		share := time.Until(deadline) / time.Duration(len(attempted)-i)
		revoke, cancel := context.WithTimeout(cleanup, share)
		err := s.egress.UnregisterAndClose(revoke, task.taskID)
		cancel()
		if err != nil {
			failures = append(failures, fmt.Errorf("revoke task %d registration after failed recovery: %w", task.taskID, err))
		}
	}
	return errors.Join(failures...)
}
