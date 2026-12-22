import { randomUUID } from "node:crypto";
import { expect, test } from "@playwright/test";

import { authCookieName } from "../src/lib/auth-cookie";

test.beforeEach(async ({ context, baseURL }) => {
  if (!baseURL) throw new Error("Playwright baseURL is required");
  const value = randomUUID();
  await context.addCookies([{ name: authCookieName(new URL(baseURL).port), value, url: baseURL }]);
  await context.addInitScript((key) => localStorage.setItem("artex_token", key), value);
});

test("新任务保留授权账号、目标和附件路径", async ({ page }) => {
  const description = `合成账号 ${randomUUID()}，密码 ${randomUUID()}`;
  const goal = "核对资料";
  const attachment = { name: "notes.txt", path: "uploads/notes.txt", size: 4, abs: "/drafts/fixture/uploads/notes.txt" };
  let submission: { description: string; goal: string } | undefined;
  await page.route("**/api/**", async (route) => {
    const request = route.request();
    const url = new URL(request.url());
    let response: unknown = {};
    if (url.pathname === "/api/chat/upload" && url.searchParams.get("scope") === "staging") {
      response = { attachments: [attachment] };
    } else if (url.pathname === "/api/tasks" && request.method() === "POST") {
      submission = request.postDataJSON();
      response = { id: "42", status: "paused" };
    } else if (url.pathname === "/api/tasks") response = { tasks: [], active: "" };
    else if (url.pathname === "/api/llm/profiles") response = { profiles: [] };
    else if (url.pathname === "/api/companies") response = [];
    await route.fulfill({ json: response });
  });
  await page.goto("/function/tasks");
  await page.getByRole("button", { name: "新建任务" }).click();
  const sheet = page.getByRole("dialog");
  await sheet.locator("#description").fill(description);
  await sheet.locator("#goal").fill(goal);
  await sheet.locator('input[type="file"]').setInputFiles({
    name: attachment.name,
    mimeType: "text/plain",
    buffer: Buffer.from("note"),
  });
  await expect(sheet.getByText(/已上传 1 个文件/)).toBeVisible();
  await sheet.getByRole("button", { name: "创建", exact: true }).click();
  await expect(sheet).toBeHidden();
  expect(submission?.description.startsWith(description)).toBe(true);
  expect(submission?.description.includes(attachment.abs)).toBe(true);
  expect(submission?.goal).toBe(goal);
});

test("从实时和历史任务日志打开对应的任务总览", async ({ page }) => {
  const base = { ts: new Date(0).toISOString(), level: "info" };
  await page.route("**/api/**", async (route) => {
    const path = new URL(route.request().url()).pathname;
    if (path === "/api/logs/stream") {
      const lines = [
        { ...base, seq: 1, db_id: 3, tag: "task", text: "[task] task_id=42 创建成功" },
        { ...base, seq: 2, db_id: 4, tag: "other", text: "[other] task_id=44 普通消息" },
      ];
      await route.fulfill({
        contentType: "text/event-stream",
        body: "retry: 60000\n\n" + lines.map((line) => `data: ${JSON.stringify(line)}\n\n`).join(""),
      });
      return;
    }
    const items = [{ ...base, db_id: 1, tag: "seed", text: "[seed] task_id=43 stage=asset 资产已就绪" }];
    await route.fulfill({ json: path === "/api/logs/history" ? { items, has_more: false } : {} });
  });
  await page.goto("/system/logs");
  const first = page.getByRole("link", { name: "任务 #42" });
  await expect(first).toHaveAttribute("href", "/function/tasks/detail?id=42&tab=overview");
  await expect(first).toHaveAttribute("target", "_blank");
  await expect(page.getByRole("link", { name: "任务 #44" })).toHaveCount(0);
  await page.getByRole("button", { name: "加载更早日志" }).click();
  await expect(page.getByRole("link", { name: "任务 #43" })).toHaveAttribute(
    "href",
    "/function/tasks/detail?id=43&tab=overview",
  );
});
