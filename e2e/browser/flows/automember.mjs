// A member gets the decision model that an admin chose, and no team settings.
import { openSettings } from "../lib.mjs";

export default async function ({ page, url, shot, step }) {
  await page.goto(url);
  await page.getByLabel("Agent").selectOption("echo");
  await page.getByLabel("Mode", { exact: true }).locator("option[value=auto]").and(page.locator(":enabled")).waitFor({ state: "attached" });
  await openSettings(page);
  await page.getByRole("link", { name: "Storage" }).waitFor();
  if (await page.getByRole("heading", { name: "Team" }).count()) throw new Error("a member sees the team settings");
  await shot("62-auto-member");
  step("a member has Auto mode, and no team settings");
}
