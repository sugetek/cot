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
  if (await page.getByRole("option", { name }).count()) throw new Error("the search finds the run");
  await page.keyboard.press("Escape");
  step("the session list and the search leave the run out");

  await page.getByRole("link", { name: "Automations" }).click();
  await page.getByRole("link", { name }).click();
  const runs = page.getByRole("region", { name: "Runs" });
  await runs.getByText("by hand").waitFor();
  await shot("58-automation-runs");
  await runs.getByRole("link", { name: "Open the session" }).click();
  await page.waitForURL(`**/sessions/${RUN_SID}`);
  await page.getByText("automated hello").first().waitFor();
  if (await list.getByText(name).count()) throw new Error("the open run is in the session list");
  await page.goBack();
  await page.waitForURL(`**/automations/${AID}`);
  step("the run opens from the automation's history");
}
