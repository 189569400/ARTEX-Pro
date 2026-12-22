import type { TaskTargetHoneypot, TaskTargetHoneypotLLMAssessment } from "./types";

export const TARGET_HONEYPOT_SIGNAL_LABELS: Record<TaskTargetHoneypot["signal"], string> = {
  operator_review: "操作员复核",
  deception_fingerprint: "诱饵指纹",
  interaction_trap: "交互陷阱",
  malicious_file_delivery: "恶意文件投递",
  inconsistent_service: "服务行为不一致",
  corroborated_behavior: "独立行为证据已收敛",
  service_observation: "原始服务观测",
};

// 模型结论与任务处置是不同的记录，不能用处置标签替代模型结论。
export function targetHoneypotAssessmentLabel(
  assessment?: Pick<TaskTargetHoneypotLLMAssessment, "state" | "assessment">,
): string | null {
  if (assessment?.state !== "displayed") return null;
  switch (assessment.assessment) {
    case "confirmed_honeypot":
      return "已确认蜜罐";
    case "suspected":
      return "疑似蜜罐";
    case "normal":
      return "正常服务解释（不能证明服务为真实实现）";
    case "inconclusive":
      return "无结论";
    case "needs_verification":
      return "需要独立核验";
    default:
      return null;
  }
}

const PROBE_ERRORS: Record<NonNullable<TaskTargetHoneypot["probe_error_class"]>, string> = {
  runner_unavailable: "专用 Runner 不可用",
  runner_transport: "与专用 Runner 通信失败",
  runner_rejected: "专用 Runner 拒绝请求",
  probe_timeout: "探测超时",
  probe_cancelled: "任务取消导致探测中断",
  probe_response_error: "目标响应采集失败",
  coverage_persist_failed: "保存采集状态失败",
  probe_interrupted: "探测执行中断",
  runner_error: "探测链路发生未分类错误",
};

export function targetHoneypotProbeCoverage(risk: {
  signal: TaskTargetHoneypot["signal"];
  probe_status?: TaskTargetHoneypot["probe_status"];
  probe_attempts?: number;
  probe_error_class?: TaskTargetHoneypot["probe_error_class"];
}): { label: string; className: string; detail?: string; title?: string } | null {
  if (risk.signal !== "service_observation") return null;
  const muted = "rounded bg-muted px-1.5 py-0.5 text-muted-foreground text-xs";
  const pending = "rounded bg-sky-500/10 px-1.5 py-0.5 text-sky-700 text-xs dark:text-sky-300";
  switch (risk.probe_status) {
    case "not_applicable":
      return { label: "采集不适用", className: muted };
    case "pending":
      return { label: "待采集", className: pending };
    case "running":
      return { label: "正在采集", className: pending };
    case "observed":
      return {
        label: "响应已采集",
        className: "rounded bg-emerald-500/10 px-1.5 py-0.5 text-emerald-700 text-xs dark:text-emerald-300",
      };
    case "no_response":
      return {
        label: "未收到响应，原因未确定",
        className: muted,
        title: "未收到响应不能证明目标不可达或应用层后端不可用。",
      };
    case "failed": {
      const code = risk.probe_error_class;
      const reason = code && Object.hasOwn(PROBE_ERRORS, code) ? PROBE_ERRORS[code] : undefined;
      const attempts = risk.probe_attempts;
      return {
        label: attempts && attempts > 0 ? `采集失败（尝试 ${attempts} 次）` : "采集失败",
        className: "rounded bg-amber-500/15 px-1.5 py-0.5 text-amber-700 text-xs dark:text-amber-300",
        detail: reason ?? "失败原因未记录",
        title: reason ? `${reason}（${code}）` : undefined,
      };
    }
    default:
      return { label: "采集状态未知", className: muted };
  }
}
