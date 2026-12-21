package server

import (
	"context"
	"encoding/json"
	"errors"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/wpsec/ARTEX-local/intercept"
)

func TestFallbackJudgeKeepsReviewForUncertainCalls(t *testing.T) {
	pg := openSandboxIntegrationDB(t)
	pg.SetMaxOpenConns(1)
	if _, err := pg.Exec("CREATE TEMP TABLE settings (LIKE public.settings INCLUDING ALL)"); err != nil {
		t.Fatal(err)
	}
	reviewer := intercept.New(pg)
	if err := reviewer.SetJudgeConfig(intercept.JudgeConfig{
		Enabled: true, FailAction: "deny", AskTimeoutSeconds: 90, AskTimeoutAction: "deny",
	}); err != nil {
		t.Fatal(err)
	}
	before := reviewer.GetJudgeConfig()
	// These strings are review inputs only. No shell or HTTP client is involved.
	cases := []struct{ tool, args string }{
		{"Write", `{"file_path":"fixture.txt","content":"synthetic"}`},
		{"Bash", `{"command":"cat fixture.txt > result.txt"}`},
		{"Bash", `{"command":"ls | tee result.txt"}`},
		{"Bash", `{"command":"cat $INPUT"}`},
		{"Bash", `{"command":"rm -- fixture.txt"}`},
		{"Bash", `{"command":"chmod 600 fixture.txt"}`},
		{"Bash", `{"command":"unknown-fixture-command"}`},
		{"WebFetch", `{"method":"POST","url":"/fixture"}`},
		{"WebFetch", `{"method":"GET","url":"/fixture","body":"synthetic"}`},
	}
	var calls atomic.Int32
	reviewer.SetReviewer(func(_ context.Context, _ int64, _ string, input intercept.ReviewInput) (intercept.Decision, error) {
		calls.Add(1)
		if input.Background != nil {
			switch input.Background.Text {
			case "fixture 41":
				return intercept.Decision{Action: "ask"}, nil
			case "fixture 42":
				return intercept.Decision{Action: "deny"}, nil
			}
		}
		return intercept.Decision{}, errors.New("missing task-local review context")
	})
	var wg sync.WaitGroup
	for _, tc := range cases {
		for taskID, want := range map[string]string{"41": "ask", "42": "deny"} {
			wg.Go(func() {
				ctx := intercept.WithTaskContext(t.Context(), taskID, "fixture", nil)
				ctx = intercept.WithReviewContext(ctx, "", intercept.ReviewBackground{
					Source: intercept.BackgroundUserMessage, Text: "fixture " + taskID,
				})
				decision, reviewed := reviewer.Judge(ctx, tc.tool, json.RawMessage(tc.args))
				if !reviewed || decision.Action != want || decision.RuleID != 0 || decision.ModelFallback {
					t.Errorf("%s: missing review or decision shared across tasks", tc.tool)
				}
				if want == "ask" && (!decision.TimeoutEnabled || decision.TimeoutAction != "deny" || decision.TimeoutSeconds != 90) {
					t.Error("human approval timeout changed")
				}
			})
		}
	}
	wg.Wait()
	if int(calls.Load()) != 2*len(cases) || reviewer.GetJudgeConfig() != before {
		t.Fatal("review was skipped or judge settings changed")
	}
	private := errors.New("private-fixture\nmock-provider-detail")
	for _, tc := range []struct {
		err  error
		want string
	}{
		{private, "模型审批失败"},
		{errors.Join(private, context.DeadlineExceeded), "模型审批超时"},
		{errors.Join(private, context.Canceled), "模型审批已取消"},
	} {
		reviewer.SetReviewer(func(context.Context, int64, string, intercept.ReviewInput) (intercept.Decision, error) {
			return intercept.Decision{Message: private.Error()}, tc.err
		})
		for _, action := range []string{"deny", "ask"} {
			cfg := before
			cfg.FailAction = action
			if err := reviewer.SetJudgeConfig(cfg); err != nil {
				t.Fatal(err)
			}
			decision, reviewed := reviewer.Judge(t.Context(), "Write", json.RawMessage(cases[0].args))
			if !reviewed || !decision.ModelFallback || decision.Action != action {
				t.Fatal("review failure did not preserve the configured action")
			}
			if decision.Message != "[模型] "+tc.want+"，按失败策略处理" {
				t.Fatal("unexpected review history message or provider detail leaked")
			}
			if action == "ask" && (!decision.TimeoutEnabled || decision.TimeoutSeconds != 90 || decision.TimeoutAction != "deny") {
				t.Fatal("fallback lost the human review timeout")
			}
		}
	}
}
