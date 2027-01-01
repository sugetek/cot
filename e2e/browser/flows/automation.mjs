// A run of an automation: in its history, and not among the other sessions.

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
}
