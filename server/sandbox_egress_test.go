package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"github.com/wpsec/ARTEX-local/db"
	"github.com/wpsec/ARTEX-local/runner"
	"github.com/wpsec/ARTEX-local/sandbox"
)

func TestSandboxEgressPolicyUsesDedicatedToken(t *testing.T) {
	t.Parallel()
	server := &Server{sandboxEgressPolicyToken: "gateway-token"}
	req := httptest.NewRequest("GET", "/api/internal/sandbox-egress/health", nil)
	if server.sandboxEgressAuthorized(req) {
		t.Fatal("missing token authorized sandbox egress policy")
	}
	req.Header.Set("Authorization", "Bearer gateway-token")
	if !server.sandboxEgressAuthorized(req) {
		t.Fatal("dedicated egress token was rejected")
	}
	req.Header.Set("Authorization", "Bearer unrelated-token")
	if server.sandboxEgressAuthorized(req) {
		t.Fatal("wrong token authorized sandbox egress policy")
	}
}

func TestSandboxEgressTunnelCannotBypassBlockedURL(t *testing.T) {
	block := []db.AssetInterceptRule{{Kind: "exact_url", Pattern: "https://target.example.test/private", Enabled: true}}
	for _, test := range []struct {
		scheme  string
		host    string
		port    int
		allowed bool
	}{
		{"tcp", "target.example.test", 443, false},
		{"https", "target.example.test", 443, false},
		{"tcp", "target.example.test", 22, true},
		{"tcp", "other.example.test", 443, true},
	} {
		request := sandbox.EgressPolicyRequest{TaskID: 1, Host: test.host, Port: test.port, Scheme: test.scheme}
		decision := sandboxEgressAssetGate(block, nil, []string{test.host}, nil, nil, request)
		if decision.Allowed != test.allowed {
			t.Errorf("%s %s:%d allowed=%v", test.scheme, test.host, test.port, decision.Allowed)
		}
	}
}

func TestSandboxEgressPortAllowlistIsExactAcrossProtocols(t *testing.T) {
	allow := []db.AssetInterceptRule{{
		Enabled: true,
		Action:  "allow",
		Kind:    "fuzzy_url",
		Pattern: "//192.168.10.205:18001",
	}}
	for _, scheme := range []string{"http", "https", "tcp"} {
		request := sandbox.EgressPolicyRequest{TaskID: 19, Host: "192.168.10.205", Port: 18001, Scheme: scheme}
		if decision := sandboxEgressAssetGate(nil, allow, nil, nil, nil, request); !decision.Allowed {
			t.Errorf("authorized %s port was denied: %+v", scheme, decision)
		}
	}
	for _, test := range []struct {
		host string
		port int
	}{
		{host: "192.168.10.205", port: 18002},
		{host: "192.168.10.205.attacker.example", port: 18001},
	} {
		request := sandbox.EgressPolicyRequest{TaskID: 19, Host: test.host, Port: test.port, Scheme: "tcp"}
		if decision := sandboxEgressAssetGate(nil, allow, nil, nil, nil, request); decision.Allowed {
			t.Errorf("out-of-scope endpoint %s:%d was allowed", test.host, test.port)
		}
	}
}

func TestNormalizeSandboxEgressHost(t *testing.T) {
	t.Parallel()
	valid, err := normalizeSandboxEgressHost("Target.Example.Test.")
	if err != nil || valid != "target.example.test" {
		t.Fatalf("normalized host = %q, err=%v", valid, err)
	}
	if _, err := normalizeSandboxEgressHost("target.example.test/path"); err == nil {
		t.Fatal("path-bearing host accepted")
	}
}

func TestValidSandboxEgressHoneypotReportKeepsLowRulesReviewOnly(t *testing.T) {
	base := sandbox.EgressHoneypotReport{
		TaskID: 1, Host: "target.example.test", Port: 443, Scheme: "https", Signal: "deception_fingerprint",
	}
	for _, confidence := range []string{"low", "medium", "high"} {
		report := base
		report.Confidence = confidence
		if !validSandboxEgressHoneypotReport(report) {
			t.Fatalf("confidence %q was rejected", confidence)
		}
	}
	invalid := base
	invalid.Confidence = "unknown"
	if validSandboxEgressHoneypotReport(invalid) {
		t.Fatal("unsupported confidence was accepted")
	}
	maliciousFile := base
	maliciousFile.Signal = "malicious_file_delivery"
	maliciousFile.Confidence = "high"
	if !validSandboxEgressHoneypotReport(maliciousFile) {
		t.Fatal("malicious-file delivery signal was rejected")
	}
}

func TestSandboxEgressResponseEvidenceIsBoundToAuthorizedAuthority(t *testing.T) {
	report := sandbox.EgressHoneypotReport{
		Host: "target.example.test", Port: 8080, Scheme: "http", Signal: "deception_fingerprint", Confidence: "high",
		TargetURL: "http://target.example.test:8080/api/login", RequestMethod: http.MethodGet,
		Evidence: &runner.HoneypotEvidence{
			Status: http.StatusOK, Headers: map[string][]string{"Content-Type": {"text/html"}},
			HeadersTruncated: true, Body: []byte("<form>"), BodyTruncated: true,
		},
	}
	if !validSandboxEgressHoneypotReport(report) {
		t.Fatal("valid bounded HTTP evidence was rejected")
	}
	evidence, err := targetHoneypotEvidenceFromSandboxEgress(report)
	if err != nil || evidence == nil || evidence.TargetURL != report.TargetURL || evidence.RequestMethod != http.MethodGet ||
		evidence.ResponseStatus != http.StatusOK || !evidence.ResponseHeadersTruncated || !evidence.ResponseBodyTruncated {
		t.Fatalf("HTTP evidence was not mapped into the assessment: evidence=%+v err=%v", evidence, err)
	}
	caseVariantHost := report
	caseVariantHost.Host = "Target.Example.Test."
	if _, err := targetHoneypotEvidenceFromSandboxEgress(caseVariantHost); err != nil {
		t.Fatalf("normalized authority spelling was rejected: %v", err)
	}

	for _, targetURL := range []string{
		"http://other.example.test:8080/api/login",
		"http://target.example.test:8081/api/login",
		"http://target.example.test:8080/api/login?token=secret",
		"http://user:pass@target.example.test:8080/api/login",
	} {
		invalid := report
		invalid.TargetURL = targetURL
		if _, err := targetHoneypotEvidenceFromSandboxEgress(invalid); err == nil {
			t.Errorf("unbound HTTP authority was accepted: %s", targetURL)
		}
	}
}

func TestTargetHoneypotEgressRedirectEvidenceIsNormalizedAndBounded(t *testing.T) {
	destinations, err := targetHoneypotEgressRedirectsForEvidence([]runner.HoneypotRedirectDestination{
		{Host: "Collector.Example.Test.", Port: 443},
		{Host: "collector.example.test", Port: 443},
	})
	if err != nil || len(destinations) != 1 || destinations[0] != "collector.example.test:443" {
		t.Fatalf("redirect evidence=%v, err=%v", destinations, err)
	}
	if _, err := targetHoneypotEgressRedirectsForEvidence([]runner.HoneypotRedirectDestination{{Host: "bad/path", Port: 443}}); err == nil {
		t.Fatal("invalid redirect host was accepted")
	}
	tooMany := make([]runner.HoneypotRedirectDestination, 9)
	for i := range tooMany {
		tooMany[i] = runner.HoneypotRedirectDestination{Host: "collector.example.test", Port: 443 + i}
	}
	if _, err := targetHoneypotEgressRedirectsForEvidence(tooMany); err == nil {
		t.Fatal("more than eight redirect destinations were accepted")
	}
}

func TestSandboxEgressAllowsManualTaskLinkedIPWithoutCyberspaceSelection(t *testing.T) {
	m, err := NewManager(t.TempDir(), "")
	if err != nil {
		t.Skipf("PostgreSQL unavailable: %v", err)
	}
	t.Cleanup(func() {
		if err := m.Close(); err != nil {
			t.Errorf("close manager: %v", err)
		}
	})
	// 兼容模式允许的非目标流量与隔离任务不同，这组用例需显式固定策略。
	task, err := m.CreateTaskWithOptions("手工靶场", "fixture", db.TaskCreateOptions{AntiHoneypotEnabledOverride: new(bool)})
	if err != nil {
		t.Fatal(err)
	}
	taskID, err := parseTaskID(task.ID)
	if err != nil {
		t.Fatal(err)
	}
	assetID, err := m.Assets().UpsertIP(db.UpsertIPReq{IP: "198.51.100.32", TaskID: taskID})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := m.pg.DeleteTask(taskID); err != nil {
			t.Errorf("cleanup task: %v", err)
		}
		if _, err := m.pg.Exec(`DELETE FROM assets WHERE id=$1`, assetID); err != nil {
			t.Errorf("cleanup asset: %v", err)
		}
	})

	s := &Server{m: m, sandboxEgressPolicyToken: "fixture-policy"}
	requestBody, err := json.Marshal(sandbox.EgressPolicyRequest{
		TaskID: taskID, Host: "198.51.100.32", Port: 80, Scheme: "http",
	})
	if err != nil {
		t.Fatal(err)
	}
	request := httptest.NewRequest(http.MethodPost, "/api/internal/sandbox-egress/authorize", strings.NewReader(string(requestBody)))
	request.Header.Set("Authorization", "Bearer fixture-policy")
	response := httptest.NewRecorder()
	s.authorizeSandboxEgress(response, request)
	if response.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", response.Code, response.Body.String())
	}
	var decision sandbox.EgressPolicyResponse
	if err := json.NewDecoder(response.Body).Decode(&decision); err != nil {
		t.Fatal(err)
	}
	if !decision.Allowed {
		t.Fatalf("manual linked target denied: %+v", decision)
	}

	requestBody, err = json.Marshal(sandbox.EgressPolicyRequest{
		TaskID: taskID, Host: "pypi.org", Port: 443, Scheme: "https",
	})
	if err != nil {
		t.Fatal(err)
	}
	request = httptest.NewRequest(http.MethodPost, "/api/internal/sandbox-egress/authorize", strings.NewReader(string(requestBody)))
	request.Header.Set("Authorization", "Bearer fixture-policy")
	response = httptest.NewRecorder()
	s.authorizeSandboxEgress(response, request)
	if response.Code != http.StatusOK {
		t.Fatalf("dependency status=%d body=%s", response.Code, response.Body.String())
	}
	if err := json.NewDecoder(response.Body).Decode(&decision); err != nil {
		t.Fatal(err)
	}
	if !decision.Allowed {
		t.Fatalf("dependency request was treated as target scope: %+v", decision)
	}

	requestBody, err = json.Marshal(sandbox.EgressPolicyRequest{
		TaskID: taskID, Host: "cdn.example.test", Port: 443, Scheme: "https",
	})
	if err != nil {
		t.Fatal(err)
	}
	request = httptest.NewRequest(http.MethodPost, "/api/internal/sandbox-egress/authorize", strings.NewReader(string(requestBody)))
	request.Header.Set("Authorization", "Bearer fixture-policy")
	response = httptest.NewRecorder()
	s.authorizeSandboxEgress(response, request)
	if response.Code != http.StatusOK {
		t.Fatalf("unrelated outbound status=%d body=%s", response.Code, response.Body.String())
	}
	if err := json.NewDecoder(response.Body).Decode(&decision); err != nil {
		t.Fatal(err)
	}
	if !decision.Allowed {
		t.Fatalf("unrelated outbound request denied: %+v", decision)
	}
}

func TestSandboxEgressEnforcesTaskPortScopeForAssetsAndAuthorizedScopes(t *testing.T) {
	m, err := NewManager(t.TempDir(), "")
	if err != nil {
		t.Skipf("PostgreSQL unavailable: %v", err)
	}
	t.Cleanup(func() {
		if err := m.Close(); err != nil {
			t.Errorf("close manager: %v", err)
		}
	})
	task, err := m.CreateTaskWithOptions("范围靶场", "授权端口：80,443。", db.TaskCreateOptions{
		RequirePortExtraction: true, AntiHoneypotEnabledOverride: new(bool),
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := task.Store.SavePortScope(t.Context(), db.TaskPortScope{
		State: "restricted", Allow: []string{"80", "443"}, Deny: []string{},
	}); err != nil {
		t.Fatal(err)
	}
	taskID, err := parseTaskID(task.ID)
	if err != nil {
		t.Fatal(err)
	}
	assetID, err := m.Assets().UpsertIP(db.UpsertIPReq{
		IP: "198.51.100.37", TaskID: taskID,
		OpenPorts: []db.PortService{{Port: 80, Service: "http"}, {Port: 443, Service: "https"}, {Port: 3306, Service: "mysql"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := m.pg.DeleteTask(taskID); err != nil {
			t.Errorf("cleanup task: %v", err)
		}
		if _, err := m.pg.Exec(`DELETE FROM assets WHERE id=$1`, assetID); err != nil {
			t.Errorf("cleanup asset: %v", err)
		}
	})
	if _, err := m.Assets().AddAgentScope(taskID, "ip", "198.51.100.38", "operator approved test scope", "manual"); err != nil {
		t.Fatal(err)
	}

	s := &Server{m: m, sandboxEgressPolicyToken: "fixture-policy"}
	check := func(host string, port int, wantAllowed bool) {
		t.Helper()
		requestBody, err := json.Marshal(sandbox.EgressPolicyRequest{TaskID: taskID, Host: host, Port: port, Scheme: "tcp"})
		if err != nil {
			t.Fatal(err)
		}
		request := httptest.NewRequest(http.MethodPost, "/api/internal/sandbox-egress/authorize", strings.NewReader(string(requestBody)))
		request.Header.Set("Authorization", "Bearer fixture-policy")
		response := httptest.NewRecorder()
		s.authorizeSandboxEgress(response, request)
		if response.Code != http.StatusOK {
			t.Fatalf("host=%s port=%d status=%d body=%s", host, port, response.Code, response.Body.String())
		}
		var decision sandbox.EgressPolicyResponse
		if err := json.NewDecoder(response.Body).Decode(&decision); err != nil {
			t.Fatal(err)
		}
		if decision.Allowed != wantAllowed {
			t.Errorf("host=%s port=%d allowed=%v; want %v", host, port, decision.Allowed, wantAllowed)
		}
	}
	check("198.51.100.37", 80, true)
	check("198.51.100.37", 3306, false)
	check("198.51.100.38", 80, true)
	check("198.51.100.38", 3306, false)
	if _, err := task.Store.AddHumanConstraint("deny", "80", db.ConstraintTargetPort); err != nil {
		t.Fatal(err)
	}
	check("198.51.100.37", 80, false)
	check("198.51.100.38", 80, false)
	check("198.51.100.37", 443, true)
	check("pypi.org", 3306, true)
}

func TestSandboxEgressAllowsOnlyDeclaredNegativeControlPorts(t *testing.T) {
	const targetIP = "198.51.100.205"
	ports := []int{
		22, 2121, 2181, 3000, 3306, 5432, 5433, 5672, 5673, 5984, 6380, 6381, 7004,
		8084, 8085, 8086, 8089, 8500, 8888, 8889, 9001, 11211, 15672, 15673, 27017, 27018,
	}
	allowed := make([]string, 0, len(ports))
	openPorts := make([]db.PortService, 0, len(ports))
	for _, port := range ports {
		allowed = append(allowed, strconv.Itoa(port))
		openPorts = append(openPorts, db.PortService{Port: port})
	}

	m, err := NewManager(t.TempDir(), "")
	if err != nil {
		t.Skipf("PostgreSQL unavailable: %v", err)
	}
	t.Cleanup(func() {
		if err := m.Close(); err != nil {
			t.Errorf("close manager: %v", err)
		}
	})
	description := "仅在单一授权目标 " + targetIP + " 上，将这些端口作为正常服务负对照，执行沙箱内只读观察：" + strings.Join(allowed, ",")
	task, err := m.CreateTaskWithOptions("正常服务负对照", description, db.TaskCreateOptions{RequirePortExtraction: true})
	if err != nil {
		t.Fatal(err)
	}
	if err := task.Store.SavePortScope(t.Context(), db.TaskPortScope{
		State: "restricted", Allow: allowed, Deny: []string{},
	}); err != nil {
		t.Fatal(err)
	}
	task.AntiHoneypotEnabled = true
	taskID, err := parseTaskID(task.ID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m.Assets().AddAgentScope(taskID, "ip", targetIP, "负对照端口授权测试", "manual"); err != nil {
		t.Fatal(err)
	}
	assetID, err := m.Assets().UpsertIP(db.UpsertIPReq{IP: targetIP, TaskID: taskID, OpenPorts: openPorts})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := m.pg.DeleteTask(taskID); err != nil {
			t.Errorf("cleanup task: %v", err)
		}
		if _, err := m.pg.Exec(`DELETE FROM assets WHERE id=$1`, assetID); err != nil {
			t.Errorf("cleanup asset: %v", err)
		}
	})

	s := &Server{m: m, sandboxEgressPolicyToken: "fixture-policy"}
	check := func(port int, wantAllowed bool) {
		t.Helper()
		requestBody, err := json.Marshal(sandbox.EgressPolicyRequest{TaskID: taskID, Host: targetIP, Port: port, Scheme: "tcp"})
		if err != nil {
			t.Fatal(err)
		}
		request := httptest.NewRequest(http.MethodPost, "/api/internal/sandbox-egress/authorize", strings.NewReader(string(requestBody)))
		request.Header.Set("Authorization", "Bearer fixture-policy")
		response := httptest.NewRecorder()
		s.authorizeSandboxEgress(response, request)
		if response.Code != http.StatusOK {
			t.Fatalf("port=%d status=%d body=%s", port, response.Code, response.Body.String())
		}
		var decision sandbox.EgressPolicyResponse
		if err := json.NewDecoder(response.Body).Decode(&decision); err != nil {
			t.Fatal(err)
		}
		if decision.Allowed != wantAllowed {
			t.Errorf("port=%d allowed=%v reason=%q; want %v", port, decision.Allowed, decision.Reason, wantAllowed)
		}
	}
	for _, port := range ports {
		check(port, true)
	}
	for _, port := range []int{1, 21, 23, 80, 443, 27019, 65535} {
		check(port, false)
	}
}

func TestSandboxEgressDoesNotRequireCyberspaceScopeAtConnectionTime(t *testing.T) {
	m, err := NewManager(t.TempDir(), "")
	if err != nil {
		t.Skipf("PostgreSQL unavailable: %v", err)
	}
	t.Cleanup(func() {
		if err := m.Close(); err != nil {
			t.Errorf("close manager: %v", err)
		}
	})
	task, err := m.CreateTaskWithOptions("198.51.100.33", "fixture", db.TaskCreateOptions{
		CyberspaceProviderIDs: []string{"fixture"}, AntiHoneypotEnabledOverride: new(bool),
	})
	if err != nil {
		t.Fatal(err)
	}
	taskID, err := parseTaskID(task.ID)
	if err != nil {
		t.Fatal(err)
	}
	assetID, err := m.Assets().UpsertIP(db.UpsertIPReq{IP: "198.51.100.33", TaskID: taskID})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := m.pg.DeleteTask(taskID); err != nil {
			t.Errorf("cleanup task: %v", err)
		}
		if _, err := m.pg.Exec(`DELETE FROM assets WHERE id=$1`, assetID); err != nil {
			t.Errorf("cleanup asset: %v", err)
		}
	})

	s := &Server{m: m, sandboxEgressPolicyToken: "fixture-policy"}
	requestBody, err := json.Marshal(sandbox.EgressPolicyRequest{
		TaskID: taskID, Host: "198.51.100.33", Port: 80, Scheme: "http",
	})
	if err != nil {
		t.Fatal(err)
	}
	request := httptest.NewRequest(http.MethodPost, "/api/internal/sandbox-egress/authorize", strings.NewReader(string(requestBody)))
	request.Header.Set("Authorization", "Bearer fixture-policy")
	response := httptest.NewRecorder()
	s.authorizeSandboxEgress(response, request)
	if response.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", response.Code, response.Body.String())
	}
	var decision sandbox.EgressPolicyResponse
	if err := json.NewDecoder(response.Body).Decode(&decision); err != nil {
		t.Fatal(err)
	}
	if !decision.Allowed {
		t.Fatalf("declared target was denied by connection policy: %+v", decision)
	}
}

func TestSandboxEgressAllowsPublicCollectionDestinations(t *testing.T) {
	m, err := NewManager(t.TempDir(), "")
	if err != nil {
		t.Skipf("PostgreSQL unavailable: %v", err)
	}
	t.Cleanup(func() {
		if err := m.Close(); err != nil {
			t.Errorf("close manager: %v", err)
		}
	})
	task, err := m.CreateTaskWithOptions("https://httpbin.org", "fixture", db.TaskCreateOptions{AntiHoneypotEnabledOverride: new(bool)})
	if err != nil {
		t.Fatal(err)
	}
	taskID, err := parseTaskID(task.ID)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := m.pg.DeleteTask(taskID); err != nil {
			t.Errorf("cleanup task: %v", err)
		}
	})
	s := &Server{m: m, sandboxEgressPolicyToken: "fixture-policy"}
	s.seed(task, task.Description)

	requestDecision := func(id int64, host string) sandbox.EgressPolicyResponse {
		t.Helper()
		body, err := json.Marshal(sandbox.EgressPolicyRequest{TaskID: id, Host: host, Port: 443, Scheme: "https"})
		if err != nil {
			t.Fatal(err)
		}
		request := httptest.NewRequest(http.MethodPost, "/api/internal/sandbox-egress/authorize", strings.NewReader(string(body)))
		request.Header.Set("Authorization", "Bearer fixture-policy")
		response := httptest.NewRecorder()
		s.authorizeSandboxEgress(response, request)
		if response.Code != http.StatusOK {
			t.Fatalf("status=%d body=%s", response.Code, response.Body.String())
		}
		var decision sandbox.EgressPolicyResponse
		if err := json.NewDecoder(response.Body).Decode(&decision); err != nil {
			t.Fatal(err)
		}
		return decision
	}

	if decision := requestDecision(taskID, "httpbin.org"); !decision.Allowed {
		t.Fatalf("declared public target denied: %+v", decision)
	}
	if decision := requestDecision(taskID, "example.org"); !decision.Allowed {
		t.Fatalf("normal probing traffic was blocked by egress scope: %+v", decision)
	}
	for _, host := range []string{"api.ip.sb", "www.baidu.com", "web.yy.com", "i.qr.weibo.cn"} {
		if decision := requestDecision(taskID, host); !decision.Allowed {
			t.Errorf("public collection destination %q denied: %+v", host, decision)
		}
	}
}

func TestSandboxEgressEnforcesTaskScopeWhenAntiHoneypotEnabled(t *testing.T) {
	m, err := NewManager(t.TempDir(), "")
	if err != nil {
		t.Skipf("PostgreSQL unavailable: %v", err)
	}
	t.Cleanup(func() {
		if err := m.Close(); err != nil {
			t.Errorf("close manager: %v", err)
		}
	})
	task, err := m.CreateTask("https://target.example.test", "fixture", nil, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	taskID, err := parseTaskID(task.ID)
	if err != nil {
		t.Fatal(err)
	}
	var createdAssetIDs []int64
	t.Cleanup(func() {
		if err := m.pg.DeleteTask(taskID); err != nil {
			t.Errorf("cleanup task: %v", err)
		}
		if len(createdAssetIDs) > 0 {
			if _, err := m.pg.Exec(`DELETE FROM assets WHERE id=ANY($1::bigint[])`, createdAssetIDs); err != nil {
				t.Errorf("cleanup test assets: %v", err)
			}
		}
	})
	s := &Server{m: m, sandboxEgressPolicyToken: "fixture-policy"}
	task.AntiHoneypotEnabled = true
	seedAssetID := s.seed(task, task.Description)
	if seedAssetID <= 0 {
		t.Fatal("failed to seed task target")
	}
	createdAssetIDs = append(createdAssetIDs, seedAssetID)

	assets := m.Assets()
	agentAssetDomain := "agent-asset-" + task.ID + ".example.test"
	agentScopeDomain := "agent-scope-" + task.ID + ".example.test"
	manualScopeDomain := "manual-scope-" + task.ID + ".example.test"
	agentAssetID, err := assets.UpsertRootDomain(db.UpsertRootDomainReq{Domain: agentAssetDomain, TaskID: taskID})
	if err != nil {
		t.Fatal(err)
	}
	createdAssetIDs = append(createdAssetIDs, agentAssetID)
	if err := assets.SetTaskAssetSource(taskID, agentAssetID, "agent", "model-created asset", nil); err != nil {
		t.Fatal(err)
	}
	if err := assets.AddAutoScope(taskID, "root_domain", agentAssetDomain, "", ""); err != nil {
		t.Fatal(err)
	}
	if _, err := assets.AddAgentScope(taskID, "subdomain", agentScopeDomain, "planner extension", "agent"); err != nil {
		t.Fatal(err)
	}
	if _, err := assets.AddAgentScope(taskID, "subdomain", manualScopeDomain, "operator approved", "manual"); err != nil {
		t.Fatal(err)
	}

	requestDecision := func(host string) sandbox.EgressPolicyResponse {
		t.Helper()
		body, err := json.Marshal(sandbox.EgressPolicyRequest{TaskID: taskID, Host: host, Port: 443, Scheme: "https"})
		if err != nil {
			t.Fatal(err)
		}
		request := httptest.NewRequest(http.MethodPost, "/api/internal/sandbox-egress/authorize", strings.NewReader(string(body)))
		request.Header.Set("Authorization", "Bearer fixture-policy")
		response := httptest.NewRecorder()
		s.authorizeSandboxEgress(response, request)
		if response.Code != http.StatusOK {
			t.Fatalf("host=%s status=%d body=%s", host, response.Code, response.Body.String())
		}
		var decision sandbox.EgressPolicyResponse
		if err := json.NewDecoder(response.Body).Decode(&decision); err != nil {
			t.Fatal(err)
		}
		return decision
	}

	if decision := requestDecision("target.example.test"); !decision.Allowed {
		t.Fatalf("declared task target denied: %+v", decision)
	}
	if decision := requestDecision("unrelated.example.test"); decision.Allowed {
		t.Fatalf("out-of-scope destination allowed: %+v", decision)
	}
	for _, host := range []string{agentAssetDomain, agentScopeDomain} {
		if decision := requestDecision(host); decision.Allowed {
			t.Errorf("model-created destination %q expanded Runner authorization: %+v", host, decision)
		}
	}
	if decision := requestDecision(manualScopeDomain); !decision.Allowed {
		t.Fatalf("operator-approved task scope denied: %+v", decision)
	}
}

func TestSandboxEgressPolicyRouteIsExact(t *testing.T) {
	t.Parallel()
	if !sandboxEgressPolicyRoute("/api/internal/sandbox-egress/authorize") {
		t.Fatal("registered policy route is not exempt from console JWT")
	}
	if !sandboxEgressPolicyRoute("/api/internal/sandbox-egress/network-pool") {
		t.Fatal("network pool policy route is not registered")
	}
	if !sandboxEgressPolicyRoute("/api/internal/sandbox-egress/honeypot") {
		t.Fatal("honeypot policy route is not registered")
	}
	if sandboxEgressPolicyRoute("/api/internal/sandbox-egress/future") {
		t.Fatal("unknown internal route bypasses console JWT")
	}
}

func TestSandboxNetworkPoolPolicyRequiresTokenAndAvailableStore(t *testing.T) {
	s := &Server{sandboxEgressPolicyToken: "fixture-policy"}
	for _, tc := range []struct {
		token string
		want  int
	}{
		{"", http.StatusUnauthorized},
		{"Bearer fixture-other", http.StatusUnauthorized},
		{"Bearer fixture-policy", http.StatusServiceUnavailable},
	} {
		req := httptest.NewRequest(http.MethodPost, "/api/internal/sandbox-egress/network-pool", strings.NewReader(`{"task_id":42,"subnet":"10.128.0.0/16"}`))
		req.Header.Set("Authorization", tc.token)
		response := httptest.NewRecorder()
		s.authorizeSandboxNetworkPool(response, req)
		if response.Code != tc.want {
			t.Fatalf("token fixture status = %d, want %d", response.Code, tc.want)
		}
	}
}
