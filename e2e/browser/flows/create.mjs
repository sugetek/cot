// Start a session: approval, queue, images, themes, terminal, rename.
import { openSettings, png, sessionMenu, setTheme } from "../lib.mjs";

export default async function ({ page, url, shot, step, writeState }) {
  await page.goto(url);
  await page.getByRole("heading", { name: "What should the agent work on?" }).waitFor();
  step("signed in as " + (await page.getByTestId("me").getAttribute("title")));
  await page.getByLabel("Agent").selectOption("claude");
  await page.getByText("Connect an agent to start.").waitFor();
  if (await page.getByRole("button", { name: "Start session" }).isEnabled()) throw new Error("can start an agent that is not connected");
  step("an agent without credentials cannot be started");
  await page.getByLabel("Agent").selectOption("echo");
  await shot("01-new-session");
  const theme = () => page.evaluate(() => document.documentElement.dataset.theme);
  await setTheme(page, "dark");
  if ((await theme()) !== "dark") throw new Error("the dark theme was not applied");
  await page.reload();
  await page.getByLabel("First message").waitFor();
  if ((await theme()) !== "dark") throw new Error("the theme was not remembered");
  await shot("02-dark");
  await setTheme(page, "system");
  await page.getByLabel("Agent").selectOption("echo");
  step("theme switched and remembered");

  await page.getByLabel("First message").fill("Hello! Please create a file and run a command.");
  await page.getByLabel("First message").press("Enter");
  await page.waitForURL(/\/sessions\//, { timeout: 120000 });
  step("session started in its own sandbox");
  const box = page.getByLabel("Message", { exact: true });
  await page.getByTestId("permission").getByRole("button", { name: "Allow", exact: true }).waitFor({ timeout: 60000 });
  step("permission requested");
  await page.getByTestId("session-list").getByTitle("Write echo-1.txt").waitFor({ timeout: 15000 });
  await shot("03-permission");
  await page.emulateMedia({ colorScheme: "dark" });
  const allow = page.getByRole("button", { name: "Allow", exact: true });
  // Read in the frame of the switch: no color may lag behind.
  const bg = await allow.evaluate((e) => new Promise((ok) => {
    const look = () => (document.documentElement.dataset.theme === "dark" ? ok(getComputedStyle(e).backgroundColor) : requestAnimationFrame(look));
    look();
  }));
  if (bg !== "rgb(240, 240, 240)") throw new Error("the theme did not switch at once: " + bg);
  await shot("03-permission-dark");
  await page.emulateMedia({ colorScheme: "light" });
  // While the agent is busy, messages wait in a queue.
  const queue = page.getByTestId("queue");
  for (const m of ["Not this one", "Queued with a picture"]) {
    await box.fill(m);
    if (m.includes("picture")) {
      await page.getByTestId("file-input").setInputFiles({ name: "dot.png", mimeType: "image/png", buffer: png });
      await page.getByAltText("Image 1").waitFor();
    }
    await box.press("Enter");
    await queue.getByText(m).waitFor();
  }
  await shot("03-queue");
  await queue.locator("li", { hasText: "Not this one" }).getByRole("button", { name: "Remove" }).click();
  await queue.getByText("Not this one").waitFor({ state: "detached" });
  await queue.getByRole("button", { name: "Edit" }).click();
  await page.waitForFunction(() => document.querySelector("[aria-label=Message]").value === "Queued with a picture");
  await page.getByAltText("Image 1").waitFor();
  await box.fill("");
  await page.getByRole("button", { name: "Remove image 1" }).click();
  await queue.waitFor({ state: "detached" });
  step("messages were queued, edited and removed");

  // The keys answer from the empty message box too.
  await box.click();
  await box.press("Control+Enter");
  await page.getByTestId("agent-message").last().waitFor({ timeout: 30000 });
  await page.getByText("turn").first().waitFor({ state: "detached", timeout: 1000 }).catch(() => {});
  await page.locator("[data-testid=tool-call]", { hasText: "uname" }).waitFor({ timeout: 30000 });
  await page.waitForFunction(() => !document.body.innerText.includes("Working…"), null, { timeout: 30000 });
  step("turn completed with reply, diff and command output");
  await shot("04-thread");

  // Mode switch: the next turn runs without asking.
  await page.getByLabel("Mode", { exact: true }).selectOption("yolo");
  await box.fill("Second turn in autonomous mode");
  await box.press("Enter");
  await page.waitForFunction(() => document.querySelectorAll("[data-testid=user-message]").length === 2);
  await page.waitForFunction(() => document.querySelectorAll("[data-testid=agent-message]").length >= 2, null, { timeout: 30000 });
  if (await page.getByTestId("permission").count() !== 0) throw new Error("autonomous mode asked for permission");
  step("autonomous turn ran without approval");

  // Replies to selected text: written beside it, kept in the message box, sent as one message.
  const passage = (n) => page.getByTestId("agent-message").nth(n).locator("p").first();
  const reply = page.getByRole("textbox", { name: "Reply to the selected text" });
  const added = page.getByRole("list", { name: "Added to the message" });
  await passage(0).click({ clickCount: 3 });
  await reply.waitFor();
  const said = await page.evaluate(() => getSelection().toString().trim());
  if (!said) throw new Error("the selection is gone, so it cannot be copied");
  await page.keyboard.type("Not a shortcut: j, k, n"); // goes to the field
  await page.waitForFunction(() => document.activeElement.value === "Not a shortcut: j, k, n");
  if (!(await page.evaluate(() => CSS.highlights.has("reply")))) throw new Error("the passage is not marked while the reply is written");
  await page.getByRole("heading").first().click(); // a reply that was begun stays
  await page.waitForTimeout(300);
  await reply.click();
  await shot("04-reply");
  await reply.press("Enter");
  await added.getByText("Not a shortcut: j, k, n").waitFor();
  await passage(1).click({ clickCount: 3 });
  await reply.fill("Second reply");
  await page.getByRole("button", { name: "Add to message" }).click();
  await passage(1).click({ clickCount: 3 });
  await reply.waitFor();
  await page.keyboard.press("Escape");
  await reply.waitFor({ state: "detached" });
  if ((await added.getByRole("listitem").count()) !== 2) throw new Error("two replies should wait");
  await shot("04-replies");
  await page.reload();
  await added.getByText("Second reply").waitFor();
  await box.press("Enter");
  const both = page.getByTestId("user-message").last();
  await both.getByText("Second reply").waitFor();
  if ((await both.locator("blockquote").count()) !== 2 || !(await both.innerText()).includes("Not a shortcut") || !(await both.locator("blockquote").first().innerText()).includes(said.split("\n")[0])) throw new Error("the replies were not sent with what they quote: " + (await both.innerText()));
  await added.waitFor({ state: "detached" });
  await page.waitForFunction(() => document.querySelectorAll("[data-testid=agent-message]").length >= 3, null, { timeout: 30000 });
  await both.scrollIntoViewIfNeeded();
  await shot("04-replies-sent");
  step("two replies to selected text were sent as one message");

  const sessionURL = page.url();
  writeState("session-url", sessionURL);

  await page.getByRole("link", { name: "Terminal" }).click();
  await page.locator("[data-testid=terminal][data-state=open]").waitFor({ timeout: 30000 });
  await page.getByTestId("terminal").click();
  await page.keyboard.type("id && ls ~ && echo TB-$((6*7))\n");
  await page.waitForFunction(() => document.querySelector("[data-testid=terminal]")?.innerText.includes("TB-42"), null, { timeout: 20000 });
  const term = await page.getByTestId("terminal").innerText();
  if (!term.includes("uid=1000(dev)")) throw new Error("terminal not running as dev: " + term);
  if (!term.includes("echo-1.txt")) throw new Error("agent's file not visible in the terminal");
  step("terminal works as dev and sees the agent's file");
  await page.setViewportSize({ width: 1100, height: 700 });
  await page.waitForTimeout(500);
  await page.keyboard.type("stty size\n");
  await page.waitForTimeout(800);
  await shot("05-terminal");
  // The shell outlives the page, and a dialog takes the keyboard from it.
  await page.keyboard.type("KEPT=yes; sleep 1000 &\n");
  await page.getByRole("link", { name: "Terminal" }).click(); // closes it
  await page.getByTestId("terminal").waitFor({ state: "detached" });
  await page.getByRole("link", { name: "Terminal" }).click();
  await page.waitForFunction(() => document.querySelector("[data-testid=terminal]")?.innerText.includes("KEPT=yes"), null, { timeout: 20000 });
  await page.getByTestId("terminal").click();
  await page.keyboard.type("echo kept-$KEPT $(jobs | wc -l) $PWD\n");
  await page.waitForFunction(() => document.querySelector("[data-testid=terminal]")?.innerText.includes("kept-yes 1 /home/dev"), null, { timeout: 20000 });
  if (/sbx-/.test(await page.getByTestId("terminal").innerText())) throw new Error("the prompt shows the sandbox");
  // A narrow window has the panel in full view, without the session's header.
  await page.getByRole("button", { name: "Search", exact: true }).click();
  await page.keyboard.type("Delete session");
  await page.keyboard.press("Enter");
  await page.getByRole("dialog", { name: /^Delete/ }).waitFor();
  if (!(await page.evaluate(() => !!document.activeElement.closest("dialog")))) throw new Error("the dialog did not take the focus");
  await page.keyboard.press("Escape");
  await page.getByRole("dialog").waitFor({ state: "detached" });
  step("the shell kept running while the terminal was closed; a dialog takes the keyboard");

  // It finishes while another page is open.
  await page.getByRole("link", { name: "Terminal" }).click(); // closes it
  await page.getByLabel("Mode", { exact: true }).selectOption("ask");
  await box.fill("Look at this");
  await page.getByTestId("file-input").setInputFiles({ name: "dot.png", mimeType: "image/png", buffer: png });
  await page.getByAltText("Image 1").waitFor();
  for (const [name, body] of [["program.bin", "a\0b"], ["notes.md", "# Notes\nThe door is blue."], ["spec.pdf", "%PDF-1.7\0"]])
    await page.getByTestId("file-input").setInputFiles({ name, mimeType: "", buffer: Buffer.from(body) });
  await page.getByRole("button", { name: "Remove spec.pdf" }).waitFor();
  await page.getByText("program.bin cannot be attached").waitFor({ state: "detached" }); // the next ones were fine
  await shot("05-files-attached");
  await box.press("Enter");
  await allow.waitFor({ timeout: 30000 });
  if (!(await page.getByAltText("Attached image 1").evaluate((i) => i.complete && i.naturalWidth === 5))) throw new Error("the image is not shown");
  await shot("05-image");
  await page.getByRole("button", { name: "Stop", exact: true }).click();
  await page.getByText("Stopped", { exact: true }).waitFor({ timeout: 20000 });
  await page.getByTestId("user-message").last().getByText("notes.md").waitFor();
  step("an image and files were sent, and Stop stopped the agent");
  await page.getByLabel("Mode", { exact: true }).selectOption("yolo");
  await box.fill("Say something with the image gone");
  await box.press("Enter");
  await page.getByRole("link", { name: "New session" }).click();
  await page.getByLabel("Finished", { exact: true }).waitFor({ timeout: 20000 });
  if ((await page.title()) !== "(1) Cot") throw new Error("title: " + (await page.title()));
  await page.getByTestId("session-list").getByRole("link").first().click();
  await page.waitForFunction(() => /^[^(].* – Cot$/.test(document.title), null, { timeout: 20000 });
  await sessionMenu(page, "Rename…");
  await page.getByLabel("Name", { exact: true }).fill("My first session");
  await page.getByRole("button", { name: "Rename", exact: true }).click();
  await page.getByRole("heading", { name: "My first session" }).waitFor();
  step("a finished session is marked until it is opened; renamed it");

  await page.keyboard.press("Control+Backquote");
  await page.locator("[data-testid=terminal][data-state=open]").waitFor({ timeout: 30000 });
  await page.getByTestId("terminal").click();
  await page.keyboard.press("Control+Backquote"); // from inside the shell
  await page.getByTestId("terminal").waitFor({ state: "detached" });
  await page.waitForFunction(() => document.activeElement?.getAttribute("aria-label") === "Message");
  await page.keyboard.press("Control+k");
  await page.getByRole("combobox", { name: "Command" }).fill("rename");
  await page.keyboard.press("Enter");
  await page.getByRole("dialog", { name: "Rename session" }).waitFor();
  await page.keyboard.press("Escape");
  await page.getByRole("dialog").waitFor({ state: "detached" });
  await page.keyboard.press("Escape"); // leaves the message box
  await page.keyboard.press("Shift+?");
  await page.getByRole("dialog", { name: "Keyboard shortcuts" }).waitFor();
  await shot("06-shortcuts");
  await page.keyboard.press("Escape");
  step("keyboard: Ctrl+` opens and closes the terminal from inside it, the palette runs commands, ? lists the shortcuts");

  await openSettings(page);
  await shot("06-settings");
  const sections = page.getByRole("navigation", { name: "Settings sections" });
  if (await sections.getByRole("link", { name: "Users" }).count()) throw new Error("a member is offered the Users page");
  await sections.getByRole("link", { name: "Credentials" }).click();
  await page.getByRole("heading", { name: "Credentials" }).waitFor();
  await shot("06-credentials");
  await page.getByRole("link", { name: "Back" }).click();
  await page.waitForURL(/\/sessions\//);
  step("settings open from the user's name, without admin pages for a member; Back returns to the session");
}
