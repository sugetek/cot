// A run of an automation: in its history, and not among the other sessions.

import { sessionMenu, setTheme } from "../lib.mjs";

export default async function ({ page, url, shot, step }) {
  const { AID, RUN_SID } = process.env;
  const name = "E2E nightly";
  await page.goto(url + "/");
  const list = page.getByTestId("session-list");
  await list.getByRole("link").first().waitFor();
  if (await list.getByText(name).count()) throw new Error("the run is in the session list");
  await page.getByRole("button", { name: "Search" }).first().click();
  await page.getByRole("combobox", { name: "Command" }).fill(name);
  await page.waitForTimeout(300);
  const found = await page.getByRole("option", { name }).allInnerTexts();
  if (found.length !== 2 || !found.every((t) => t.includes("Automation"))) throw new Error("the search finds more than the automation and Run now: " + found.join(" | "));
  await page.keyboard.press("Escape");
  step("the session list and the search leave the run out");

  await page.getByRole("link", { name: "Automations" }).click();
  await page.getByRole("link", { name }).click();
  const runs = page.getByRole("region", { name: "History" });
  await runs.getByText("by hand").waitFor();
  await shot("58-automation-runs");
  await runs.getByRole("link", { name: /by hand/ }).click();
  await page.waitForURL(`**/sessions/${RUN_SID}`);
  await page.getByText("automated hello").first().waitFor();
  if (await list.getByText(name).count()) throw new Error("the open run is in the session list");
  await page.goBack();
  await page.waitForURL(`**/automations/${AID}`);
  step("the run opens from the automation's history");

  await page.getByRole("switch", { name: "Active" }).click();
  await page.getByText("Paused", { exact: true }).waitFor();
  await page.getByRole("switch", { name: "Active" }).click();
  await page.getByText(/^Next run/).waitFor();
  await page.getByRole("link", { name: "Edit", exact: true }).click();
  await page.waitForURL(`**/automations/${AID}/edit`);
  const task = page.getByRole("textbox", { name: "Task" });
  await task.fill("automated hello again");
  await shot("59-automation-edit");
  await page.getByRole("button", { name: "Save" }).click();
  await page.waitForURL(`**/automations/${AID}`);
  await page.getByText("automated hello again").waitFor();
  step("paused, resumed and edited it");

  // Its memory: written here, and read by the next run.
  const text = page.getByLabel("What its runs remember");
  const learn = page.getByRole("switch", { name: "Learn from its runs" });
  await text.waitFor();
  if (!(await learn.isChecked())) throw new Error("a schedule does not learn from its runs");
  await text.fill("- The nightly build needs Go 1.25\n- Skip the flaky login test");
  await page.getByRole("button", { name: "Save" }).click();
  await page.getByText("· changed just now").waitFor();
  await learn.click();
  await page.getByRole("switch", { name: "Learn from its runs", checked: false, disabled: false }).waitFor();
  await learn.click();
  await page.getByRole("switch", { name: "Learn from its runs", checked: true, disabled: false }).waitFor();
  await shot("65-automation-memory");
  await setTheme(page, "dark");
  await page.goto(`${url}/automations/${AID}`);
  await text.waitFor();
  await shot("66-automation-memory-dark");
  await setTheme(page, "system");
  const size = page.viewportSize();
  await page.setViewportSize({ width: 390, height: 844 });
  await page.goto(`${url}/automations/${AID}`);
  await text.scrollIntoViewIfNeeded();
  if (await page.evaluate(() => document.documentElement.scrollWidth > innerWidth)) throw new Error("the page scrolls sideways on a phone");
  if (await text.evaluate((e) => parseFloat(getComputedStyle(e).fontSize) < 16)) throw new Error("iOS would zoom into the text");
  await shot("67-automation-memory-phone");
  await page.setViewportSize(size);
  await page.goto(`${url}/automations/${AID}`);
  await page.getByRole("button", { name: "Run now" }).click();
  await page.waitForURL(/\/sessions\//, { timeout: 120000 });
  await page.getByTestId("agent-message").getByText("Skip the flaky login test").first().waitFor({ timeout: 60000 }); // echo repeats what it got
  await page.getByLabel("Message", { exact: true }).fill("remember that the cache is warm");
  await page.getByLabel("Message", { exact: true }).press("Enter");
  const line = page.getByTestId("memory-line");
  await line.getByText("the cache is warm").waitFor({ timeout: 60000 });
  await line.getByRole("button", { name: "Undo" }).waitFor();
  const run = page.url();
  await page.goto(url + "/settings/memory");
  if (/cache is warm/.test(await page.getByLabel("What Cot remembers").inputValue())) throw new Error("a run wrote to the user's memory");
  await page.goto(`${url}/automations/${AID}`);
  await text.waitFor();
  if (!/cache is warm/.test(await text.inputValue())) throw new Error("the run's line is not in the automation's memory");
  await page.goto(run);
  await page.getByLabel("Message", { exact: true }).waitFor();
  await sessionMenu(page, "Delete…");
  await page.getByRole("dialog").getByRole("button", { name: /^Delete/ }).click();
  await page.getByRole("dialog").waitFor({ state: "detached", timeout: 60000 });
  step("its memory reaches the next run, which adds to it and not to the user's");
}
