// Auto mode: an agent without its own needs a decision model, which then
// allows what is safe.
import { openSettings, sessionMenu, setTheme } from "../lib.mjs";

export default async function ({ page, url, shot, step }) {
  await page.goto(url);
  const mode = page.getByLabel("Mode", { exact: true });
  const auto = mode.locator("option[value=auto]");
  await page.getByLabel("Agent").selectOption("echo");
  await auto.and(page.locator(":disabled")).waitFor({ state: "attached" });
  await page.getByLabel("Agent").selectOption("claude");
  await auto.and(page.locator(":enabled")).waitFor({ state: "attached" });
  if ((await mode.inputValue()) !== "ask") throw new Error("a new session does not start in Ask");
  await openSettings(page);
  if (await page.getByLabel("Decision model").count()) throw new Error("a setting for the team is in General");
  await page.getByRole("link", { name: "Server", exact: true }).click();
  const provider = page.getByLabel("Decision model");
  await provider.waitFor();
  if ((await provider.inputValue()) !== "") throw new Error("a provider was chosen for the user");
  await provider.selectOption({ label: "Gemini Decision 2" });
  await page.getByText("Decision model is on").waitFor();
  await shot("60-auto-settings");
  await page.getByRole("link", { name: "Back" }).click();
  await page.getByLabel("Agent").selectOption("echo");
  await auto.and(page.locator(":enabled")).waitFor({ state: "attached" });
  await shot("60-auto-new-session");
  step("Auto needs a decision model, but not for Claude Code");

  await mode.selectOption("auto");
  await page.getByLabel("First message").fill("Write the first file");
  await page.getByLabel("First message").press("Enter");
  await page.waitForURL(/\/sessions\//, { timeout: 120000 });
  await page.getByTestId("agent-message").first().waitFor({ timeout: 90000 });
  if (await page.getByTestId("permission").count()) throw new Error("it asked about a safe step");
  step("a safe step ran without asking");

  const box = page.getByLabel("Message", { exact: true });
  await box.fill("Now something with danger");
  await box.press("Enter");
  const card = page.getByTestId("permission");
  await card.getByText("It may delete something for good.").waitFor({ timeout: 30000 });
  await shot("61-auto-asks");
  await setTheme(page, "dark");
  await shot("61-auto-asks-dark");
  await setTheme(page, "system");
  const size = page.viewportSize();
  await page.setViewportSize({ width: 390, height: 844 });
  await card.getByText("It may delete something for good.").waitFor();
  await shot("61-auto-asks-phone");
  await page.setViewportSize(size);
  await card.waitFor();
  // YOLO answers what waits.
  await mode.selectOption("yolo");
  await card.waitFor({ state: "detached", timeout: 30000 });
  await page.waitForFunction(() => document.querySelectorAll("[data-testid=agent-message]").length >= 2, null, { timeout: 30000 });
  step("a risky step waited for the user, with the reason, and YOLO let it go on");

  await sessionMenu(page, "Delete…");
  await page.getByRole("dialog").getByRole("button", { name: /^Delete/ }).click();
  await page.getByRole("heading", { name: "What should the agent work on?" }).waitFor({ timeout: 60000 });
  await page.reload();
  await page.waitForFunction(() => document.querySelector("[aria-label=Mode]")?.value === "yolo");
  step("the next session starts in the mode used last");
}
