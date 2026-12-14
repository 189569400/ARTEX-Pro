import { randomUUID } from "node:crypto";

import { expect, test } from "@playwright/test";

import { authCookieName } from "../src/lib/auth-cookie";

test("task constraints preview, enforce and review grouped or raw events", async ({ page, context, baseURL }) => {
  if (!baseURL) throw new Error("Playwright baseURL is required");
  const value = randomUUID();
  await context.addCookies([{ name: authCookieName(new URL(baseURL).port), value, url: baseURL }]);
  await context.addInitScript((key) => localStorage.setItem("artex_token", key), value);
  const rules: Array<{ id: string; text: string; enforcement: string; kind: string }> = [];
  await page.route("**/api/**", async (route) => {
    const request = route.request();
    const url = new URL(request.url());
    const path = url.pathname;
    let json: unknown = {};
    if (path === "/api/tasks/42") {
      json = { id: "42", name: "合成任务", description: "本地验证", goal: "验证任务约束", status: "created" };
    } else if (path.startsWith("/api/exploration/")) {
      json = [];
    } else if (path.endsWith("/scope")) {
      json = { scope: [] };
    } else if (path.endsWith("/goals")) {
      json = { goals: [] };
    } else if (path.endsWith("/by-model")) {
      json = { models: [] };
    } else if (path.endsWith("/intercept-rules")) {
      json = { rules: [] };
    } else if (path.endsWith("/constraints/preview-ports")) {
      json = { state: "restricted", allow: [], deny: ["4567", "7000-7002"] };
    } else if (path.endsWith("/constraints")) {
      if (request.method() === "POST") {
        rules.push({ ...request.postDataJSON(), id: "1" });
        json = rules[0];
      } else {
        json = { constraints: rules, inject_worker: false, port_summary: rules.length ? "禁止 4567, 7000-7002" : "" };
      }
    } else if (path.endsWith("/security-events")) {
      expect(url.searchParams.get("environment_only")).toBe("true");
      const grouped = url.searchParams.get("grouped") === "true";
      const count = grouped ? 1 : 2;
      const events = Array.from({ length: count }, (_, i) => ({
        id: i + 1,
        task_id: 42,
        source: "sandbox_egress",
        event_type: "sandbox_egress_denied",
        severity: "warning",
        category: "scope",
        target_host: "192.0.2.1",
        target_port: 4567,
        occurrence: grouped ? 2 : 1,
        created_at: "2026-12-14T02:00:00Z",
      }));
      json = { events, total: count, page: 0, size: 5 };
    }
    await route.fulfill({ json });
  });

  await page.goto("/function/tasks/detail?id=42&tab=overview");
  await expect(page.getByText(/Worker 已关闭/)).toBeVisible();
  await page.getByLabel("约束内容", { exact: true }).fill("4567 和 7000 到 7002 留给其他业务，别碰");
  await page.getByRole("button", { name: "提取端口" }).click();
  await page.getByRole("button", { name: "填入禁止端口" }).click();
  expect(rules).toHaveLength(0);
  const panel = page.getByRole("tabpanel", { name: "规则管理" });
  await expect(panel.getByLabel("约束执行方式")).toHaveValue("target_port");
  await panel.getByRole("button", { name: "添加", exact: true }).click();
  await expect(panel.getByText(/禁止 4567, 7000-7002/)).toBeVisible();
  expect(rules).toEqual([{ id: "1", kind: "deny", enforcement: "target_port", text: "4567,7000-7002" }]);
  await page.getByRole("tab", { name: "资产规则" }).click();
  await expect(page.getByText(/暂无任务级规则/)).toBeVisible();
  await page.getByRole("tab", { name: "安全审计记录" }).click();
  await expect(page.getByText("触发 2 次")).toBeVisible();
  await page.getByRole("switch", { name: "合并重复事件" }).click();
  await expect(page.getByText("网络出口访问被拒绝")).toHaveCount(2);
});
