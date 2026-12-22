// @ts-expect-error Node 直接加载 TypeScript 源文件，需要保留扩展名。
import { targetHoneypotAssessmentLabel, targetHoneypotProbeCoverage } from "./target-honeypot-labels.ts";
import assert from "node:assert/strict";
import test from "node:test";

const observation = { signal: "service_observation" } as const;

test("无响应、未采集和缺失状态分别显示", () => {
  const labels = {
    no_response: "未收到响应，原因未确定",
    not_applicable: "采集不适用",
    pending: "待采集",
    running: "正在采集",
    observed: "响应已采集",
  };
  for (const status of Object.keys(labels) as (keyof typeof labels)[]) {
    assert.equal(targetHoneypotProbeCoverage({ ...observation, probe_status: status })?.label, labels[status]);
  }
  assert.equal(targetHoneypotProbeCoverage(observation)?.label, "采集状态未知");
  assert.equal(targetHoneypotProbeCoverage({ signal: "operator_review" }), null);
});

test("采集失败只显示已记录的原因和尝试次数", () => {
  const failed = { ...observation, probe_status: "failed" } as const;
  const missing = targetHoneypotProbeCoverage(failed);
  assert.equal(missing?.label, "采集失败");
  assert.equal(missing?.detail, "失败原因未记录");
  assert.equal(missing?.title, undefined);
  const interrupted = targetHoneypotProbeCoverage({
    ...failed,
    probe_attempts: 3,
    probe_error_class: "probe_interrupted",
  });
  assert.equal(interrupted?.label, "采集失败（尝试 3 次）");
  assert.equal(interrupted?.title, "探测执行中断（probe_interrupted）");
});

test("无结论、待核验和正常服务解释分开展示", () => {
  const state = "displayed";
  assert.equal(targetHoneypotAssessmentLabel({ state, assessment: "inconclusive" }), "无结论");
  assert.equal(targetHoneypotAssessmentLabel({ state, assessment: "needs_verification" }), "需要独立核验");
  assert.equal(
    targetHoneypotAssessmentLabel({ state, assessment: "normal" }),
    "正常服务解释（不能证明服务为真实实现）",
  );
  assert.equal(targetHoneypotAssessmentLabel({ state: "shadow", assessment: "normal" }), null);
  assert.equal(targetHoneypotAssessmentLabel({ state: "failed" }), null);
  assert.equal(targetHoneypotAssessmentLabel(), null);
});
