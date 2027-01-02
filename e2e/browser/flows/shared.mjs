// As bob: a project that alice shares with him. He talks to it and answers its
// threads, but does not change it, and has no terminal there.
export default async function ({ page, url, shot, step, readState }) {
  await page.goto(readState("project-url"));
  await page.getByText("Shared by alice").waitFor();
  await page.getByLabel("Message", { exact: true }).first().fill("Hello from bob");
  await page.getByLabel("Message", { exact: true }).first().press("Enter");
  await page.getByTestId("user-message").filter({ hasText: "Hello from bob" }).waitFor({ timeout: 60000 });
  await page.getByText("You", { exact: true }).waitFor();
  await shot("82-shared-project");
  await page.getByTestId("started-threads").first().getByRole("link").first().click();
  await page.getByRole("link", { name: "Open the full session" }).click();
  await page.getByRole("link", { name: "Files", exact: true }).waitFor();
  if (await page.getByRole("link", { name: "Terminal" }).count()) throw new Error("a member gets a terminal");
  await page.goto(readState("project-url") + "/settings");
  await page.getByText("Use yen.").waitFor();
  if (await page.getByRole("button", { name: "Delete…" }).count()) throw new Error("a member can delete the project");
  await shot("83-shared-settings");
  step("bob works in alice's project, without its settings and terminals");
  await page.getByRole("button", { name: "Leave project…" }).click();
  await page.getByRole("dialog").getByRole("button", { name: "Leave project" }).click();
  await page.getByRole("heading", { name: "Projects", exact: true }).waitFor();
  await page.getByText("No projects yet.").waitFor();
  step("bob left it");
}
