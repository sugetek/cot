// Memory: a text written on the page, a line that the agent adds in a session,
// undo, and what the next session's agent gets. It leaves no memory and no
// sessions behind: later checks count alice's sessions.
import { sessionMenu, setTheme } from "../lib.mjs";

const typed = "- Show me a plan first\n\n## acme/app\n- Run make vet before you push";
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
  const text = page.getByLabel("What Cot remembers");
  const save = async (t) => {
    await text.fill(t);
    await page.getByRole("button", { name: "Save" }).click();
    await page.getByText("· changed just now").waitFor();
  };

  await page.goto(url + "/settings/memory");
  await text.waitFor();
  await shot("60-memory-empty");
  await text.fill("The key is ghp_" + "a1B2c3D4e5".repeat(3));
  await page.getByRole("button", { name: "Save" }).click();
  await page.getByText("looks like it has a key").waitFor();
  await shot("60-memory-error");
  await page.getByRole("button", { name: "Discard changes" }).click();
  await save(typed);
  step("wrote the memory in the settings, which refuse a key");

  await start(`remember that ${said}`);
  const line = page.getByTestId("memory-line");
  await line.getByText(said).waitFor({ timeout: 60000 });
  await page.getByTestId("agent-message").getByText(/^Saved/).waitFor();
  await shot("61-memory-line");
  await line.getByRole("button", { name: "Undo" }).click();
  await line.getByRole("button", { name: "Undo" }).waitFor({ state: "detached" });
  await page.getByLabel("Message", { exact: true }).fill(`remember that ${said}`);
  await page.getByLabel("Message", { exact: true }).press("Enter");
  await line.nth(1).getByRole("button", { name: "Undo" }).waitFor({ timeout: 30000 });
  step("an agent in a sandbox added a line with Cot's tool, and it can be undone");

  await start("What do you know?");
  await page.getByTestId("permission").getByRole("button", { name: "Allow", exact: true }).click({ timeout: 60000 });
  const answer = page.getByTestId("agent-message").last(); // echo repeats what it got
  await answer.getByText(said).waitFor({ timeout: 30000 });
  await answer.getByText("Show me a plan first").waitFor();
  if ((await page.getByTestId("user-message").first().innerText()).includes("cot-memory")) throw new Error("the thread shows the memory as the user's words");
  step("the next session began with the memory");

  // Edited here while it changes elsewhere: neither text is lost.
  await page.goto(url + "/settings/memory");
  await text.fill("Mine");
  const other = await page.context().newPage();
  await other.goto(url + "/settings/memory");
  if (!(await other.getByLabel("What Cot remembers").inputValue()).endsWith(`- ${said}`)) throw new Error("the page does not show the agent's line");
  await other.getByLabel("What Cot remembers").fill(`${typed}\n- ${said}.`);
  await other.getByRole("button", { name: "Save" }).click();
  await other.getByText("· changed just now").waitFor();
  await other.close();
  await page.getByRole("button", { name: "Save" }).click();
  await page.getByText("changed while you were editing it").waitFor();
  if ((await text.inputValue()) !== "Mine") throw new Error("the user's edit is gone");
  await page.getByRole("button", { name: "Discard changes" }).click();
  if (!(await text.inputValue()).endsWith(`${said}.`)) throw new Error("the latest text does not show");
  step("an edit of an old text is refused and kept");

  await shot("62-memory");
  await setTheme(page, "dark");
  await page.goto(url + "/settings/memory");
  await text.waitFor();
  await shot("63-memory-dark");
  await setTheme(page, "system");
  const size = page.viewportSize();
  await page.setViewportSize({ width: 390, height: 844 });
  await page.goto(url + "/settings/memory");
  await text.waitFor();
  if (await page.evaluate(() => document.documentElement.scrollWidth > innerWidth)) throw new Error("the page scrolls sideways on a phone");
  if (await text.evaluate((e) => parseFloat(getComputedStyle(e).fontSize) < 16)) throw new Error("iOS would zoom into the text");
  await shot("64-memory-phone");
  await page.setViewportSize(size);
  const use = page.getByRole("switch", { name: /Use memory/ });
  await use.click();
  await page.getByRole("switch", { name: /Use memory/, checked: false, disabled: false }).waitFor();
  await use.click();
  await page.getByRole("switch", { name: /Use memory/, checked: true, disabled: false }).waitFor();
  await save("");
  step("memory turned off and on, and emptied");

  for (const s of sessions) {
    await page.goto(s);
    await page.getByLabel("Message", { exact: true }).waitFor();
    await sessionMenu(page, "Delete…");
    await page.getByRole("dialog").getByRole("button", { name: /^Delete/ }).click();
    await page.getByRole("heading", { name: "What should the agent work on?" }).waitFor({ timeout: 60000 });
  }
}
