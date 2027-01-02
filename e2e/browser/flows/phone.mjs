// The phone layout: start a session from the list, approve, send, open the
// other screens and delete it.
export const device = { viewport: { width: 390, height: 664 }, isMobile: true, hasTouch: true };

export default async function ({ page, url, shot, step }) {
  // What is on top: the last sheet, or the screen. Without what it covers.
  const controls = () => page.evaluate(() => {
    // In a list that goes on, what is at its end can be scrolled up.
    const scrolls = (e) => { for (let p = e.parentElement; p; p = p.parentElement) if (/auto|scroll/.test(getComputedStyle(p).overflowY) && p.scrollTop + p.clientHeight < p.scrollHeight - 1) return true; return false; };
    const top = [...document.querySelectorAll("dialog[open]")].pop() ?? document.querySelector("[data-testid=phone]");
    return [...top.querySelectorAll("button, a, select, textarea, input")]
      // The thread has links and steps of its own; a screen's bar, composer, actions and sheets count.
      .filter((e) => !e.closest("[inert]") && !e.closest(".overscroll-contain:not(dialog *)"))
      .map((e) => ({ name: e.getAttribute("aria-label") ?? e.innerText, box: e.getBoundingClientRect(), more: scrolls(e), font: e.matches("select, textarea, input") ? parseFloat(getComputedStyle(e).fontSize) : 99 }))
      .filter((c) => c.box.width && c.box.height)
      .map(({ name, box, more, font }) => ({ name, width: box.width, height: box.height, font, out: box.left < 0 || box.right > innerWidth + 1, bottom: box.bottom, more }));
  });
  const roomy = async (where) => {
    await page.waitForTimeout(350); // a sheet rises
    const all = await controls();
    const bad = all.filter((c) => c.width < 43.5 || c.height < 43.5 || c.font < 16 || c.out);
    if (!all.length || bad.length) throw new Error(`${where}: too small for a finger, or off the screen: ${JSON.stringify(bad)}`);
    if (await page.evaluate(() => document.documentElement.scrollWidth > innerWidth)) throw new Error(`${where}: the page scrolls sideways`);
    const end = await page.evaluate(() => innerHeight);
    const under = all.filter((c) => c.bottom > end - SYSTEM_BAR && c.bottom <= end && !c.more);
    if (under.length) throw new Error(`${where}: under the system bar: ${JSON.stringify(under)}`);
  };
  // A screen with code: only its bar, as lines and the editor have their own sizes.
  const roomyBar = async (where) => {
    await page.waitForTimeout(350);
    const bad = await page.evaluate(() => [...[...document.querySelectorAll("header")].pop().querySelectorAll("button, a, input")]
      .map((e) => [e.getAttribute("aria-label") ?? e.innerText, e.getBoundingClientRect()]).filter(([, r]) => r.width < 43.5 || r.height < 43.5 || r.right > innerWidth + 1).map(([n]) => n));
    if (bad.length) throw new Error(`${where}: too small for a finger: ${bad}`);
    if (await page.evaluate(() => document.documentElement.scrollWidth > innerWidth)) throw new Error(`${where}: the page scrolls sideways`);
  };
  const closeSheet = async () => {
    const before = await page.locator("dialog[open]").count();
    await page.touchscreen.tap(195, 20); // beside it
    await page.waitForFunction((n) => document.querySelectorAll("dialog[open]").length < n, before);
  };

  // An iPhone with Cot on its home screen: the system bar lies over the page.
  const SYSTEM_BAR = 34;
  const cdp = await page.context().newCDPSession(page);
  await cdp.send("Emulation.setSafeAreaInsetsOverride", { insets: { bottom: SYSTEM_BAR, bottomMax: SYSTEM_BAR } });
  await page.goto(url);
  await page.getByRole("heading", { name: "Sessions" }).waitFor();
  await page.getByTestId("session-list").locator("a, p").first().waitFor();
  await roomy("the list");
  await shot("50-phone-list");
  await page.getByRole("button", { name: "Start a new session" }).tap();
  const sheet = page.getByRole("dialog", { name: "New session" });
  await sheet.getByRole("button", { name: "Agent and options" }).tap();
  await page.getByLabel("Agent", { exact: true }).selectOption("echo");
  await roomy("the agent");
  await closeSheet();
  await sheet.getByRole("button", { name: "Repositories" }).tap();
  const repos = page.getByRole("dialog", { name: "Repositories" });
  await repos.getByLabel("Search repositories").fill("acme/app");
  await repos.getByRole("checkbox", { name: "acme/app" }).first().tap();
  await page.getByTestId("picked-repo").waitFor();
  await closeSheet();
  await sheet.getByLabel("First message").fill("Hello from a phone");
  await roomy("a new session");
  await shot("51-phone-new-session");
  await sheet.getByLabel("First message").press("Enter");
  if (!(await sheet.getByLabel("First message").inputValue()).endsWith("\n")) throw new Error("Enter did not start a new line");
  await sheet.getByRole("button", { name: "Start session" }).tap();
  await page.waitForURL(/\/sessions\//, { timeout: 120000 });
  step("session started from the list");

  const allow = page.getByTestId("permission").getByRole("button", { name: "Allow", exact: true });
  await allow.waitFor({ timeout: 60000 });
  await page.getByTestId("state").getByText("Needs approval").waitFor();
  await roomy("an approval");
  await shot("52-phone-approval");
  await page.getByRole("link", { name: "Back" }).tap();
  await page.getByRole("heading", { name: "Needs approval" }).waitFor();
  await shot("53-phone-waiting");
  // From opening Cot: the session, then Allow.
  await page.goto(url);
  await page.getByTestId("session-list").getByRole("link").first().tap();
  await allow.tap();
  await page.getByTestId("agent-message").last().waitFor({ timeout: 30000 });
  await page.waitForFunction(() => !document.body.innerText.includes("Working"), null, { timeout: 30000 });
  step("a waiting approval took two taps from opening Cot");

  const share = await page.getByTestId("chat").evaluate((e, bar) => e.querySelector(".overflow-y-auto").getBoundingClientRect().height / (innerHeight - bar), SYSTEM_BAR);
  if (share < 0.8) throw new Error(`the conversation has only ${Math.round(share * 100)}% of the screen`);
  await roomy("a session");
  await shot("54-phone-session");
  await page.getByRole("button", { name: "Files and options" }).tap();
  await page.getByLabel("Mode", { exact: true }).selectOption("yolo");
  await roomy("files and options");
  await closeSheet();
  const box = page.getByLabel("Message", { exact: true });
  await box.fill("Second turn in autonomous mode, see [the readme](README.md:1)");
  await page.getByRole("button", { name: "Send", exact: true }).tap();
  await page.waitForFunction(() => document.querySelectorAll("[data-testid=agent-message]").length >= 2, null, { timeout: 30000 });
  if (await box.evaluate((e) => e === document.activeElement)) throw new Error("the keyboard stays over the answer");
  step("the conversation has most of the screen; a mode picked behind + applied");

  // A link of the agent to a file opens it, and Back returns to the session.
  await page.getByTestId("agent-message").getByRole("link", { name: "the readme" }).tap();
  await page.getByTestId("markdown-file").getByText("three").waitFor({ timeout: 30000 });
  await roomyBar("a Markdown file");
  await shot("54-phone-markdown");
  await page.getByRole("link", { name: "Back" }).last().tap();
  await page.getByTestId("markdown-file").waitFor({ state: "detached" });
  await box.waitFor();
  step("a file linked by the agent opened as a preview");

  // Text selected with a finger: the handles send no pointer events.
  await page.getByTestId("agent-message").first().locator("p").first().evaluate((e) => getSelection().selectAllChildren(e));
  await page.getByRole("button", { name: "Reply", exact: true }).tap();
  await page.getByLabel("Reply to the selected text").fill("From the phone");
  await roomy("a reply");
  await shot("54-phone-reply");
  await page.getByRole("button", { name: "Add to message" }).tap();
  const added = page.getByRole("list", { name: "Added to the message" });
  await added.getByText("From the phone").waitFor();
  await roomy("a reply in the message box");
  await shot("54-phone-replies");
  await added.getByRole("button", { name: "Remove reply 1" }).tap();
  await added.waitFor({ state: "detached" });
  step("a reply to selected text was added and removed");

  // Review: a tap on a line comments on it.
  await page.getByTestId("git-actions").getByRole("link", { name: /Review/ }).tap({ timeout: 30000 });
  const changes = page.getByTestId("changes");
  await changes.getByText("echo-1.txt").waitFor({ timeout: 30000 });
  await roomyBar("changes");
  await changes.locator("[data-line]").first().tap();
  await page.getByLabel("Comment", { exact: true }).fill("Say good morning instead");
  await page.getByRole("button", { name: "Add comment" }).tap();
  await changes.getByTestId("comment").getByText("Say good morning instead").waitFor();
  await shot("57-phone-changes");
  await page.getByRole("button", { name: "Send to the agent" }).tap();
  await changes.waitFor({ state: "detached" });
  await page.getByTestId("user-message").getByText("Say good morning instead").waitFor({ timeout: 30000 });
  await page.waitForFunction(() => document.querySelectorAll("[data-testid=agent-message]").length >= 3, null, { timeout: 30000 });
  step("a comment on a changed line went to the agent");

  const menu = page.getByRole("button", { name: "Session menu" });
  await menu.tap();
  await roomy("the session menu");
  await shot("55-phone-menu");
  await page.getByRole("link", { name: "Files" }).tap();
  await page.getByTestId("files").getByText("echo-1.txt").tap({ timeout: 30000 });
  await page.getByTestId("editor").getByText("Hello from a phone").waitFor({ timeout: 30000 });
  await roomyBar("a file");
  await shot("58-phone-file");
  await page.getByRole("link", { name: "Back" }).last().tap();
  await page.getByTestId("editor").waitFor({ state: "detached" });
  await page.getByTestId("files").getByRole("link", { name: "Back" }).tap();
  await page.getByTestId("files").waitFor({ state: "detached" });
  await menu.tap();
  await page.getByRole("link", { name: "Terminal" }).tap();
  await page.locator("[data-testid=terminal][data-state=open]").waitFor({ timeout: 30000 });
  const keys = page.getByRole("toolbar", { name: "Keys" });
  const end = await keys.evaluate((e) => innerHeight - e.getBoundingClientRect().bottom);
  if (end < SYSTEM_BAR) throw new Error(`the keys of the terminal are under the system bar: ${end}px`);
  await page.getByTestId("terminal").tap();
  await page.keyboard.type("printf 'a\\nbb\\n' ");
  await keys.getByRole("button", { name: "Pipe" }).tap();
  await page.keyboard.type(" wc -l; echo T-$((6*7))\n");
  await page.waitForFunction(() => document.querySelector("[data-testid=terminal]")?.innerText.includes("T-42"), null, { timeout: 20000 });
  await page.keyboard.type("sleep 500\n");
  await page.waitForTimeout(300);
  await keys.getByRole("button", { name: "Ctrl" }).tap();
  await page.keyboard.type("c");
  await keys.getByRole("button", { name: "Up" }).tap(); // the last command again
  await page.waitForFunction(() => document.querySelector("[data-testid=terminal]")?.innerText.match(/sleep 500/g)?.length >= 2, null, { timeout: 20000 });
  await shot("56-phone-terminal");
  await page.goBack(); // the phone's own
  await box.waitFor();
  await page.getByTestId("files").waitFor({ state: "detached" });
  step("files and the terminal open from the menu, and both ways back lead to the session");

  // The same address in the other layout, and back.
  await page.setViewportSize({ width: 844, height: 390 }); // sideways
  await page.getByTestId("phone").waitFor();
  await page.setViewportSize({ width: 820, height: 1180 }); // a tablet
  await page.getByRole("link", { name: "New session" }).waitFor();
  if (await page.getByTestId("phone").count()) throw new Error("a tablet got the phone layout");
  await page.setViewportSize(device.viewport);
  await page.getByTestId("phone").waitFor();
  step("a phone held sideways keeps the phone layout, a tablet gets the other one");

  await menu.tap();
  await page.getByRole("button", { name: "Delete…" }).tap();
  await page.getByRole("dialog", { name: /Delete/ }).getByRole("button", { name: /^Delete/ }).tap();
  await page.getByRole("heading", { name: "Sessions" }).waitFor({ timeout: 30000 });
  const tabs = page.getByRole("navigation", { name: "Main" });
  for (const name of ["Projects", "Automations", "Settings"]) {
    await tabs.getByRole("link", { name }).tap();
    await page.getByRole("heading", { name, exact: true }).waitFor();
    await roomy(name);
  }
  await page.goBack(); // the phone's own, past the other tabs
  await page.getByRole("heading", { name: "Sessions" }).waitFor();
  await tabs.getByRole("link", { name: "Settings" }).tap();
  await page.getByRole("link", { name: "Credentials" }).tap();
  await page.getByRole("heading", { name: "Credentials" }).waitFor();
  if (await tabs.count()) throw new Error("a deeper screen has the tabs");
  await page.getByRole("link", { name: "Back" }).tap();
  await page.getByRole("heading", { name: "Settings" }).waitFor();
  await page.getByRole("link", { name: "Environments" }).tap();
  await page.getByRole("heading", { name: "Environments" }).waitFor();
  await page.getByRole("link", { name: /^default/ }).first().tap();
  await page.getByText("Setup script").first().waitFor();
  await shot("57-phone-environment");
  await page.getByRole("link", { name: "Back" }).tap();
  await page.getByRole("heading", { name: "Environments" }).waitFor();
  const wide = await page.evaluate(() => document.documentElement.scrollWidth - innerWidth);
  if (wide > 0) throw new Error(`the page scrolls sideways by ${wide}px`);
  step("deleted the session, switched tabs, and looked at the settings and an environment");

  await page.goto(new URL("/automations", page.url()).href);
  await page.getByRole("link", { name: "New automation" }).first().tap();
  await page.getByRole("heading", { name: "New automation" }).waitFor();
  await page.getByRole("link", { name: "Back" }).tap();
  await page.getByRole("heading", { name: "Automations" }).waitFor();
  step("the form of a new automation opens, and its way back leads to the list");
}
