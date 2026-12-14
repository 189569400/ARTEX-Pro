import { expect, test } from "@playwright/test";

import { authCookieName } from "../src/lib/auth-cookie";
import { randomUUID } from "node:crypto";

test("任务额度使用精确的 Token 数，错误输入禁止提交，新任务默认不限额", async ({ context, page, baseURL }) => {
  if (!baseURL) throw new Error("Playwright baseURL is required");
  const token = randomUUID();
  await context.addCookies([{ name: authCookieName(new URL(baseURL).port), value: token, url: baseURL }]);
  await context.addInitScript((value) => localStorage.setItem("artex_token", value), token);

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
  async function openDraft() {
    await page.getByRole("button", { name: "新建任务" }).click();
    await sheet.locator("#description").fill("额度测试");
    await sheet.locator("#goal").fill("验证表单");
    const advanced = sheet.getByRole("button", { name: /高级设置/ });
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
  await create.click();
  await expect(sheet).toBeHidden();
  expect(creations[0]).toMatchObject({ token_limit: 123 });

  await openDraft();
  await create.click();
  await expect(sheet).toBeHidden();
  expect(creations[1]).toMatchObject({ token_limit: 0 });
});
