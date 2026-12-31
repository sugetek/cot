// A fork outlives the session it comes from.
import { sessionMenu, terminal } from "../lib.mjs";

export default async function ({ page, shot, step, readState }) {
  const remove = async () => {
    await sessionMenu(page, "Delete…");
    await page.getByTestId("unsaved-work").waitFor({ timeout: 20000 });
    await page.getByRole("button", { name: "Delete anyway" }).click();
    await page.getByRole("heading", { name: "What should the agent work on?" }).waitFor({ timeout: 60000 });
  };
  await page.goto(readState("original-url"));
  await page.getByTestId("forks").waitFor({ timeout: 20000 });
  await remove();
  step("deleted the original");

  await page.goto(readState("fork-url"));
  const out = await terminal(page, "clear; cat note.txt", "D");
  if (!/^theirs$/m.test(out)) throw new Error("the fork lost its file: " + out);
  await page.getByRole("link", { name: "Terminal" }).click();
  await page.getByTestId("details").waitFor();
  if (await page.getByTestId("forks").count()) throw new Error("it links to a deleted session");
  const before = await page.getByTestId("agent-message").count();
  await page.getByLabel("Message", { exact: true }).fill("Still there?");
  await page.getByLabel("Message", { exact: true }).press("Enter");
  await page.waitForFunction((n) => document.querySelectorAll("[data-testid=agent-message]").length > n, before, { timeout: 60000 });
  await shot("16-fork-alone");
  await remove();
  step("the fork kept its files and its agent, and warned about unsaved work");
}
