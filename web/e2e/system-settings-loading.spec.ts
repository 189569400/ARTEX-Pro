import { expect, type Page, test } from "@playwright/test";

import { authCookieName } from "../src/lib/auth-cookie";
import { randomUUID } from "node:crypto";

test.beforeEach(async ({ context, baseURL }) => {
  if (!baseURL) throw new Error("Playwright baseURL is required");

  const token = randomUUID();
  await context.addCookies([{ name: authCookieName(new URL(baseURL).port), value: token, url: baseURL }]);
  await context.addInitScript((value) => localStorage.setItem("artex_token", value), token);
});

test("系统配置等待接口响应时不显示默认开关值", async ({ page }) => {
  let settingsRequests = 0;
  await page.route("**/api/**", async (route) => {
    const { pathname } = new URL(route.request().url());
    if (pathname === "/api/settings") {
      settingsRequests += 1;
      await new Promise((resolve) => setTimeout(resolve, 400));
      await route.fulfill({
        json: {
          traffic_capture: true,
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
          honeypot_avoidance_runner_available: false,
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

  await page.goto("/system/settings");
  await expect(page.getByRole("status", { name: "正在读取系统配置" })).toBeVisible();
  await expect(page.getByText("已关闭 · 不记录、不注入代理", { exact: true })).toBeHidden();
  await expect(page.getByText("已开启 · 正在记录流量并注入代理", { exact: true })).toBeVisible();
  expect(settingsRequests).toBe(1);
});

test("无新增发现提醒默认关闭，保存和刷新后保持选择", async ({ page }) => {
  const settings: Record<string, unknown> = {};
  const writes: unknown[] = [];
  await page.route("**/api/**", async (route) => {
    const request = route.request();
    const path = new URL(request.url()).pathname;
    if (path === "/api/settings") {
      if (request.method() === "PUT") {
        const patch = request.postDataJSON();
        writes.push(patch);
        Object.assign(settings, patch);
      }
      await route.fulfill({ json: settings });
      return;
    }
    await route.fulfill({ json: path === "/api/intercept/pending" ? [] : {} });
  });
  await page.goto("/system/settings?section=agent");
  const minutes = page.getByLabel("提醒窗口（分钟）");
  const pause = page.getByRole("switch", { name: "提醒时自动暂停任务并冻结沙箱" });
  const save = page.getByRole("button", { name: "保存提醒设置" });
  await expect(minutes).toHaveValue("0");
  await expect(pause).toBeDisabled();
  await minutes.fill("-1");
  await expect(save).toBeDisabled();
  await minutes.fill("30");
  await expect(pause).not.toBeChecked();
  await pause.click();
  await save.click();
  await expect.poll(() => writes.length).toBe(1);
  expect(writes[0]).toEqual({ low_yield_minutes: 30, low_yield_auto_pause: true });
  await page.reload();
  await expect(minutes).toHaveValue("30");
  await expect(pause).toBeChecked();
  await minutes.fill("0");
  await expect(pause).toBeDisabled();
  await save.click();
  await expect.poll(() => writes.length).toBe(2);
  expect(writes[1]).toEqual({ low_yield_minutes: 0, low_yield_auto_pause: false });
});

async function mockSections(page: Page) {
  const writes: string[] = [];
  const providers: { id: string; name: string; configured: boolean }[] = [];
  let providerReads = 0;
  await page.route("**/api/**", async (route) => {
    const request = route.request();
    const { pathname } = new URL(request.url());
    if (request.method() !== "GET") writes.push(pathname);
    if (pathname === "/api/cyberspace-search/providers") {
      providerReads++;
      await route.fulfill({ json: { providers } });
    } else if (pathname === "/api/settings") {
      await route.fulfill({ json: { traffic_capture: true, workers: 3, web_search_enabled: true } });
    } else if (pathname === "/api/update/check") {
      await route.fulfill({ json: { has_update: true, latest: "v2.0.0", current: "1.0.0" } });
    } else {
      await route.fulfill({ json: pathname === "/api/intercept/pending" ? [] : {} });
    }
  });
  return { writes, providers, providerReads: () => providerReads };
}

test("配置按组导航，保留草稿并支持历史记录与刷新", async ({ page }) => {
  const requests = await mockSections(page);
  await page.goto("/system/settings?section=unknown");
  const nav = page.getByRole("navigation", { name: "系统配置分类" });
  await expect(nav.getByRole("heading")).toHaveText(["网络与搜索", "任务与执行", "系统与偏好"]);
  await expect(nav.getByRole("link")).toHaveCount(8);
  await expect(page.getByRole("link", { name: "系统配置", exact: true })).toHaveAttribute("data-active", "true");
  await expect(nav.getByRole("link", { name: "流量与代理" })).toHaveAttribute("aria-current", "page");
  await expect(page.locator('a[href*="/system/cyberspace-search"]')).toHaveCount(0);
  await page.getByLabel("代理地址", { exact: true }).fill("draft");
  await nav.getByRole("link", { name: "网络搜索", exact: true }).click();
  await expect(page.getByLabel("搜索来源")).toBeVisible();
  await expect(page.getByLabel("代理地址", { exact: true })).toBeHidden();
  expect(requests.providerReads()).toBe(0);
  await nav.getByRole("link", { name: "网络空间搜索引擎" }).click();
  await expect(page.getByRole("list", { name: "搜索引擎配置" })).toBeVisible();
  await expect(page.getByText("暂无可配置的网络空间搜索引擎")).toBeVisible();
  // 开发模式可能重复挂载，只有用例显式更新数据后，重新加载才应看到供应商。
  requests.providers.push({ id: "fixture", name: "测试供应商", configured: false });
  await page.getByRole("button", { name: "重新加载" }).click();
  await expect(page.getByRole("button", { name: "配置 测试供应商" })).toBeVisible();
  await page.goBack();
  await expect(page.getByLabel("搜索来源")).toBeVisible();
  await page.goBack();
  await expect(page.getByLabel("代理地址", { exact: true })).toHaveValue("draft");
  await nav.getByRole("link", { name: "Agent 运行" }).click();
  await expect(page).toHaveURL(/\?section=agent$/);
  await page.reload();
  await expect(page.getByLabel("工作 Agent 并发数")).toHaveValue("3");
  await expect(page.getByRole("switch", { name: "noa 上下文压缩" })).toBeChecked();
  await page.getByTitle(/发现新版本/).click();
  await expect(page.getByText("当前版本", { exact: true })).toBeVisible();
  expect(requests.writes).toEqual([]);
});

test("窄屏通过分组选择器切换二级配置", async ({ page }) => {
  await page.setViewportSize({ width: 375, height: 800 });
  const requests = await mockSections(page);
  await page.goto("/system/settings");
  const selector = page.getByRole("combobox", { name: "选择配置项" });
  await expect(selector.locator("optgroup")).toHaveCount(3);
  await selector.selectOption("scripts");
  await expect(page.getByLabel("Python 解释器路径")).toBeVisible();
  await selector.selectOption("chat");
  await expect(page.getByLabel("发送方式")).toBeVisible();
  await selector.selectOption("cyberspace-search");
  await expect(page.getByRole("list", { name: "搜索引擎配置" })).toBeVisible();
  expect(requests.writes).toEqual([]);
});

test("顶栏搜索可直接打开网络空间搜索引擎配置", async ({ page }) => {
  await mockSections(page);
  await page.goto("/system/settings");
  await page.getByRole("button", { name: /Search/ }).click();
  const dialog = page.getByRole("dialog");
  await dialog.getByRole("combobox").fill("网络空间");
  await dialog.getByRole("option", { name: "网络空间搜索引擎" }).click();
  await expect(page.getByRole("list", { name: "搜索引擎配置" })).toBeVisible();
});

test("旧书签跳转到系统配置，常规配置加载失败时仍可访问供应商列表", async ({ page }) => {
  await mockSections(page);
  await page.route("**/api/settings", (route) => route.fulfill({ status: 503, json: { error: "暂时不可用" } }));
  await page.goto("/system/cyberspace-search");
  await expect(page).toHaveURL(/\/system\/settings\/?\?section=cyberspace-search$/);
  await expect(page.getByRole("heading", { name: "系统配置", exact: true })).toBeVisible();
  await expect(page.getByRole("list", { name: "搜索引擎配置" })).toBeVisible();
  await page.getByRole("link", { name: "流量与代理" }).click();
  const panel = page.getByRole("region", { name: "流量与代理" });
  await expect(panel.getByRole("alert")).toContainText("读取系统配置失败");
  await expect(page.getByRole("button", { name: "重试" })).toBeVisible();
});

test("未配置 Runner 时自动显示默认配额，不改写任务隔离策略", async ({ page }) => {
  const requests = await mockSections(page);
  await page.goto("/system/settings?section=sandbox");
  await expect(page.locator("#honeypot-avoidance")).toBeChecked();
  await expect(page.getByText("已开启 · 未配置专用 Runner，无法创建隔离任务")).toBeVisible();
  await expect(page.getByLabel("逻辑 CPU 核数")).toHaveValue("1");
  await expect(page.getByLabel("内存上限（GiB）")).toHaveValue("1");
  await expect(page.getByLabel("最大进程/线程数")).toHaveValue("256");
  await expect(page.getByLabel("单任务证据总量（GiB）")).toHaveValue("2");
  await expect(page.getByLabel("单任务最多证据文件数")).toHaveValue("256");
  await expect(page.getByRole("button", { name: "保存沙箱配置" })).toBeEnabled();
  expect(requests.writes).toEqual([]);
});
