import { chromium, expect } from "@playwright/test";

import { stdin } from "node:process";
import { text } from "node:stream/consumers";

// 由 Go 测试通过匿名管道传入临时会话，避免把认证信息写入命令参数或浏览器追踪文件。
const { url, token, webhook } = JSON.parse(await text(stdin));
const browser = await chromium.launch();
try {
  const page = await browser.newPage({ baseURL: url });
  page.setDefaultTimeout(12_000);
  const channel = await page.request.post("/api/notify/channels", {
    headers: { Authorization: `Bearer ${token}` },
    data: { name: "额度验收", kind: "dingtalk", mode: "digest", rate_per_min: 1, config: { webhook } },
  });
  expect(channel.status()).toBe(200);
  await page.addInitScript((key) => localStorage.setItem("artex_token", key), token);
  await page.goto("/function/tasks/");
  await page.getByRole("button", { name: "新建任务" }).click();
  const sheet = page.getByRole("dialog");
  await sheet.locator("#description").fill("合成额度验收");
  await sheet.locator("#goal").fill("检查任务暂停");
  const advanced = sheet.getByRole("button", { name: /高级设置/ });
  if ((await advanced.getAttribute("aria-expanded")) !== "true") await advanced.click();
  await sheet.locator("#token-limit-m").fill("0.004");
  await expect(sheet.locator("#token-limit-preview")).toHaveText("上限 4,000 个 Token");
  const created = page.waitForResponse(
    (r) => r.request().method() === "POST" && new URL(r.url()).pathname === "/api/tasks",
  );
  await sheet.getByRole("button", { name: "创建", exact: true }).click();
  const response = await created;
  expect(response.status()).toBe(201);
  const task = await response.json();
  expect(task.token_limit).toBe(4000);
  await page.goto(`/function/tasks/detail/?id=${task.id}&tab=overview`);
  // 隔离验收会在首笔用量返回前等待 Docker 冷启动。
  await expect(page.getByText("已记账 4.0k / 上限 4.0k Token")).toBeVisible({ timeout: 40_000 });
  await expect(page.getByRole("button", { name: "调高上限" })).toBeVisible({ timeout: 12_000 });
  process.stdout.write(task.id);
} finally {
  await browser.close();
}
