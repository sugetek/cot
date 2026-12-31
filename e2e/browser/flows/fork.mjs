// Fork a session with uncommitted work, and see that the two are apart.
import { sessionMenu, terminal } from "../lib.mjs";

export default async function ({ page, url, shot, step, writeState }) {
  await page.goto(url);
  await page.getByLabel("Agent").selectOption("echo");
  await page.getByRole("button", { name: "+ Add repositories" }).click();
  await page.getByRole("dialog", { name: "Repositories" }).getByLabel("acme/app").check({ timeout: 15000 });
  await page.keyboard.press("Escape");
  await page.getByLabel("Mode", { exact: true }).selectOption({ index: 0 }); // it asks
  await page.getByLabel("First message").fill("Improve the readme");
  await page.getByLabel("First message").press("Enter");
  await page.waitForURL(/\/sessions\//, { timeout: 120000 });
  const original = page.url();
  await page.getByTestId("permission").waitFor({ timeout: 90000 });
  await sessionMenu(page, "Fork…");
  const dialog = page.getByRole("dialog", { name: "Fork session" });
  await dialog.getByText("The agent is working.").waitFor();
  if (await dialog.getByRole("button", { name: "Fork", exact: true }).isEnabled()) throw new Error("a working session can be forked");
  await page.keyboard.press("Escape");
  await page.getByTestId("permission").getByRole("button", { name: "Allow", exact: true }).click();
  await page.getByTestId("agent-message").first().waitFor({ timeout: 30000 });
  await page.getByLabel("Mode", { exact: true }).selectOption("yolo");

  await terminal(page, "echo mine >note.txt; (setsid python3 -m http.server 3000 >/dev/null 2>&1 </dev/null &); git status --short", "A");
  await sessionMenu(page, "Fork…");
  await dialog.waitFor();
  await shot("15-fork-dialog");
  await dialog.getByRole("button", { name: "Fork", exact: true }).click();
  await page.waitForURL((u) => /\/sessions\//.test(u.href) && !u.href.startsWith(original.split("?")[0]), { timeout: 60000 });
  const fork = page.url().split("?")[0];
  writeState("original-url", original.split("?")[0]);
  writeState("fork-url", fork);
  await page.getByRole("heading", { name: "Improve the readme (fork)" }).waitFor();
  await page.getByText("Forked from “Improve the readme”").waitFor();
  await page.getByTestId("user-message").filter({ hasText: "Improve the readme" }).waitFor();
  step("forked; the conversation came along");

  let out = await terminal(page, "cat note.txt; git branch --show-current; python3 -c 'import socket; socket.create_connection((\"127.0.0.1\", 3000))' 2>&1 | tail -1; echo theirs >note.txt", "B");
  if (!/^mine$/m.test(out)) throw new Error("the uncommitted file is missing: " + out);
  if (!/cot\/improve-the-readme-\w+/.test(out)) throw new Error("not on a branch: " + out);
  if (!out.includes("ConnectionRefusedError")) throw new Error("a program of the original runs in the fork: " + out);
  const branch = out.match(/cot\/improve-the-readme-\w+/)[0];
  step("it has the uncommitted file, a new branch and no running programs");

  await page.getByRole("link", { name: "Terminal" }).click(); // closes the panel
  const forks = page.getByTestId("forks");
  await forks.getByRole("link", { name: "Forked from Improve the readme" }).waitFor();
  await shot("15-fork");
  await page.emulateMedia({ colorScheme: "dark" });
  await shot("15-fork-dark");
  await page.emulateMedia({ colorScheme: null });
  await page.getByLabel("Message", { exact: true }).fill("Try it another way");
  await page.getByLabel("Message", { exact: true }).press("Enter");
  await page.getByTestId("agent-message").filter({ hasText: "Try it another way" }).waitFor({ timeout: 60000 });
  step("the agent goes on in the fork");

  await forks.getByRole("link").click();
  await page.waitForURL((u) => u.href.startsWith(original.split("?")[0]));
  await forks.getByRole("link", { name: "Fork Improve the readme (fork)" }).waitFor();
  if (await page.getByTestId("user-message").filter({ hasText: "Try it another way" }).count()) throw new Error("the fork's message is in the original");
  await shot("15-original");
  out = await terminal(page, "clear; cat note.txt; git branch --show-current", "C");
  if (!/^mine$/m.test(out)) throw new Error("the fork changed the original's file: " + out);
  if (out.match(/cot\/improve-the-readme-\w+/)?.[0] === branch) throw new Error("both are on " + branch);
  step("the original has its own files and branch, and links to the fork");
}
