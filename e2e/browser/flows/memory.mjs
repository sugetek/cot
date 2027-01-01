// Memory: a note from the page, one that the agent saves in a session, undo,
// and what the next session's agent gets. It leaves no notes or sessions behind:
// later checks count alice's sessions.
import { sessionMenu, setTheme } from "../lib.mjs";

const typed = "Show me a plan first";
const said = "I like short commit messages";

export default async function ({ page, url, shot, step }) {
  const sessions = [];
  const start = async (message) => {
    await page.goto(url);
    await page.getByLabel("Agent").selectOption("echo");
    await page.getByLabel("First message").fill(message);
    await page.getByLabel("First message").press("Enter");
    await page.waitForURL(/\/sessions\//, { timeout: 120000 });
    sessions.push(page.url());
  };
  const note = (text) => page.getByTestId("memory-note").filter({ hasText: text });

  await page.goto(url + "/settings/memory");
  await page.getByText("No notes yet.").waitFor();
  await shot("60-memory-empty");
  await page.getByRole("button", { name: "Add a note" }).click();
  await page.getByRole("textbox", { name: /^Note/ }).fill(typed);
  await page.getByRole("button", { name: "Save" }).click();
  await note(typed).waitFor();
  await page.getByRole("button", { name: "Add a note" }).click();
  await page.getByRole("textbox", { name: /^Note/ }).fill("Run make vet before you push");
  await page.getByRole("combobox", { name: /^Project/ }).fill("acme/app");
  await page.getByRole("button", { name: "Save" }).click();
  await page.getByRole("heading", { name: "acme/app" }).waitFor();
  step("notes added in the settings, about the user and about a project");

  await start(`remember that ${said}`);
  const line = page.getByTestId("memory-line");
  await line.getByText(said).waitFor({ timeout: 60000 });
  await page.getByTestId("agent-message").getByText(/Noted as m/).waitFor();
  await shot("61-memory-line");
  await line.getByRole("button", { name: "Undo" }).click();
  await line.getByRole("button", { name: "Undo" }).waitFor({ state: "detached" });
  await page.getByLabel("Message", { exact: true }).fill(`remember that ${said}`);
  await page.getByLabel("Message", { exact: true }).press("Enter");
  await line.nth(1).getByRole("button", { name: "Undo" }).waitFor({ timeout: 30000 });
  step("an agent in a sandbox saved a note with Cot's tool, and it can be undone");

  await start("What do you know?");
  await page.getByTestId("permission").getByRole("button", { name: "Allow", exact: true }).click({ timeout: 60000 });
  const answer = page.getByTestId("agent-message").last(); // echo repeats what it got
  await answer.getByText(said).waitFor({ timeout: 30000 });
  await answer.getByText(typed).waitFor();
  if (await answer.getByText("make vet").count()) throw new Error("a session without the repository got its note");
  if ((await page.getByTestId("user-message").first().innerText()).includes("cot-memory")) throw new Error("the thread shows the notes as the user's words");
  step("the next session began with both notes, and not with the other project's");

  await page.goto(url + "/settings/memory");
  await note(said).getByRole("link").waitFor(); // the session it came from
  await shot("62-memory");
  await setTheme(page, "dark");
  await page.goto(url + "/settings/memory");
  await note(said).waitFor();
  await shot("63-memory-dark");
  await setTheme(page, "system");
  const size = page.viewportSize();
  await page.setViewportSize({ width: 390, height: 844 });
  await page.goto(url + "/settings/memory");
  await note(said).waitFor();
  if (await page.evaluate(() => document.documentElement.scrollWidth > innerWidth)) throw new Error("the page scrolls sideways on a phone");
  await shot("64-memory-phone");
  await page.setViewportSize(size);
  const use = page.getByRole("switch", { name: /Use memory/ });
  await use.click();
  await page.getByText("new sessions do not get them").waitFor();
  await use.click();
  await page.getByText("Agents get these notes").waitFor();
  while (await page.getByTestId("memory-note").count()) {
    const n = await page.getByTestId("memory-note").count();
    await page.getByTestId("memory-note").first().getByRole("button", { name: /^Delete/ }).click();
    await page.getByRole("dialog").getByRole("button", { name: "Delete", exact: true }).click();
    await page.waitForFunction((n) => document.querySelectorAll("[data-testid=memory-note]").length < n, n);
  }
  await page.getByText("No notes yet.").waitFor();
  step("memory turned off and on, and every note deleted");

  for (const s of sessions) {
    await page.goto(s);
    await page.getByLabel("Message", { exact: true }).waitFor();
    await sessionMenu(page, "Delete…");
    await page.getByRole("dialog").getByRole("button", { name: /^Delete/ }).click();
    await page.getByRole("heading", { name: "What should the agent work on?" }).waitFor({ timeout: 60000 });
  }
}
