// The phone layout: start a session from the list, approve, send, open the
// other screens and delete it.
export const device = { viewport: { width: 390, height: 664 }, isMobile: true, hasTouch: true };

export default async function ({ page, url, shot, step }) {
  // What is on top: the last sheet, or the screen. Without what it covers.
  const controls = () => page.evaluate(() => {
    const top = [...document.querySelectorAll("dialog[open]")].pop() ?? document.querySelector("[data-testid=phone]");
    return [...top.querySelectorAll("button, a, select, textarea, input")]
      // The thread has links and steps of its own; a screen's bar, composer, actions and sheets count.
      .filter((e) => !e.closest("[inert]") && !e.closest(".overscroll-contain:not(dialog *)"))
      .map((e) => ({ name: e.getAttribute("aria-label") ?? e.innerText, box: e.getBoundingClientRect(), font: e.matches("select, textarea, input") ? parseFloat(getComputedStyle(e).fontSize) : 99 }))
      .filter((c) => c.box.width && c.box.height)
      .map(({ name, box, font }) => ({ name, width: box.width, height: box.height, font, out: box.left < 0 || box.right > innerWidth + 1 }));
  });
  const roomy = async (where) => {
    await page.waitForTimeout(350); // a sheet rises
    const all = await controls();
    const bad = all.filter((c) => c.width < 43.5 || c.height < 43.5 || c.font < 16 || c.out);
    if (!all.length || bad.length) throw new Error(`${where}: too small for a finger, or off the screen: ${JSON.stringify(bad)}`);
    if (await page.evaluate(() => document.documentElement.scrollWidth > innerWidth)) throw new Error(`${where}: the page scrolls sideways`);
  };
  const closeSheet = async () => {
    const before = await page.locator("dialog[open]").count();
    await page.touchscreen.tap(195, 20); // beside it
    await page.waitForFunction((n) => document.querySelectorAll("dialog[open]").length < n, before);
  };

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
  await page.getByRole("heading", { name: "Waiting on you" }).waitFor();
  await shot("53-phone-waiting");
  // From opening Cot: the session, then Allow.
  await page.goto(url);
  await page.getByTestId("session-list").getByRole("link").first().tap();
  await allow.tap();
  await page.getByTestId("agent-message").last().waitFor({ timeout: 30000 });
  await page.waitForFunction(() => !document.body.innerText.includes("Working"), null, { timeout: 30000 });
  step("a waiting approval took two taps from opening Cot");

  const share = await page.getByTestId("chat").evaluate((e) => e.querySelector(".overflow-y-auto").getBoundingClientRect().height / innerHeight);
  if (share < 0.8) throw new Error(`the conversation has only ${Math.round(share * 100)}% of the screen`);
  await roomy("a session");
  await shot("54-phone-session");
  await page.getByRole("button", { name: "Images and options" }).tap();
  await page.getByLabel("Mode", { exact: true }).selectOption("yolo");
  await roomy("images and options");
  await closeSheet();
  const box = page.getByLabel("Message", { exact: true });
  await box.fill("Second turn in autonomous mode");
  await page.getByRole("button", { name: "Send", exact: true }).tap();
  await page.waitForFunction(() => document.querySelectorAll("[data-testid=agent-message]").length >= 2, null, { timeout: 30000 });
  if (await box.evaluate((e) => e === document.activeElement)) throw new Error("the keyboard stays over the answer");
  step("the conversation has most of the screen; a mode picked behind + applied");

  const menu = page.getByRole("button", { name: "Session menu" });
  await menu.tap();
  await roomy("the session menu");
  await shot("55-phone-menu");
  await page.getByRole("link", { name: "Files" }).tap();
  await page.getByTestId("files").getByText("echo-1.txt").waitFor({ timeout: 30000 });
  await page.getByRole("link", { name: "Back" }).first().tap();
  await menu.tap();
  await page.getByRole("link", { name: "Terminal" }).tap();
  await page.locator("[data-testid=terminal][data-state=open]").waitFor({ timeout: 30000 });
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
  await page.getByRole("button", { name: "More" }).tap();
  await page.getByRole("link", { name: "Settings" }).tap();
  await page.getByRole("link", { name: "Credentials" }).tap();
  await page.getByRole("heading", { name: "Credentials" }).waitFor();
  await page.getByRole("link", { name: "Settings" }).tap();
  await page.getByRole("heading", { name: "Settings" }).waitFor();
  step("deleted the session, and looked at the settings");
}
