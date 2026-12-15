package server

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/wpsec/ARTEX-local/agent"
	"github.com/wpsec/ARTEX-local/runner"
	sandboxpkg "github.com/wpsec/ARTEX-local/sandbox"
)

type settingsMetricsRunner struct {
	agent.WorkerCommandRunner
	calls atomic.Int32
}

func (*settingsMetricsRunner) UsesDedicatedWorkerRunner() bool { return true }

func (r *settingsMetricsRunner) SandboxMetrics(context.Context) (runner.SandboxMetrics, error) {
	r.calls.Add(1)
	return runner.SandboxMetrics{}, nil
}

func TestSettingsSandboxMetricsUseBackgroundSnapshot(t *testing.T) {
	pg := openSandboxIntegrationDB(t)
	metricsRunner := &settingsMetricsRunner{}
	s := &Server{
		m:                   &Manager{pg: pg},
		workerCommandRunner: metricsRunner,
	}

	payload := s.honeypotAvoidanceMetrics()
	if metricsRunner.calls.Load() != 0 {
		t.Fatal("settings metrics requested Supervisor data synchronously")
	}
	if payload["available"] != false {
		t.Fatalf("missing sample should be unavailable: %+v", payload)
	}

	s.cachedSandboxMetrics.Store(&sandboxMetricsCache{
		metrics: runner.SandboxMetrics{
			CollectedAt:   time.Now(),
			ActiveRunners: 2,
			Tasks: []runner.SandboxTaskMetric{{
				TaskID:          41,
				CPUPercentPeak:  12.5,
				MemoryBytesPeak: 8 << 20,
			}},
		},
		observedAt: time.Now(),
	})
	payload = s.honeypotAvoidanceMetrics()
	if metricsRunner.calls.Load() != 0 {
		t.Fatal("settings metrics refreshed the Supervisor synchronously")
	}
	if payload["available"] != true || payload["active_runners"] != 2 || payload["cpu_percent_peak"] != 12.5 {
		t.Fatalf("fresh cached metrics missing from settings payload: %+v", payload)
	}

	s.cachedSandboxMetrics.Store(&sandboxMetricsCache{observedAt: time.Now().Add(-sandboxMetricsCacheMaxAge - time.Second)})
	payload = s.honeypotAvoidanceMetrics()
	if payload["available"] != false {
		t.Fatalf("expired metrics should be unavailable: %+v", payload)
	}
}

type sandboxProfileSettingsResolver struct {
	ensureCalls atomic.Int32
	mu          sync.Mutex
	profiles    []runner.SandboxProfile
}

func (r *sandboxProfileSettingsResolver) Ensure(context.Context, int64) (string, error) {
	r.ensureCalls.Add(1)
	return "", fmt.Errorf("settings update must not start a Runner")
}

func (*sandboxProfileSettingsResolver) Lookup(context.Context, int64) (string, bool, error) {
	return "", false, nil
}

func (*sandboxProfileSettingsResolver) Stop(context.Context, int64, string) error { return nil }
func (*sandboxProfileSettingsResolver) Ready(context.Context) error               { return nil }

func (r *sandboxProfileSettingsResolver) UpdateSandboxProfile(_ context.Context, taskID int64, profile runner.SandboxProfile) (bool, error) {
	if taskID != 41 {
		return false, fmt.Errorf("unexpected task ID %d", taskID)
	}
	r.mu.Lock()
	r.profiles = append(r.profiles, profile)
	r.mu.Unlock()
	return true, nil
}

func (*sandboxProfileSettingsResolver) SandboxMetrics(context.Context) (runner.SandboxMetrics, error) {
	return runner.SandboxMetrics{Tasks: []runner.SandboxTaskMetric{{TaskID: 41, Paused: true}}}, nil
}

func TestSettingsAPIImmediatelyAppliesProfileToPausedRunner(t *testing.T) {
	pg := openSandboxIntegrationDB(t)
	previousRaw, hadPrevious, err := pg.GetSetting(settingSandboxProfile)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if hadPrevious {
			if err := pg.SetSetting(settingSandboxProfile, previousRaw); err != nil {
				t.Errorf("restore sandbox profile setting: %v", err)
			}
			return
		}
		if _, err := pg.Exec(`DELETE FROM settings WHERE key=$1`, settingSandboxProfile); err != nil {
			t.Errorf("remove test sandbox profile setting: %v", err)
		}
	})

	keyDir := t.TempDir()
	signer, err := runner.LoadOrCreateSigner(keyDir+"/private/runner.key", keyDir+"/public/runner.pub")
	if err != nil {
		t.Fatal(err)
	}
	resolver := &sandboxProfileSettingsResolver{}
	supervisor, err := sandboxpkg.NewServer(keyDir+"/public/runner.pub", resolver)
	if err != nil {
		t.Fatal(err)
	}
	supervisorHTTP := httptest.NewServer(supervisor)
	t.Cleanup(supervisorHTTP.Close)
	client, err := runner.NewClient(supervisorHTTP.URL, signer)
	if err != nil {
		t.Fatal(err)
	}
	remote, err := agent.NewRemoteWorkerCommandRunner(client)
	if err != nil {
		t.Fatal(err)
	}
	jwtKey, err := newJWTKey()
	if err != nil {
		t.Fatal(err)
	}
	s := &Server{m: &Manager{pg: pg}, jwtKey: jwtKey, workerCommandRunner: remote}
	remote.SetSandboxProfileProvider(s.sandboxProfile)
	current, err := s.readSandboxProfile()
	if err != nil {
		t.Fatal(err)
	}
	token, err := signJWT(s.jwtKey)
	if err != nil {
		t.Fatal(err)
	}

	requested := runner.SandboxProfile{CPUCores: 2, MemoryGiB: 2, PIDs: 512, ArtifactTotalGiB: 4, ArtifactMaxFiles: 512}
	body, err := json.Marshal(map[string]runner.SandboxProfile{"sandbox_profile": requested})
	if err != nil {
		t.Fatal(err)
	}
	put := httptest.NewRequest(http.MethodPut, "/api/settings", strings.NewReader(string(body)))
	put.Header.Set("Authorization", "Bearer "+token)
	putResult := httptest.NewRecorder()
	s.Handler().ServeHTTP(putResult, put)
	if putResult.Code != http.StatusOK {
		t.Fatalf("PUT /api/settings status=%d body=%s", putResult.Code, putResult.Body.String())
	}

	var response struct {
		SandboxProfile      runner.SandboxProfile           `json:"sandbox_profile"`
		SandboxProfileApply agent.SandboxProfileApplyResult `json:"sandbox_profile_apply"`
	}
	if err := json.Unmarshal(putResult.Body.Bytes(), &response); err != nil {
		t.Fatalf("decode settings response: %v", err)
	}
	expected := requested
	expected.Revision = current.Revision + 1
	if response.SandboxProfile != expected {
		t.Fatalf("returned profile=%+v, want %+v", response.SandboxProfile, expected)
	}
	result := response.SandboxProfileApply
	if result.Revision != expected.Revision || len(result.Applied) != 1 || result.Applied[0] != 41 || len(result.Pending) != 0 || len(result.Failed) != 0 || result.DiscoveryError != "" {
		t.Fatalf("profile apply result=%+v", result)
	}
	if resolver.ensureCalls.Load() != 0 {
		t.Fatal("saving settings unexpectedly started a Runner")
	}
	resolver.mu.Lock()
	profiles := append([]runner.SandboxProfile(nil), resolver.profiles...)
	resolver.mu.Unlock()
	if len(profiles) != 1 || profiles[0] != expected {
		t.Fatalf("Supervisor applied profiles=%+v, want one profile %+v", profiles, expected)
	}

	storedRaw, ok, err := pg.GetSetting(settingSandboxProfile)
	if err != nil || !ok {
		t.Fatalf("read persisted sandbox profile: ok=%v err=%v", ok, err)
	}
	var stored runner.SandboxProfile
	if err := json.Unmarshal([]byte(storedRaw), &stored); err != nil || stored != expected {
		t.Fatalf("stored profile=%+v err=%v, want %+v", stored, err, expected)
	}

	get := httptest.NewRequest(http.MethodGet, "/api/settings", nil)
	get.Header.Set("Authorization", "Bearer "+token)
	getResult := httptest.NewRecorder()
	s.Handler().ServeHTTP(getResult, get)
	if getResult.Code != http.StatusOK {
		t.Fatalf("GET /api/settings status=%d body=%s", getResult.Code, getResult.Body.String())
	}
	var fetched struct {
		SandboxProfile runner.SandboxProfile `json:"sandbox_profile"`
	}
	if err := json.Unmarshal(getResult.Body.Bytes(), &fetched); err != nil || fetched.SandboxProfile != expected {
		t.Fatalf("fetched profile=%+v err=%v, want %+v", fetched.SandboxProfile, err, expected)
	}
}

var _ agent.DedicatedWorkerRunnerMetrics = (*settingsMetricsRunner)(nil)
