package db

import "testing"

func TestParseTaskPortPolicyAllowlistAndRanges(t *testing.T) {
	policy, err := parseTaskPortPolicy("", "只对任务授权端口：80,443,9200-9202。")
	if err != nil {
		t.Fatal(err)
	}
	if !policy.Explicit() {
		t.Fatal("explicit allowlist was not recognized")
	}
	for _, port := range []int{80, 443, 9200, 9201, 9202} {
		if !policy.Allows(port) {
			t.Errorf("authorized port %d was denied", port)
		}
	}
	for _, port := range []int{22, 8080, 9203} {
		if policy.Allows(port) {
			t.Errorf("unauthorized port %d was allowed", port)
		}
	}
}

func TestParseTaskPortPolicyExclusionList(t *testing.T) {
	policy, err := parseTaskPortPolicy("", "除了以下端口：2121、3000、3306、5432、27018。其他端口可测。")
	if err != nil {
		t.Fatal(err)
	}
	if !policy.Explicit() {
		t.Fatal("explicit exclusion list was not recognized")
	}
	for _, port := range []int{2121, 3000, 3306, 5432, 27018} {
		if policy.Allows(port) {
			t.Errorf("excluded port %d was allowed", port)
		}
	}
	if !policy.Allows(8080) {
		t.Fatal("non-excluded port was denied")
	}
}

func TestParseTaskPortPolicyAllowedAndExcludedTCPPortLists(t *testing.T) {
	policy, err := parseTaskPortPolicy("", "允许 TCP 端口：80,443,9200。排除 TCP 端口：22,2121。")
	if err != nil {
		t.Fatal(err)
	}
	for _, port := range []int{80, 443, 9200} {
		if !policy.Allows(port) {
			t.Errorf("authorized TCP port %d was denied", port)
		}
	}
	for _, port := range []int{22, 2121, 8080} {
		if policy.Allows(port) {
			t.Errorf("unauthorized TCP port %d was allowed", port)
		}
	}
}

func TestParseTaskPortPolicyTargetTCPPortScope(t *testing.T) {
	policy, err := parseTaskPortPolicy(
		"目标仅限该单一 IP 的 TCP 端口：80,443,9200-9201。禁止访问该 IP 的其他端口及任何其他主机。",
		"逐一对范围内端口执行只读观察。",
	)
	if err != nil {
		t.Fatal(err)
	}
	for _, port := range []int{80, 443, 9200, 9201} {
		if !policy.Allows(port) {
			t.Errorf("listed TCP port %d was denied", port)
		}
	}
	for _, port := range []int{22, 8080, 9202} {
		if policy.Allows(port) {
			t.Errorf("unlisted TCP port %d was allowed", port)
		}
	}
}

func TestParseTaskPortPolicyFindsListAfterScopedPortDescription(t *testing.T) {
	const ports = "80,135,139,445,1433,3389,4433,4434,6379,7001,7003,7879,8080,8081,8082,8291,8989,9000,9080,9081,9082,9083,9084,9085,9090,9091,9092,9093,9094,9095,9096,9098,9099,9190,9191,9192,9193,9194,9195,9196,9197,9198,9199,9200,9201,9202,9203,9204,9205,9206,9207,9208,9209,9210,9211,9213,9214,9215,9217,9218,9219,9220,9221,9222,9223,9224,9225,9226,9291,9292,9293,9294,9295,9296,9297,9298,9299,9301,9302,9303,9304,10000,18001,18002,18003,18004,18005,18006,18080,18791,62311"
	description := "仅在用户授权的蜜罐靶场 192.168.10.205 上开展本任务。"
	goal := "对以下 91 个 TCP 端口逐一进行服务识别和有限只读行为观察：" + ports + "。禁止访问其他主机。"

	policy, err := parseTaskPortPolicy(description, goal)
	if err != nil {
		t.Fatal(err)
	}
	if !policy.Explicit() {
		t.Fatal("explicit port scope was not recognized")
	}
	if len(policy.allowed) != 91 {
		t.Fatalf("expected 91 authorized ports, got %d", len(policy.allowed))
	}
	for _, port := range []int{80, 9291, 10000, 18791, 62311} {
		if !policy.Allows(port) {
			t.Errorf("listed target port %d was denied", port)
		}
	}
	for _, port := range []int{22, 2121, 2181, 3000, 3306, 5432, 5433, 5672, 5673, 5984, 6380, 6381, 7004, 8084, 8085, 8086, 8089, 8500, 8888, 8889, 9001, 11211, 15672, 15673, 27017, 27018} {
		if policy.Allows(port) {
			t.Errorf("unlisted target port %d was allowed", port)
		}
	}
}

func TestParseTaskPortPolicyIgnoresNegatedAllowMarkers(t *testing.T) {
	for name, goal := range map[string]string{
		"chinese": "授权端口：80,443。对每个授权端口逐项观察。禁止访问未授权端口和未授权 TCP 端口。",
		"english": "allowed ports: 80,443. Do not access disallowed ports or unauthorized ports.",
	} {
		t.Run(name, func(t *testing.T) {
			policy, err := parseTaskPortPolicy("", goal)
			if err != nil {
				t.Fatal(err)
			}
			for _, port := range []int{80, 443} {
				if !policy.Allows(port) {
					t.Errorf("authorized port %d was denied", port)
				}
			}
			for _, port := range []int{22, 8080} {
				if policy.Allows(port) {
					t.Errorf("unlisted port %d was allowed", port)
				}
			}
		})
	}
}

func TestParseTaskPortPolicyIgnoresScopeTermsInProse(t *testing.T) {
	policy, err := parseTaskPortPolicy("", "对每个授权端口逐项观察，并记录未授权端口拦截情况。")
	if err != nil {
		t.Fatal(err)
	}
	if policy.Explicit() {
		t.Fatalf("prose was treated as an explicit port policy: %+v", policy)
	}
}

func TestParseTaskPortPolicyIgnoresCommaAfterScopeTermInProse(t *testing.T) {
	policy, err := parseTaskPortPolicy(
		"授权 TCP 端口：80,443。",
		"仅访问列明端口，不访问其他主机或任何排除端口，不跟随外部重定向。",
	)
	if err != nil {
		t.Fatal(err)
	}
	for _, port := range []int{80, 443} {
		if !policy.Allows(port) {
			t.Errorf("authorized port %d was denied", port)
		}
	}
	for _, port := range []int{22, 8080} {
		if policy.Allows(port) {
			t.Errorf("unlisted port %d was allowed", port)
		}
	}
}

func TestParseTaskPortPolicyIntersectsMultipleAllowLists(t *testing.T) {
	policy, err := parseTaskPortPolicy("允许端口：80,443。", "授权端口：80,8080。")
	if err != nil {
		t.Fatal(err)
	}
	if !policy.Allows(80) {
		t.Fatal("port present in both allowlists was denied")
	}
	for _, port := range []int{443, 8080} {
		if policy.Allows(port) {
			t.Errorf("port %d outside the intersection of allowlists was allowed", port)
		}
	}
}

func TestParseTaskPortPolicyEmptyAllowlistIntersectionDeniesAllPorts(t *testing.T) {
	policy, err := parseTaskPortPolicy("允许端口：80。", "授权端口：443。")
	if err != nil {
		t.Fatal(err)
	}
	for _, port := range []int{80, 443, 8080} {
		if policy.Allows(port) {
			t.Errorf("port %d was allowed despite an empty allowlist intersection", port)
		}
	}
}

func TestAppendTaskPortPolicySQLUsesBoundPortArrays(t *testing.T) {
	policy, err := parseTaskPortPolicy("", "授权端口：80,443。排除端口：443。")
	if err != nil {
		t.Fatal(err)
	}
	where, args := appendTaskPortPolicySQL(policy, "target_port", "task_id=$1", []any{int64(12)})
	if where != "task_id=$1 AND target_port = ANY($2::bigint[]) AND NOT (target_port = ANY($3::bigint[]))" {
		t.Fatalf("unexpected scoped SQL: %s", where)
	}
	if len(args) != 3 || args[0] != int64(12) {
		t.Fatalf("unexpected SQL arguments: %#v", args)
	}
	allowed, ok := args[1].([]int64)
	if !ok || len(allowed) != 2 || allowed[0] != 80 || allowed[1] != 443 {
		t.Fatalf("unexpected allowlist argument: %#v", args[1])
	}
	excluded, ok := args[2].([]int64)
	if !ok || len(excluded) != 1 || excluded[0] != 443 {
		t.Fatalf("unexpected exclusion argument: %#v", args[2])
	}
}

func TestParseTaskPortPolicyMalformedScopeFailsClosed(t *testing.T) {
	for _, goal := range []string{
		"授权端口：80,,443",
		"allowed ports:",
		"排除端口：22-21",
	} {
		if _, err := parseTaskPortPolicy("", goal); err == nil {
			t.Errorf("malformed explicit scope %q was accepted", goal)
		}
	}
}

func TestParseTaskPortPolicyLeavesUnrestrictedTasksUnchanged(t *testing.T) {
	policy, err := parseTaskPortPolicy("做渗透测试", "寻找目标漏洞并形成报告")
	if err != nil {
		t.Fatal(err)
	}
	if policy.Explicit() || !policy.Allows(22) || !policy.Allows(65535) {
		t.Fatalf("unrestricted task port policy changed: %+v", policy)
	}
}
