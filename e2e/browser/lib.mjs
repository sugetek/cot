// Helpers that several browser flows use.

// The user's name at the bottom of the sidebar opens Settings, a dialog.
export async function openSettings(page) {
  await page.getByTestId("me").click();
  await page.getByRole("heading", { name: "General" }).waitFor();
}

export async function sessionMenu(page, item) {
  await page.getByRole("button", { name: "Session menu" }).click();
  await page.getByRole("button", { name: item }).click();
}

// Sets the theme in Settings and closes it.
export async function setTheme(page, value) {
  await openSettings(page);
  await page.getByLabel("Theme").selectOption(value);
  await page.getByRole("link", { name: "Back" }).click();
  await page.getByRole("heading", { name: "General" }).waitFor({ state: "detached" });
}

export const options = (page) => page.getByRole("button", { name: /^Model and options/ });

// A 5×5 red dot, to attach as an image.
export const png = Buffer.from("iVBORw0KGgoAAAANSUhEUgAAAAUAAAAFCAYAAACNbyblAAAAHElEQVQI12P4//8/w38GIAXDIBKE0DHxgljNBAAO9TXL0Y4OHwAAAABJRU5ErkJggg==", "base64");

// Opens the terminal if it is closed, runs a command there and returns what
// the terminal shows. The mark is one the terminal does not show yet.
export async function terminal(page, command, mark) {
  const term = page.getByTestId("terminal");
  if (!(await term.count())) await page.getByRole("link", { name: "Terminal" }).click();
  await page.locator("[data-testid=terminal][data-state=open]").waitFor({ timeout: 60000 });
  await term.click();
  await page.keyboard.type(`${command}; echo ${mark}-$((6*7))\n`);
  await page.waitForFunction((m) => document.querySelector("[data-testid=terminal]")?.innerText.includes(m), `${mark}-42`, { timeout: 30000 });
  return term.innerText();
}
