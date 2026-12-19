import { expect, test } from "@playwright/test";

import { authCookieName } from "../src/lib/auth-cookie";
import { randomUUID } from "node:crypto";

test.beforeEach(async ({ context, baseURL }) => {
  if (!baseURL) throw new Error("Playwright baseURL is required");
  const token = randomUUID();
  await context.addCookies([{ name: authCookieName(new URL(baseURL).port), value: token, url: baseURL }]);
  await context.addInitScript((value) => localStorage.setItem("artex_token", value), token);
});

test("任务额度使用精确的 Token 数，错误输入禁止提交，新任务默认不限额", async ({ page }) => {
  const creations: unknown[] = [];
  await page.route("**/api/**", async (route) => {
    const request = route.request();
    const path = new URL(request.url()).pathname;
    let response: unknown = {};
    if (path === "/api/tasks" && request.method() === "POST") {
      creations.push(request.postDataJSON());
      response = { id: String(creations.length), status: "running" };
    } else if (path === "/api/tasks") {
      response = { tasks: [], active: "" };
    } else if (path === "/api/llm/profiles") {
      response = { profiles: [] };
    } else if (path === "/api/companies") {
      response = [];
    }
    await route.fulfill({ json: response });
  });

  await page.goto("/function/tasks");
  const sheet = page.getByRole("dialog");
  const limit = sheet.locator("#token-limit-m");
  const preview = sheet.locator("#token-limit-preview");
  const create = sheet.getByRole("button", { name: "创建", exact: true });
  const advanced = sheet.getByRole("button", { name: /高级设置/ });
  async function openDraft() {
    await page.getByRole("button", { name: "新建任务" }).click();
    await sheet.locator("#description").fill("额度测试");
    await sheet.locator("#goal").fill("验证表单");
    if ((await advanced.getAttribute("aria-expanded")) !== "true") await advanced.click();
    await expect(limit).toHaveValue("");
    await expect(preview).toHaveText("不限 Token");
  }

  await openDraft();
  await limit.fill("1e");
  await expect(limit).toHaveAttribute("aria-invalid", "true");
  await expect(create).toBeDisabled();
  expect(creations).toHaveLength(0);

  await limit.fill("0.000123");
  await expect(preview).toHaveText("上限 123 个 Token");
  await advanced.click();
  await expect(advanced).toHaveAttribute("aria-expanded", "false");
  await expect(advanced).toContainText("上限 123 个 Token");
  await create.click();
  await expect(sheet).toBeHidden();
  expect(creations[0]).toMatchObject({ token_limit: 123 });

  await openDraft();
  await create.click();
  await expect(sheet).toBeHidden();
  expect(creations[1]).toMatchObject({ token_limit: 0 });
});

test("任务总览按输入和输出合计显示预算，保留超额部分", async ({ page }) => {
  const tokens = { input_tokens: 900, output_tokens: 100, cache_read_tokens: 200, cache_write_tokens: 25 };
  const changes: unknown[] = [];
  let resumes = 0;
  const task = {
    id: "42",
    name: "合成任务",
    status: "paused",
    paused: true,
    token_limit: 1000,
    token_pause_kind: "token_limit_reached",
    tokens,
  };
  await page.route("**/api/**", async (route) => {
    const path = new URL(route.request().url()).pathname;
    let response: unknown = {};
    if (path === "/api/tasks/42") response = task;
    else if (path === "/api/tasks/42/token-limit" && route.request().method() === "PUT") {
      changes.push(route.request().postDataJSON());
      task.token_limit = 2500;
      response = { token_limit: task.token_limit };
    } else if (path === "/api/tasks/42/control") resumes++;
    else if (path.startsWith("/api/exploration/")) response = [];
    else if (path.endsWith("/scope")) response = { scope: [] };
    else if (path.endsWith("/goals")) response = { goals: [] };
    else if (path.endsWith("/by-model")) response = { models: [{ model: "fixture", calls: 1, ...tokens }] };
    else if (path.endsWith("/constraints")) response = { constraints: [] };
    else if (path.endsWith("/intercept-rules")) response = { rules: [] };
    await route.fulfill({ json: response });
  });
  await page.goto("/function/tasks/detail?id=42&tab=overview");
  await expect(page.getByText("已记账 1.0k / 上限 1.0k Token")).toBeVisible();
  await expect(page.getByText("已达到上限", { exact: true })).toBeVisible();
  tokens.output_tokens = 110;
  await page.reload();
  await expect(page.getByText("已记账 1.0k / 上限 1.0k Token")).toBeVisible();
  await expect(page.getByText("已超出 10 Token")).toBeVisible();
  const edit = page.getByRole("button", { name: "调高上限" });
  await edit.click();
  const draft = page.getByLabel("新总上限（M）");
  const save = page.getByRole("button", { name: "保存上限" });
  await draft.fill("0");
  await expect(save).toBeDisabled();
  await draft.fill("0.00101");
  await expect(save).toBeDisabled();
  await draft.fill("0.0025");
  await expect(page.getByText(/新上限 2.5k Token，预计剩余 1.5k Token/)).toBeVisible();
  await save.click();
  await expect(page.getByText("已记账 1.0k / 上限 2.5k Token")).toBeVisible();
  await expect(draft).toBeHidden();
  expect(changes).toEqual([{ expected_token_limit: 1000, token_limit: 2500 }]);
  expect(resumes).toBe(0);
  task.token_pause_kind = "token_usage_unavailable";
  await page.reload();
  const warning = page.getByText(/Token 用量无法确认，已暂停模型调用/);
  await expect(warning).toBeVisible();
  await edit.click();
  await draft.fill("0.003");
  await expect(page.getByText(/新上限 3.0k Token/)).toBeVisible();
  await expect(page.getByText(/预计剩余/)).toHaveCount(0);
  task.token_pause_kind = "";
  task.status = "running";
  task.paused = false;
  await page.reload();
  await expect(page.getByText("已记账 1.0k / 上限 2.5k Token")).toBeVisible();
  await expect(edit).toBeHidden();
  await expect(warning).toBeHidden();
  task.token_limit = 0;
  await page.reload();
  await expect(page.getByText("LLM Token 用量")).toBeVisible();
  await expect(page.getByText(/已记账 .*上限/)).toHaveCount(0);
});
