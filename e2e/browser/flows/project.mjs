// A project: its conversation starts a thread, the thread asks beside it, is
// done and reports back; suggestions, changes that an agent proposes, files,
// the phone's screens, sharing with bob. The echo agent calls Cot's tools when
// it is told to. Leaves the project for the checks that follow (project-url).
import { sessionMenu, setTheme } from "../lib.mjs";

export default async function ({ page, url, shot, step, writeState }) {
  const box = page.getByLabel("Message", { exact: true });
  // While its environment is set up, a project takes no messages.
  const say = async (text) => { await page.locator('textarea[aria-label=Message]:not([placeholder^="Setting up"])').first().waitFor({ timeout: 60000 }); await box.first().fill(text); await box.first().press("Enter"); };
  const call = (tool, args) => say(`call ${tool} ${JSON.stringify(args)}`);
  const overview = page.getByTestId("overview");

  await page.goto(url);
  await page.getByRole("link", { name: "New project" }).click();
  await page.getByLabel("Name", { exact: true }).fill("Offline notes");
  await page.getByLabel("Goal").fill("Notes work without a connection");
  for (const who of ["Project agent", "Thread agent"]) await page.getByRole("combobox", { name: who }).selectOption("echo");
  await page.getByLabel("Mode", { exact: true }).first().selectOption("yolo");
  await page.getByLabel("Instructions").fill("Keep pull requests small.");
  await shot("70-project-new");
  await page.getByRole("button", { name: "Create project" }).click();
  await page.getByRole("heading", { name: "Offline notes" }).waitFor({ timeout: 120000 });
  await page.getByTestId("project-list").getByRole("link", { name: /^Offline notes/ }).waitFor();
  const project = page.url();
  writeState("project-url", project);
  await page.getByText("Threads show here once").waitFor();
  await shot("71-project-empty");
  step("made a project");

  await call("start_thread", { title: "Queue the edits", task: "Keep the edits in a queue" });
  const started = page.getByTestId("started-threads").first();
  await started.getByRole("link", { name: /Queue the edits/ }).waitFor({ timeout: 120000 });
  await overview.getByRole("region", { name: "Needs you" }).getByText("Queue the edits").waitFor({ timeout: 120000 });
  await shot("72-project-needs");
  await started.getByRole("link", { name: /Queue the edits/ }).click();
  const mini = page.getByTestId("thread-chat");
  await mini.getByTestId("task").getByText("Keep the edits in a queue").waitFor();
  await shot("73-project-thread");
  await mini.getByTestId("permission").getByRole("button", { name: "Allow", exact: true }).click();
  await mini.getByTestId("permission").waitFor({ state: "detached" });
  await page.getByTestId("reports").getByText("Queue the edits").waitFor({ timeout: 60000 });
  step("its conversation started a thread, which was approved beside it and reported back");

  await page.getByRole("link", { name: "Open the full session" }).click();
  await page.getByTestId("of-project").getByRole("link", { name: "Offline notes" }).waitFor();
  await page.getByRole("link", { name: "Terminal" }).waitFor();
  await page.getByTestId("of-project").getByRole("link").click();
  await started.waitFor();
  if (await page.getByTestId("session-list").locator('a[href^="/sessions/"]', { hasText: "Queue the edits" }).count()) throw new Error("the thread is in the session list");
  step("the thread opens as a full session, and is not in the session list");

  // Suggestions, when the project asks first.
  await page.getByRole("link", { name: "Project settings" }).click();
  await page.getByRole("switch", { name: /Ask before starting/ }).click();
  await page.getByRole("button", { name: "Save", exact: true }).first().click();
  await page.getByText("Saved", { exact: true }).waitFor();
  await page.getByLabel("User name").fill("nobody-here");
  await page.getByRole("button", { name: "Share", exact: true }).click();
  await page.getByText("there is no user").first().waitFor();
  await shot("74-project-settings");
  await page.getByLabel("User name").fill("bob");
  await page.getByRole("button", { name: "Share", exact: true }).click();
  await page.getByRole("button", { name: "Remove bob" }).waitFor();
  await page.goto(project);
  await call("start_thread", { title: "Write the help page", task: "Write it" });
  const suggested = overview.getByRole("region", { name: "Suggested" });
  await suggested.getByText("Write the help page").waitFor({ timeout: 60000 });
  await shot("75-project-suggested");
  await suggested.getByRole("button", { name: "Dismiss" }).click();
  await suggested.waitFor({ state: "detached" });
  step("a suggested thread was dismissed, and the project shared with bob");

  await call("propose_project_change", { instructions: "Keep pull requests small.\nUse yen.", reason: "All prices are in yen." });
  const ask = page.getByTestId("permission");
  await ask.getByText("All prices are in yen.").waitFor({ timeout: 60000 });
  await ask.getByText("Use yen.").waitFor();
  await shot("76-project-change");
  await ask.getByRole("button", { name: /^Apply/ }).click();
  await ask.waitFor({ state: "detached" });
  await call("create_automation", { name: "Weekly check", task: "Check it", schedule: "0 9 * * 1", timezone: "Asia/Tokyo", reason: "You asked for it." });
  await ask.getByText("Asia/Tokyo").waitFor({ timeout: 60000 });
  await shot("77-project-automation");
  await ask.getByRole("button", { name: /^Add/ }).click();
  await ask.waitFor({ state: "detached" });
  await page.goto(url + "/automations");
  await page.getByRole("link", { name: "Weekly check", exact: true }).waitFor();
  await page.goto(project + "/settings");
  if (!(await page.getByLabel("Instructions").inputValue()).endsWith("Use yen.")) throw new Error("the instructions did not change");
  step("the agent's changes were applied: the instructions and a normal automation");

  await page.goto(project);
  await page.getByTestId("project-files").setInputFiles({ name: "format.md", mimeType: "text/markdown", buffer: Buffer.from("oldest first") });
  await overview.getByText("format.md").waitFor();
  const [file] = await Promise.all([page.waitForEvent("download"), overview.getByText("format.md").click()]);
  if (file.suggestedFilename() !== "format.md") throw new Error(`downloaded ${file.suggestedFilename()}`);
  step("added a file and downloaded it");

  await setTheme(page, "dark");
  await page.goto(project);
  await started.waitFor();
  await shot("78-project-dark");
  await setTheme(page, "system");

  // The phone's screens.
  const size = page.viewportSize();
  await page.setViewportSize({ width: 390, height: 844 });
  const fits = async (where) => { if (await page.evaluate(() => document.documentElement.scrollWidth > innerWidth)) throw new Error(`${where} scrolls sideways`); };
  await page.goto(url);
  await page.getByTestId("project-list").getByRole("link", { name: /^Offline notes/ }).click();
  await started.waitFor();
  await fits("the project");
  await shot("79-project-phone");
  await page.getByRole("link", { name: /^Overview/ }).click();
  await overview.getByRole("link", { name: /Queue the edits/ }).waitFor();
  await fits("the overview");
  await shot("80-project-phone-overview");
  await overview.getByRole("link", { name: /Queue the edits/ }).click();
  await page.getByTestId("task").waitFor();
  await page.getByRole("link", { name: "Back" }).click();
  await overview.waitFor();
  await page.getByRole("link", { name: "Back" }).click();
  await page.getByRole("button", { name: "Project menu" }).click();
  await page.getByRole("link", { name: "Project settings" }).click();
  await page.getByLabel("Goal").waitFor();
  await fits("the settings");
  await page.setViewportSize(size);
  step("the phone has the project, its overview and its threads");

  // Out of the project and in again, then paused.
  await page.goto(project);
  await started.getByRole("link", { name: /Queue the edits/ }).click();
  await page.getByRole("link", { name: "Open the full session" }).click();
  await sessionMenu(page, "Remove from the project");
  await page.getByTestId("of-project").waitFor({ state: "detached" });
  await sessionMenu(page, "Add to project…");
  await page.getByRole("dialog").getByRole("button", { name: "Offline notes" }).click();
  await page.getByTestId("of-project").getByRole("link").click();
  await page.getByRole("button", { name: "Project menu" }).click();
  await page.getByRole("button", { name: "Pause", exact: true }).click();
  await page.getByTestId("project-notice").getByText("Paused").waitFor();
  await shot("81-project-paused");
  await page.getByTestId("project-notice").getByRole("button", { name: "Resume" }).click();
  await page.getByTestId("project-notice").waitFor({ state: "detached" });
  step("a session left the project and joined it, and the project was paused and resumed");
}
