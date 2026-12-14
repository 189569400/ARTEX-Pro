package agent

import (
	"strings"
	"testing"

	"github.com/wpsec/ARTEX-local/db"
)

func TestRenderConstraintsUsesEnforcedSummaryOnce(t *testing.T) {
	block := renderConstraints([]db.Constraint{
		{Kind: "allow", Enforcement: db.ConstraintTargetPort, Text: "80-90"},
		{Kind: "deny", Enforcement: db.ConstraintAI, Text: "禁止修改数据"},
	}, "仅限 80-88")
	if strings.Contains(block, "80-90") || strings.Count(block, "80-88") != 1 || !strings.Contains(block, "禁止修改数据") {
		t.Fatal(block)
	}
	if renderConstraints(nil, "") != "" || renderConstraints(nil, "禁止全部目标端口") == "" {
		t.Fatal("incorrect empty scope handling")
	}
}
