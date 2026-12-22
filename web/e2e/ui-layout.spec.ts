import { expect, type Locator, test } from "@playwright/test";

import { authCookieName } from "../src/lib/auth-cookie";
import { randomUUID } from "node:crypto";

const longSkillName = `regression-skill-${"long-name-".repeat(16)}`;
const task = {
  id: "73",
  name: "CI layout task",
  description: "Task action layout regression",
  goal: "Check fixed operation column layout",
  status: "running",
  created_at: new Date().toISOString(),
  created_unix: Math.floor(Date.now() / 1000),
  goals_total: 0,
  goals_met: 0,
  findings: { critical: 0, high: 0, medium: 0, low: 0 },
  in_flight: 0,
};

test.beforeEach(async ({ context, page, baseURL }) => {
  if (!baseURL) throw new Error("Playwright baseURL is required");
  const token = randomUUID();
  const name = authCookieName(new URL(baseURL).port);
  await context.addCookies([{ name, value: token, url: baseURL }]);
  await context.addInitScript((value) => {
    localStorage.setItem("artex_token", value);
  }, token);

  await page.route("**/api/**", async (route) => {
    const { pathname } = new URL(route.request().url());
    let response: Record<string, unknown> = {};

    if (pathname === "/api/skills") {
      response = {
        skills: [
          {
            name: longSkillName,
            description: "Layout regression fixture",
            files: [],
            calls: 0,
            tasks: 0,
            usage_agents: [],
            mcps: [],
          },
        ],
      };
    } else if (pathname === "/api/skills/missing") {
      response = { missing: [] };
    } else if (pathname === "/api/tasks") {
      response = { tasks: [task], active: task.id };
    } else if (pathname === "/api/task-categories") {
      response = { categories: [] };
    } else if (pathname === "/api/agents") {
      response = { agents: [] };
    } else if (pathname === "/api/mcp/servers") {
      response = { servers: [] };
    }

    await route.fulfill({
      status: 200,
      contentType: "application/json",
      body: JSON.stringify(response),
    });
  });
});

test("layout preferences use Chinese labels and retain their selection", async ({ page }) => {
  await page.goto("/function/tasks");
  const preferencesButton = page.getByRole("button", { name: "界面偏好" });
  await preferencesButton.click();
  const preferences = page.getByRole("dialog").filter({ hasText: "自定义主题、字体和页面布局。" });
  await expect(preferences.getByRole("radio")).toHaveText([
    "浅色",
    "深色",
    "跟随系统",
    "居中",
    "全宽",
    "固定在顶部",
    "随页面滚动",
    "内嵌",
    "标准",
    "悬浮",
    "仅保留图标",
    "完全收起",
  ]);
  await preferences.getByRole("radio", { name: "居中" }).click();
  await page.reload();
  await preferencesButton.click();
  await expect(preferences.getByRole("radio", { name: "居中" })).toBeChecked();
});

test("task list removes the active star and stops a paused task", async ({ page }) => {
  let status = "paused";
  const actions: string[] = [];
  await page.route("**/api/tasks", (route) =>
    route.fulfill({ json: { tasks: [{ ...task, status, honeypot_avoidance_enabled: true }], active: task.id } }),
  );
  await page.route(`**/api/tasks/${task.id}/control`, async (route) => {
    actions.push(route.request().postDataJSON().action);
    status = "stopped";
    await route.fulfill({ json: { id: task.id, status, paused: false, queued: false } });
  });

  await page.goto("/function/tasks");
  const row = page.getByRole("row").filter({ hasText: task.name });
  await expect(row.locator(".lucide-star")).toHaveCount(0);
  const protection = row.getByRole("img", { name: "已启用沙箱隔离与蜜罐识别" });
  await expect(protection).toBeVisible();
  const iconPosition = await protection.boundingBox();
  const taskNamePosition = await row.getByText(task.name, { exact: true }).boundingBox();
  expect(iconPosition?.x).toBeLessThan(taskNamePosition?.x ?? 0);
  await protection.hover();
  await expect(page.getByRole("tooltip")).toContainText("已启用沙箱隔离与蜜罐识别");
  const stop = row.getByRole("button", { name: `停止任务 #${task.id}` });
  const confirmation = page.getByRole("alertdialog", { name: "停止任务？" });
  await stop.click();
  await expect(confirmation).toContainText("任务停止后无法恢复");
  await confirmation.getByRole("button", { name: "取消", exact: true }).click();
  expect(actions).toEqual([]);
  await stop.click();
  await confirmation.getByRole("button", { name: "确认停止", exact: true }).click();
  await expect(row.getByText("已停止", { exact: true })).toBeVisible();
  await expect(row.getByRole("button", { name: `停止任务 #${task.id}` })).toBeDisabled();
  expect(actions).toEqual(["stop"]);
});

test("task status shows running and frozen sandboxes next to the task state", async ({ page }) => {
  const tasks = [
    { ...task, name: "运行样本", runner_exists: true, runner_active: true },
    {
      ...task,
      id: "72",
      name: "冻结样本的长任务名称用于检查置顶图标和状态列是否对齐",
      pinned: true,
      run_window: { start_at: "2026-12-01T08:00", pause_at: "2026-12-01T18:00", time_zone: "Asia/Shanghai" },
      status: "paused",
      honeypot_avoidance_enabled: true,
      runner_exists: true,
      runner_paused: true,
    },
    { ...task, id: "71", name: "仅启用隔离", honeypot_avoidance_enabled: true, runner_exists: false },
    { ...task, id: "70", name: "释放样本", status: "stopped", runner_released: true },
  ];
  await page.route("**/api/tasks", (route) => route.fulfill({ json: { tasks, active: task.id } }));
  await page.route("**/api/system-monitor", (route) => route.fulfill({ json: { sandbox_count: 2 } }));
  await page.setViewportSize({ width: 1512, height: 900 });
  await page.goto("/function/tasks");
  const monitor = page.getByRole("group", { name: "系统监控" });
  await expect(monitor).toContainText("沙箱 2");
  await monitor.getByText("沙箱 2", { exact: true }).hover();
  await expect(page.getByRole("tooltip")).toContainText("占用沙箱");
  const taskRow = (name: string) => page.getByRole("row").filter({ has: page.getByRole("link", { name }) });
  const nameCell = (name: string) => page.getByRole("cell").filter({ has: page.getByRole("link", { name }) });
  const statusCell = (name: string, label: string) =>
    taskRow(name).getByRole("cell").filter({ has: page.getByText(label, { exact: true }) });
  const running = statusCell("运行样本", "运行中").getByText("沙箱运行中", { exact: true });
  const frozen = statusCell("冻结样本", "已暂停").getByText("沙箱已冻结", { exact: true });
  for (const width of [1512, 1440, 1280]) {
    await page.setViewportSize({ width, height: 900 });
    for (const [name, label, badge] of [
      ["运行样本", "运行中", running],
      ["冻结样本", "已暂停", frozen],
    ] as const) {
      await expect(badge).toBeInViewport();
      await expect(nameCell(name).getByText(/沙箱/)).toHaveCount(0);
      const [state, sandbox, actions] = await Promise.all([
        statusCell(name, label).getByText(label, { exact: true }).boundingBox(),
        badge.boundingBox(),
        taskRow(name).getByRole("cell").last().boundingBox(),
      ]);
      if (!state || !sandbox || !actions) throw new Error("Missing task state, sandbox badge or actions");
      expect(sandbox.height).toBe(state.height);
      expect(Math.abs(sandbox.y - state.y)).toBeLessThanOrEqual(1);
      const gap = sandbox.x - (state.x + state.width);
      expect(gap).toBeGreaterThan(0);
      expect(gap).toBeLessThanOrEqual(8);
      expect(sandbox.x + sandbox.width, `${name} at ${width}`).toBeLessThanOrEqual(actions.x);
    }
  }
  await expect(statusCell("冻结样本", "已暂停")).toContainText("定时安排");
  await expect(nameCell("仅启用隔离").getByRole("img", { name: "已启用沙箱隔离与蜜罐识别" })).toBeVisible();
  await expect(taskRow("仅启用隔离").getByText(/沙箱/)).toHaveCount(0);
  await expect(taskRow("释放样本").getByText(/沙箱/)).toHaveCount(0);
  const toggle = page.getByRole("button", { name: "占用沙箱", exact: true });
  await toggle.click();
  await expect(toggle).toHaveAttribute("aria-pressed", "true");
  await expect(page.getByText("2/4 条", { exact: true })).toBeVisible();
  await expect(nameCell("仅启用隔离")).toHaveCount(0);
  const search = page.getByPlaceholder("搜索描述 / 目标 / ID");
  await search.fill("冻结样本");
  await expect(frozen).toBeVisible();
  await expect(running).toHaveCount(0);
  await search.clear();
  await toggle.click();
  await expect(page.getByText("4/4 条", { exact: true })).toBeVisible();
});

test("a running task gains its sandbox badge when the next poll confirms the container", async ({ page }) => {
  await page.clock.install();
  let confirmed = false;
  await page.route("**/api/tasks", (route) =>
    route.fulfill({ json: { tasks: [{ ...task, runner_exists: confirmed, runner_active: confirmed }] } }),
  );
  await page.goto("/function/tasks");
  const status = page.getByRole("cell").filter({ has: page.getByText("运行中", { exact: true }) });
  await expect(status).toBeVisible();
  await expect(status.getByText(/沙箱/)).toHaveCount(0);

  confirmed = true;
  await page.clock.fastForward(10_100);
  await expect(status.getByText("沙箱运行中", { exact: true })).toBeVisible();
});

test("sandbox filter respects explicit absence and release over older runner flags", async ({ page }) => {
  const tasks = [
    { ...task, name: "旧版运行记录", runner_active: true },
    { ...task, id: "72", name: "旧版冻结记录", status: "paused", runner_paused: true },
    { ...task, id: "71", name: "容器不存在", runner_exists: false, runner_active: true },
    { ...task, id: "70", name: "已确认释放", runner_released: true, runner_active: true },
  ];
  await page.route("**/api/tasks", (route) => route.fulfill({ json: { tasks, active: task.id } }));
  await page.goto("/function/tasks");
  await expect(page.getByText("4/4 条", { exact: true })).toBeVisible();
  await page.getByRole("button", { name: "占用沙箱", exact: true }).click();
  await expect(page.getByText("2/4 条", { exact: true })).toBeVisible();
  await expect(page.getByRole("row").filter({ hasText: "旧版运行记录" })).toContainText("沙箱运行中");
  await expect(page.getByRole("row").filter({ hasText: "旧版冻结记录" })).toContainText("沙箱已冻结");
});

test("task list distinguishes unavailable aggregates from zero counts", async ({ page }) => {
  const tasks = [{ ...task, metrics_unavailable: true, token_usage_unavailable: true }];
  await page.route("**/api/tasks", (route) => route.fulfill({ json: { tasks, active: task.id } }));
  await page.goto("/function/tasks");
  const row = page.getByRole("row").filter({ hasText: task.name });
  await expect(row.getByText("不可用", { exact: true })).toHaveCount(4);
});

test("sandbox filter distinguishes live terminal containers from unconfirmed release", async ({ page }) => {
  await page.setViewportSize({ width: 1512, height: 900 });
  const tasks = [
    { ...task, name: "仍有容器", status: "done", runner_exists: true, runner_release_pending: true },
    { ...task, id: "72", name: "采样不可用", status: "timeout", runner_exists: false, runner_release_pending: true },
    { ...task, id: "71", name: "已回收", status: "failed", runner_exists: false, runner_released: true },
  ];
  await page.route("**/api/tasks", (route) => route.fulfill({ json: { tasks, active: task.id } }));
  await page.route("**/api/system-monitor", (route) => route.fulfill({ json: { sandbox_count: 1 } }));
  await page.goto("/function/tasks");
  await expect(page.getByRole("group", { name: "系统监控" })).toContainText("沙箱 1");
  await expect(page.getByRole("row").filter({ hasText: "采样不可用" })).toContainText("释放待确认");
  await page.getByRole("button", { name: "占用沙箱", exact: true }).click();
  await expect(page.getByText("1/3 条", { exact: true })).toBeVisible();
  await expect(page.getByRole("row").filter({ hasText: "仍有容器" })).toContainText("沙箱待释放");
});

test("sandbox filter finds a retained container across pages and follows release", async ({ page }) => {
  const others = Array.from({ length: 20 }, (_, i) => ({ ...task, id: String(i + 2), name: `任务 ${i + 2}` }));
  let released = false;
  await page.route("**/api/tasks", (route) => {
    const retained = { ...task, id: "1", name: "待确认样本", runner_exists: !released, runner_released: released };
    return route.fulfill({ json: { tasks: [...others, retained] } });
  });
  await page.route("**/api/tasks/1/control", (route) => {
    expect(route.request().postDataJSON().action).toBe("stop");
    released = true;
    return route.fulfill({ json: { id: "1", status: "stopped" } });
  });
  await page.goto("/function/tasks");
  await page.getByRole("button", { name: "下一页" }).click();
  await page.getByRole("button", { name: "占用沙箱", exact: true }).click();
  await expect(page.getByText("1/21 条", { exact: true })).toBeVisible();
  const status = page.getByRole("cell").filter({ has: page.getByText("运行中", { exact: true }) });
  await expect(status.getByText("沙箱待确认", { exact: true })).toBeVisible();
  await page.getByRole("button", { name: "停止任务 #1", exact: true }).click();
  await page.getByRole("button", { name: "确认停止", exact: true }).click();
  await expect(page.getByText("0/21 条", { exact: true })).toBeVisible();
  await expect(page.getByText("沙箱待确认", { exact: true })).toHaveCount(0);
});

test("paused task and frozen sandbox badges stay aligned in the detail toolbar", async ({ page }) => {
  const paused = { ...task, status: "paused", paused: true, runner_exists: true, runner_paused: true };
  await page.route(`**/api/tasks/${task.id}`, (route) => route.fulfill({ json: paused }));
  await page.goto(`/function/tasks/detail?id=${task.id}`);
  const group = page.getByRole("status", { name: "任务与沙箱状态" });
  const measure = async (locator: Locator) => {
    await expect(locator).toBeVisible();
    return locator.evaluate((element) => {
      const { top, height, left, right } = element.getBoundingClientRect();
      return { center: top + height / 2, height, left, right };
    });
  };
  for (const width of [1280, 375]) {
    await page.setViewportSize({ width, height: 800 });
    const state = await measure(group.getByText("已暂停", { exact: true }));
    const frozen = await measure(group.getByText("沙箱已冻结", { exact: true }));
    expect(state.height).toBe(frozen.height);
    expect(Math.abs(state.center - frozen.center)).toBeLessThanOrEqual(0.5);
    expect(state.right).toBeLessThan(frozen.left);
    expect(frozen.right).toBeLessThanOrEqual(width);
    const button = (name: string) => measure(page.getByRole("button", { name, exact: true }));
    const profile = await button("查看或切换任务 LLM 配置");
    expect(Math.abs(state.center - profile.center)).toBeLessThanOrEqual(0.5);
    const resume = await button("恢复");
    if (width === 1280) expect(Math.abs(state.center - resume.center)).toBeLessThanOrEqual(0.5);
    for (const name of ["归档任务", "停止并释放"]) {
      const action = await button(name);
      expect(Math.abs(resume.center - action.center)).toBeLessThanOrEqual(0.5);
      expect(action.right).toBeLessThanOrEqual(width);
    }
  }
});

test("task pause requires confirmation from the list and detail", async ({ page }) => {
  let status = "running";
  const actions: string[] = [];
  const current = () => ({ ...task, status, paused: status === "paused" });
  await page.route("**/api/tasks", (route) => route.fulfill({ json: { tasks: [current()], active: task.id } }));
  await page.route(`**/api/tasks/${task.id}`, (route) => route.fulfill({ json: current() }));
  await page.route(`**/api/tasks/${task.id}/control`, (route) => {
    const action = route.request().postDataJSON().action as string;
    actions.push(action);
    status = action === "pause" ? "paused" : "running";
    return route.fulfill({ json: current() });
  });
  await page.route("**/api/tasks/control/batch", async (route) => {
    const { action, task_ids } = route.request().postDataJSON();
    expect(task_ids).toEqual([task.id]);
    actions.push(`batch:${action}`);
    status = "paused";
    await route.fulfill({ json: { items: [{ id: task.id, ok: true, status, paused: true }] } });
  });
  await page.goto("/function/tasks");
  const row = page.getByRole("row").filter({ hasText: task.name });
  const dialog = page.getByRole("alertdialog", { name: "暂停任务？" });
  await row.getByRole("button", { name: "暂停任务", exact: true }).click();
  await expect(dialog).toContainText("中断正在进行的主 Agent 会话");
  await dialog.getByRole("button", { name: "取消", exact: true }).click();
  expect(actions).toEqual([]);
  await row.getByRole("button", { name: "暂停任务", exact: true }).click();
  await dialog.getByRole("button", { name: "确认暂停" }).click();
  await row.getByRole("button", { name: "继续任务" }).click();
  await expect(row.getByRole("button", { name: "暂停任务", exact: true })).toBeVisible();
  expect(actions).toEqual(["pause", "resume"]);

  await page.goto(`/function/tasks/detail?id=${task.id}`);
  await page.getByRole("button", { name: "暂停", exact: true }).click();
  await expect(dialog).toBeVisible();
  expect(actions).toEqual(["pause", "resume"]);
  await dialog.getByRole("button", { name: "确认暂停" }).click();
  await expect(page.getByRole("button", { name: "恢复", exact: true })).toBeVisible();
  expect(actions).toEqual(["pause", "resume", "pause"]);
  await page.getByRole("button", { name: "恢复", exact: true }).click();
  await expect(page.getByRole("button", { name: "暂停", exact: true })).toBeVisible();

  await page.goto("/function/tasks");
  await row.getByRole("checkbox", { name: `选择任务 ${task.id}` }).check();
  await page.getByRole("button", { name: "暂停 1", exact: true }).click();
  expect(actions).toEqual(["pause", "resume", "pause", "resume"]);
  await dialog.getByRole("button", { name: "确认暂停" }).click();
  await expect(row.getByRole("button", { name: "继续任务" })).toBeVisible();
  expect(actions).toEqual(["pause", "resume", "pause", "resume", "batch:pause"]);
});

test("system monitor stays in the global header and displays filesystem capacity", async ({ page }) => {
  let failRefresh = false;
  await page.setViewportSize({ width: 1600, height: 900 });
  await page.route("**/api/health", (route) => route.fulfill({ json: { version: "0.3.21" } }));
  await page.route("**/api/system-monitor", (route) => {
    if (failRefresh) return route.fulfill({ status: 503, json: { error: "temporarily unavailable" } });
    return route.fulfill({
      json: { cpu_percent: 23, memory_used_bytes: 879e6, workspace_used_bytes: 17.8e6, sandbox_count: 3 },
    });
  });
  await page.route(`**/api/tasks/${task.id}`, (route) => route.fulfill({ json: task }));
  await page.goto("/function/tasks");
  const header = page.locator("header").first();
  const monitor = header.getByRole("group", { name: "系统监控" });
  await expect(monitor).toContainText("CPU 23%");
  await expect(monitor).toContainText("ARTEX 内存 879.0 MB");
  await expect(monitor).toContainText("工作空间占用 17.8 MB");
  await expect(monitor).toContainText("沙箱 3");
  const monitorPosition = await monitor.boundingBox();
  const versionPosition = await header.getByText(/^版本 ·/).boundingBox();
  expect(monitorPosition?.x).toBeLessThan(versionPosition?.x ?? 0);
  failRefresh = true;
  await expect(monitor).toContainText("更新延迟", { timeout: 8000 });
  await expect(monitor).toContainText("工作空间占用 17.8 MB");
  failRefresh = false;

  await page.goto(`/function/tasks/detail?id=${task.id}`);
  await expect(monitor).toContainText("沙箱 3");
  await expect(page.getByRole("group", { name: "系统监控" })).toHaveCount(1);
  await page.setViewportSize({ width: 390, height: 844 });
  await header.getByRole("button", { name: "系统监控" }).click();
  await expect(page.getByRole("dialog", { name: "系统监控" })).toContainText("工作空间占用 17.8 MB");
});

test("a storage failure has a visible manual archive retry", async ({ page }) => {
  let state = "archive_failed";
  let attempts = 0;
  await page.route("**/api/task-archives?*", (route) => route.fulfill({
    json: { items: [{
      id: 1, task_id: Number(task.id), task_name: task.name, task_description: task.description,
      state, phase: state === "archive_failed" ? "failed" : "queued", progress: 0,
      error: state === "archive_failed" ? "归档存储空间不足。释放磁盘空间后点击重试。" : "",
      original_status: "paused", original_size: 0, compressed_size: 0,
      data_counts: {}, warnings: [], source_task_ids: [], requested_at: task.created_at, updated_at: task.created_at,
    }], total: 1 },
  }));
  await page.route(`**/api/tasks/${task.id}/archive`, async (route) => {
    attempts++;
    state = "archive_queued";
    await route.fulfill({ json: { id: 1, task_id: Number(task.id), state } });
  });
  await page.goto("/function/tasks");
  await page.getByRole("tab", { name: "已归档", exact: true }).click();
  await expect(page.getByText("归档存储空间不足。释放磁盘空间后点击重试。", { exact: true })).toBeVisible();
  await page.getByRole("button", { name: "重试归档", exact: true }).click();
  await expect(page.getByText("等待归档", { exact: true }).last()).toBeVisible();
  expect(attempts).toBe(1);
});

test("missing traffic requires separate archive confirmation", async ({ page }) => {
  let state = "archive_failed";
  const requests: unknown[] = [];
  await page.route("**/api/task-archives?*", (route) => route.fulfill({
    json: { items: [{
      id: 1, task_id: Number(task.id), task_name: task.name, task_description: task.description,
      state, phase: "failed", progress: 38, error: "流量正文缺失。", can_archive_without_traffic_bodies: state === "archive_failed",
      original_status: "paused", original_size: 0, compressed_size: 0,
      data_counts: {}, warnings: [], source_task_ids: [], requested_at: task.created_at, updated_at: task.created_at,
    }], total: 1 },
  }));
  await page.route(`**/api/tasks/${task.id}/archive`, (route) => {
    requests.push(route.request().postDataJSON());
    state = "archive_queued";
    return route.fulfill({ json: { id: 1, task_id: Number(task.id), state } });
  });
  await page.goto("/function/tasks");
  await page.getByRole("tab", { name: "已归档", exact: true }).click();
  await expect(page.getByText("流量正文缺失。", { exact: true })).toBeVisible();
  await expect(page.getByRole("button", { name: "重试归档", exact: true })).toBeVisible();
  await page.getByRole("button", { name: "按现有数据归档", exact: true }).click();
  const dialog = page.getByRole("alertdialog", { name: "按现有数据归档？" });
  await expect(dialog).toBeVisible();
  expect(requests).toEqual([]);
  await dialog.getByRole("button", { name: "确认归档", exact: true }).click();
  await expect(page.getByText("等待归档", { exact: true }).last()).toBeVisible();
  expect(requests).toEqual([{ allow_missing_traffic_bodies: true }]);
});

test("asset tree shows the complete service address and marks unknown protocols", async ({ page }) => {
  const count = { self: 1, total: 1, critical: 0, high: 0, medium: 0, low: 0 };
  await page.route("**/api/exploration/findings/asset-tree?*", (route) => route.fulfill({
    json: { finding_total: 2, nodes: [
      { key: "a:1", kind: "ip", label: "192.0.2.10", ...count },
      { key: "a:2", parent: "a:1", kind: "service", label: "redis://192.0.2.10:6380", ...count },
      { key: "a:3", parent: "a:1", kind: "service", label: "192.0.2.10:5432", unknown_protocol: true, ...count },
    ] },
  }));
  await page.route(/\/api\/exploration\/findings\?/, (route) => route.fulfill({ json: { items: [], total: 0, page: 1, page_size: 20 } }));
  await page.route("**/api/exploration/findings/stats", (route) => route.fulfill({
    json: { total: 2, pending: 0, critical: 0, high: 0, medium: 0, low: 2, vulnclasses: [], tasks: [] },
  }));
  await page.goto("/function/findings");
  await page.getByRole("tab", { name: "按资产" }).click();
  await expect(page.getByText("redis://192.0.2.10:6380", { exact: true })).toBeVisible();
  await expect(page.getByText("192.0.2.10:5432（协议未知）", { exact: true })).toBeVisible();
});

test("long unused Skill names wrap inside the overview column", async ({ page }) => {
  const pageErrors: string[] = [];
  page.on("pageerror", (error) => pageErrors.push(error.message));

  await page.setViewportSize({ width: 1280, height: 900 });
  await page.goto("/system/skills");

  const skillTag = page.getByRole("button", { name: longSkillName, exact: true }).last();
  await expect(skillTag).toBeVisible();

  const bounds = await skillTag.boundingBox();
  if (!bounds) throw new Error("Skill tag has no bounding box");
  expect(bounds.height).toBeGreaterThan(24);

  const textLayout = await skillTag
    .locator("span")
    .last()
    .evaluate((element) => ({
      overflowWrap: getComputedStyle(element).overflowWrap,
      scrollWidth: element.scrollWidth,
      clientWidth: element.clientWidth,
    }));
  expect(textLayout.overflowWrap).toBe("anywhere");
  expect(textLayout.scrollWidth).toBeLessThanOrEqual(textLayout.clientWidth + 1);
  expect(pageErrors).toEqual([]);
});

test("task operation controls remain within the sticky action column", async ({ page }) => {
  const pageErrors: string[] = [];
  page.on("pageerror", (error) => pageErrors.push(error.message));

  await page.setViewportSize({ width: 734, height: 900 });
  await page.goto("/function/tasks");

  const row = page.getByRole("row", { name: /CI layout task/ });
  await expect(row).toBeVisible();
  const actionCell = row.getByRole("cell").last();
  const actionLinks = actionCell.locator("a, button");
  const tableContainer = row.locator('xpath=ancestor::div[@data-slot="table-container"]');
  await expect(tableContainer).toBeVisible();
  await expect(actionLinks).toHaveCount(7);
  await expect(actionCell.getByRole("button", { name: "暂停任务" })).toBeVisible();
  await expect(actionCell.getByRole("button", { name: `停止任务 #${task.id}` })).toBeVisible();

  const beforeScroll = await actionCell.boundingBox();
  if (!beforeScroll) throw new Error("Task action cell has no bounding box before scrolling");

  const scroll = await tableContainer.evaluate((element) => {
    const container = element as HTMLElement;
    const before = container.scrollLeft;
    container.scrollLeft = container.scrollWidth;
    return {
      before,
      after: container.scrollLeft,
      scrollWidth: container.scrollWidth,
      clientWidth: container.clientWidth,
    };
  });
  expect(scroll.scrollWidth).toBeGreaterThan(scroll.clientWidth);
  expect(scroll.after).toBeGreaterThan(scroll.before);

  await actionCell.hover();
  const hoverBackgroundAlpha = await actionCell.evaluate((cell) => {
    const canvas = document.createElement("canvas");
    const context = canvas.getContext("2d");
    if (!context) throw new Error("Canvas 2D context is unavailable");
    context.fillStyle = getComputedStyle(cell).backgroundColor;
    context.fillRect(0, 0, 1, 1);
    return context.getImageData(0, 0, 1, 1).data[3];
  });
  expect(hoverBackgroundAlpha).toBe(255);

  const afterScroll = await actionCell.boundingBox();
  if (!afterScroll) throw new Error("Task action cell has no bounding box after scrolling");
  expect(Math.abs(afterScroll.x + afterScroll.width - (beforeScroll.x + beforeScroll.width))).toBeLessThanOrEqual(1);

  const layout = await actionCell.evaluate((cell) => {
    const cellBounds = cell.getBoundingClientRect();
    const actions = Array.from(cell.querySelectorAll("a, button"), (action) => {
      const bounds = action.getBoundingClientRect();
      return { left: bounds.left, right: bounds.right };
    });
    return { cellLeft: cellBounds.left, cellRight: cellBounds.right, viewportWidth: innerWidth, actions };
  });

  for (const action of layout.actions) {
    expect(action.left).toBeGreaterThanOrEqual(layout.cellLeft - 1);
    expect(action.right).toBeLessThanOrEqual(layout.cellRight + 1);
    expect(action.left).toBeGreaterThanOrEqual(0);
    expect(action.right).toBeLessThanOrEqual(layout.viewportWidth + 1);
  }
  expect(pageErrors).toEqual([]);
});

for (const reason of ["capacity", "no-llm", "resume"]) {
  test(`queued detail respects admission state after ${reason}`, async ({ page }) => {
    let queued = reason !== "resume";
    await page.route("**/api/**", async (route) => {
      const path = new URL(route.request().url()).pathname;
      let json: unknown = {};
      if (path === "/api/tasks/73/control") {
        expect(route.request().postDataJSON()).toEqual({ action: "resume" });
        queued = true;
      }
      if (path === "/api/tasks/73" || path === "/api/tasks/73/control") {
        json = {
          ...task,
          status: queued ? "queued" : "paused",
          paused: !queued,
          queued,
          goals_total: 10001,
          goals_met: 10001,
          in_flight: 100001,
        };
      }
      if (path === "/api/stats") {
        json = {
          engine_mode: "paused",
          llm_configured: reason !== "no-llm",
          active_task: { id: task.id, paused: true, goals_total: 1, goals_met: 0, in_flight: 0 },
        };
      }
      if (path === "/api/conversations") json = { conversations: [] };
      if (path === "/api/llm/profiles") json = { profiles: [] };
      if (path === "/api/tasks/73/scope") json = { scope: [] };
      if (path === "/api/llm/records/by-model") json = { models: [] };
      if (path === "/api/tasks/73/security-events") json = { events: [], total: 0 };
      if (path.startsWith("/api/exploration/")) json = [];
      await route.fulfill({ json });
    });
    await page.goto("/function/tasks/detail?id=73&tab=overview");
    const resume = page.getByRole("button", { name: "恢复", exact: true });
    if (!queued) await resume.click();
    await expect(page.getByRole("status", { name: "任务与沙箱状态" })).toContainText("排队中");
    await expect(resume).toHaveCount(0);
    await expect(page.getByRole("button", { name: "暂停", exact: true })).toBeEnabled();
    await expect(page.getByRole("button", { name: "排队中的任务必须先暂停" })).toBeDisabled();
    await expect(page.getByText("目标 10001/10001", { exact: true })).toBeVisible();
    await expect(page.getByText("100001", { exact: true }).first()).toBeVisible();
  });
}
