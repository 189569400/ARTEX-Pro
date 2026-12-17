package sandbox

import (
	"context"
	"errors"
	"fmt"
	"net"
	"strconv"
	"strings"
)

const runnerBindingFormat = taskContainerOwnershipFormat + `|{{.State.Running}}|{{.State.Paused}}{{range $name, $net := .NetworkSettings.Networks}}|{{$name}}|{{$net.NetworkID}}|{{$net.IPAddress}}{{end}}`

// 单次批量复查避免为每个任务再启动多个 Docker 进程。额外的网络接口会产生多余字段，必须拒绝。
func (s *DockerSupervisor) verifyRunnerBindings(ctx context.Context, runners []taskRunnerBinding, requirePaused bool) error {
	if len(runners) == 0 || ctx.Err() != nil {
		return ctx.Err()
	}
	args := []string{"container", "inspect", "--format", runnerBindingFormat}
	expected := make(map[string]taskRunnerBinding, len(runners))
	for _, task := range runners {
		if _, duplicate := expected[task.containerID]; duplicate || !validDockerID(task.containerID) {
			return errors.New("invalid or duplicate task sandbox identity")
		}
		name, err := s.sandboxName(task.taskID)
		if err != nil {
			return err
		}
		args = append(args, name)
		expected[task.containerID] = task
	}
	// 调用方可能没有截止时间，不能让 Docker 持续阻塞其他任务的生命周期操作。
	inspect, cancel := context.WithTimeout(ctx, taskRunnerControlTimeout)
	defer cancel()
	output, err := s.command.Run(inspect, "docker", args...)
	if inspect.Err() != nil {
		return inspect.Err()
	}
	if err != nil {
		return fmt.Errorf("verify task sandboxes: %w", err)
	}
	for _, line := range strings.Split(strings.TrimSpace(string(output)), "\n") {
		fields := strings.Split(line, "|")
		task, ok := expected[fields[0]]
		if !ok || len(fields) != 9 || fields[1] != "worker-runner" || fields[2] != s.cfg.Instance ||
			fields[3] != strconv.FormatInt(task.taskID, 10) || fields[4] != "true" {
			return errors.New("task sandbox identity or running state does not match")
		}
		if fields[5] != "true" && (requirePaused || fields[5] != "false") {
			return fmt.Errorf("task %d sandbox pause state is not confirmed", task.taskID)
		}
		name := s.cfg.Network
		if task.network != nil {
			name = task.network.Name
			if task.network.TaskID != task.taskID || fields[7] != task.network.ID {
				return fmt.Errorf("task %d network identity changed", task.taskID)
			}
		}
		ip := net.ParseIP(fields[8])
		if fields[6] != name || !validDockerID(fields[7]) || ip == nil ||
			"http://"+net.JoinHostPort(ip.String(), runnerPort) != task.endpoint {
			return fmt.Errorf("task %d network endpoint changed", task.taskID)
		}
		delete(expected, task.containerID)
	}
	if len(expected) != 0 {
		return errors.New("task sandbox list is incomplete")
	}
	return ctx.Err()
}

// 缓存只记录上一次确认的归属，不能单独证明该地址现在仍指向同一任务。
func (s *DockerSupervisor) cachedRunnerBindingLocked(taskID int64) taskRunnerBinding {
	binding := taskRunnerBinding{
		taskID: taskID, containerID: s.knownContainers[taskID], endpoint: s.endpoints[taskID],
	}
	if s.taskNetworks != nil || s.cfg.TaskNetworkPool != "" {
		network := s.ownedNetworks[taskID]
		binding.network = &network
	}
	return binding
}

func (s *DockerSupervisor) verifyCachedRunnerLocked(ctx context.Context, taskID int64) error {
	binding := s.cachedRunnerBindingLocked(taskID)
	err := s.verifyRunnerBindings(ctx, []taskRunnerBinding{binding}, false)
	if err == nil {
		return nil
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	// 按任务撤销网关权限。身份不明时不能用缓存地址操作容器或断开其网络。
	revoke, cancel := context.WithTimeout(context.WithoutCancel(ctx), taskRunnerControlTimeout)
	defer cancel()
	if revokeErr := s.egress.UnregisterAndClose(revoke, taskID); revokeErr != nil {
		return errors.Join(err, fmt.Errorf("revoke unverified task %d egress: %w", taskID, revokeErr))
	}
	return err
}
