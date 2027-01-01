// What Cot learned from a session by itself: the line in the thread, undo, and
// the switches. The suite started the session and waited until it was quiet.
import { sessionMenu } from "../lib.mjs";

export default async function ({ page, url, shot, step }) {
  await page.goto(`${url}/sessions/${process.env.LEARN_SID}`);
  const line = page.getByTestId("memory-line");
  await line.getByText("Prefers one commit per change").waitFor({ timeout: 20000 });
  if (!(await line.innerText()).startsWith("Learned")) throw new Error("the line does not say that Cot learned it");
  await shot("65-learned");
  await line.getByRole("button", { name: "Undo" }).click();
  await line.getByRole("button", { name: "Undo" }).waitFor({ state: "detached" });
  step("the thread shows what Cot learned, and it can be undone");

  await page.getByRole("button", { name: "Session menu" }).click();
  await page.getByRole("button", { name: "Don’t learn from this session" }).waitFor();
  await shot("66-learning-menu");
  await page.getByRole("button", { name: "Don’t learn from this session" }).click();
  await page.getByText("Learning is off for this session").waitFor();
  await sessionMenu(page, "Learn from this session");
  step("a session can be left out of learning and taken back in");

  await page.goto(url + "/settings/memory");
  const learn = page.getByRole("switch", { name: /Learn from your sessions/ });
  await shot("67-learning-switch");
  await learn.click();
  await page.getByRole("switch", { name: /Learn from your sessions/, checked: false, disabled: false }).waitFor();
  await learn.click();
  await page.getByRole("switch", { name: /Learn from your sessions/, checked: true, disabled: false }).waitFor();
  step("learning turned off and on for all sessions");

  await page.goto(`${url}/sessions/${process.env.LEARN_SID}`);
  await page.getByLabel("Message", { exact: true }).waitFor();
  await sessionMenu(page, "Delete…");
  await page.getByRole("button", { name: "Delete session" }).click();
  await page.getByRole("heading", { name: "What should the agent work on?" }).waitFor({ timeout: 60000 });
}
