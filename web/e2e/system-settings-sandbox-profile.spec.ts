import { expect, type Page, test } from "@playwright/test";

import { authCookieName } from "../src/lib/auth-cookie";
import { randomUUID } from "node:crypto";

const sandboxProfile = {
  cpu_cores: 1,
  memory_gib: 1,
  pids: 256,
  artifact_total_gib: 2,
  artifact_max_files: 256,
};

const initialSettings = {
  traffic_capture: false,
  agent_traffic_binding: false,
  web_search_enabled: false,
  web_search_backend: "ddgs",
  brave_key_set: false,
  tavily_key_set: false,
  global_proxy: "",
  web_search_proxy: "",
  python_interpreter: "/usr/bin/python3",
  workers: 3,
  constraints_inject_planner: true,
  constraints_inject_worker: true,
  noa_compaction: false,
  honeypot_avoidance_enabled: false,
  honeypot_avoidance_runner_available: true,
  sandbox_profile: sandboxProfile,
};

async function mockSettings(page: Page, sandboxProfileApply: Record<string, unknown>) {
  let savedPatch: Record<string, unknown> | undefined;
  await page.route("**/api/**", async (route) => {
    const request = route.request();
    const { pathname } = new URL(request.url());
    if (pathname === "/api/settings" && request.method() === "GET") {
      await route.fulfill({ json: initialSettings });
      return;
    }
    if (pathname === "/api/settings" && request.method() === "PUT") {
      savedPatch = request.postDataJSON() as Record<string, unknown>;
      await route.fulfill({
        json: {
          ...initialSettings,
          ...savedPatch,
          sandbox_profile_apply: sandboxProfileApply,
        },
      });
      return;
    }
    if (pathname === "/api/intercept/pending") {
      await route.fulfill({ json: [] });
      return;
    }
    await route.fulfill({ json: {} });
  });
  return () => savedPatch;
}

test.beforeEach(async ({ context, baseURL }) => {
  if (!baseURL) throw new Error("Playwright baseURL is required");

  const token = randomUUID();
  await context.addCookies([{ name: authCookieName(new URL(baseURL).port), value: token, url: baseURL }]);
  await context.addInitScript((value) => localStorage.setItem("artex_token", value), token);
});

test("保留显式关闭的 noa 设置，切换时只保存当前开关", async ({ page }) => {
  const readSavedPatch = await mockSettings(page, {});
  await page.goto("/system/settings?section=agent");
  const noa = page.getByRole("switch", { name: "noa 上下文压缩" });
  await expect(noa).toBeEnabled();
  await expect(noa).not.toBeChecked();
  expect(readSavedPatch()).toBeUndefined();
  await noa.click();
  await expect.poll(readSavedPatch).toEqual({ noa_compaction: true });
  await expect(noa).toBeChecked();
});

test("保留显式关闭的沙箱总开关，重新开启只提交隔离设置", async ({ page }) => {
  const readSavedPatch = await mockSettings(page, {});
  await page.goto("/system/settings?section=sandbox");
  const isolation = page.locator("#honeypot-avoidance");
  await expect(isolation).toBeEnabled();
  await expect(isolation).not.toBeChecked();
  expect(readSavedPatch()).toBeUndefined();
  await isolation.click();
  await expect.poll(readSavedPatch).toEqual({ honeypot_avoidance_enabled: true });
  await expect(isolation).toBeEnabled();
  await expect(isolation).toBeChecked();
});

test("保存沙箱资源后显示即时应用与等待状态", async ({ page }) => {
  const readSavedPatch = await mockSettings(page, {
    applied_task_ids: [41],
    pending_task_ids: [42],
    failed_tasks: [],
  });

  await page.goto("/system/settings");
  await page.getByLabel("代理地址", { exact: true }).fill("draft");
  await page.getByRole("link", { name: "沙箱隔离", exact: true }).click();
  await expect(page.getByRole("button", { name: "保存沙箱配置" })).toBeEnabled();
  await page.getByLabel("逻辑 CPU 核数").fill("2");
  await page.getByRole("button", { name: "保存沙箱配置" }).click();

  await expect(
    page.getByText("沙箱配置已保存；即时更新 1 个活动 Runner，1 个任务会在 Runner 启动前应用"),
  ).toBeVisible();
  expect(readSavedPatch()).toEqual({
    sandbox_profile: {
      ...sandboxProfile,
      cpu_cores: 2,
    },
  });
  await expect(page.getByLabel("逻辑 CPU 核数")).toHaveValue("2");
  await page.getByRole("link", { name: "流量与代理", exact: true }).click();
  await expect(page.getByLabel("代理地址", { exact: true })).toHaveValue("draft");
});

test("Runner 即时更新失败时显示失败任务并提示阻止新请求", async ({ page }) => {
  await mockSettings(page, {
    applied_task_ids: [],
    pending_task_ids: [],
    failed_tasks: [{ task_id: 9041, error: "Runner unavailable" }],
  });

  await page.goto("/system/settings?section=sandbox");
  await expect(page.getByRole("button", { name: "保存沙箱配置" })).toBeEnabled();
  await page.getByLabel("逻辑 CPU 核数").fill("2");
  await page.getByRole("button", { name: "保存沙箱配置" }).click();

  await expect(
    page.getByText(
      "配置已保存；即时更新 0 个 Runner，0 个等待 Runner 启动。1 个 Runner 更新失败（任务 9041）；失败任务的新工具请求会在限额更新成功前被阻止。",
    ),
  ).toBeVisible();
});
