---
version: alpha
name: Cot
description: Web UI for running coding-agent sessions on your own machine.
colors:
  canvas: "#ffffff"
  ground: "#fdfdfd"
  raised: "#ffffff"
  box: "#ffffff"
  input: "#f3f3f3"
  selected: "#ebebeb"
  message: "#f1f1f1"
  action: "#191919"
  on-action: "#ffffff"
  on-switch: "#ffffff"
  switch: "#3f7bd9"
  switch-off: "#b8b8b8"
  link: "#2a62b8"
  ink: "#191919"
  ink-soft: "#666666"
  ink-medium: "#404040"
  on-ink: "#fafafa"
  line: "#e3e3e3"
  edge: "#d9d9d9"
  field: "#8c8c8c"
  fill: "#0000000a"
  fill-hover: "#00000014"
  scrim: "#00000052"
  machine: "#f7f7f7"
  machine-raised: "#ececec"
  terminal: "#ffffff"
  machine-ink: "#191919"
  machine-ink-soft: "#666666"
  machine-line: "#e3e3e3"
  live: "#10b981"
  waiting: "#d97706"
  success-text: "#047857"
  success-tint: "#10b9811f"
  warning-text: "#a8460b"
  warning-tint: "#f59e0b21"
  danger-text: "#b91c1c"
  danger-tint: "#ef44441a"
  merged-text: "#6d28d9"
  merged-tint: "#8b5cf61f"
  diff-add: "#047857"
  diff-add-tint: "#10b9811a"
  diff-del: "#b91c1c"
  diff-del-tint: "#ef444417"
  code-yellow: "#92600a"
  code-blue: "#1d4ed8"
  code-magenta: "#7c3aed"
  code-cyan: "#0e7490"
typography:
  display:
    fontFamily: Inter
    fontSize: 30px
    lineHeight: 36px
    fontWeight: 400
    letterSpacing: -0.022em
  heading:
    fontFamily: Inter
    fontSize: 20px
    lineHeight: 28px
    fontWeight: 600
    letterSpacing: -0.015em
  lead:
    fontFamily: Inter
    fontSize: 18px
    lineHeight: 26px
    fontWeight: 400
    letterSpacing: -0.01em
  title:
    fontFamily: Inter
    fontSize: 14px
    lineHeight: 20px
    fontWeight: 500
  prose:
    fontFamily: Inter
    fontSize: 15px
    lineHeight: 24px
    fontWeight: 400
  body:
    fontFamily: Inter
    fontSize: 14px
    lineHeight: 20px
    fontWeight: 400
  label:
    fontFamily: Inter
    fontSize: 14px
    lineHeight: 20px
    fontWeight: 500
  caption:
    fontFamily: Inter
    fontSize: 12px
    lineHeight: 16px
    fontWeight: 400
  code:
    fontFamily: JetBrains Mono
    fontSize: 13px
    lineHeight: 21px
    fontWeight: 400
  code-small:
    fontFamily: JetBrains Mono
    fontSize: 12px
    lineHeight: 18px
    fontWeight: 400
rounded:
  code: 6px
  control: 8px
  tile: 10px
  card: 12px
  box: 14px
  pill: 999px
spacing:
  gutter: 6px
  control: 8px
  stack: 12px
  card: 16px
  section: 28px
components:
  button-primary:
    backgroundColor: "{colors.action}"
    textColor: "{colors.on-action}"
    typography: "{typography.label}"
    rounded: "{rounded.control}"
    height: 32px
    padding: 0 12px
  button-secondary:
    backgroundColor: "{colors.raised}"
    textColor: "{colors.ink}"
    typography: "{typography.label}"
    border: "1px {colors.edge}"
    rounded: "{rounded.control}"
    height: 32px
    padding: 0 12px
  button-secondary-hover:
    backgroundColor: "{colors.fill}"
    textColor: "{colors.ink}"
  button-danger:
    backgroundColor: "{colors.danger-text}"
    textColor: "{colors.on-ink}"
    typography: "{typography.label}"
    rounded: "{rounded.control}"
    height: 32px
    padding: 0 12px
  panel:
    backgroundColor: "{colors.raised}"
    textColor: "{colors.ink}"
    rounded: "{rounded.card}"
    padding: 16px
  session-row:
    textColor: "{colors.ink}"
    typography: "{typography.body}"
    rounded: "{rounded.control}"
    padding: 8px
  session-row-selected:
    backgroundColor: "{colors.selected}"
    textColor: "{colors.ink}"
  status-pill:
    backgroundColor: "{colors.fill}"
    textColor: "{colors.ink-medium}"
    typography: "{typography.caption}"
    rounded: "{rounded.pill}"
    padding: 3px 9px
  status-pill-waiting:
    backgroundColor: "{colors.warning-tint}"
    textColor: "{colors.warning-text}"
  status-pill-error:
    backgroundColor: "{colors.danger-tint}"
    textColor: "{colors.danger-text}"
  user-message:
    backgroundColor: "{colors.message}"
    textColor: "{colors.ink}"
    typography: "{typography.prose}"
    rounded: "{rounded.card}"
    padding: 8px 14px
  tool-card:
    backgroundColor: "{colors.machine}"
    textColor: "{colors.machine-ink}"
    rounded: "{rounded.tile}"
    padding: 11px 13px
  terminal:
    backgroundColor: "{colors.terminal}"
    textColor: "{colors.machine-ink}"
    typography: "{typography.code}"
    rounded: "{rounded.tile}"
    padding: 14px
  composer:
    backgroundColor: "{colors.box}"
    textColor: "{colors.ink}"
    typography: "{typography.prose}"
    border: "1px {colors.edge}"
    rounded: "{rounded.box}"
    padding: 6px
  button-send:
    backgroundColor: "{colors.action}"
    textColor: "{colors.on-action}"
    rounded: "{rounded.control}"
    size: 32px
  field:
    backgroundColor: "{colors.input}"
    textColor: "{colors.ink}"
    typography: "{typography.body}"
    rounded: "{rounded.control}"
    padding: 6px 12px
  switch:
    backgroundColor: "{colors.switch-off}"
    rounded: "{rounded.pill}"
    width: 36px
    height: 20px
  switch-on:
    backgroundColor: "{colors.switch}"
---

## Overview

Cot is where people start coding agents, follow their work, approve actions and review changes. The interface is crisp, quiet and almost monochrome: neutral greys on white in light, on near-black in dark. The main action, sending a message included, is ink. Everything is flat. The agent's work is the most colourful thing on screen.

People work with sessions. Never show or name the sandbox behind one.

## Colors

- `canvas` is the page: the thread, the side panel and settings pages sit on it. `ground` is the sidebar, a shade off it; a `line` divides the two. `raised` is for panels, buttons, the details, menus and dialogs. `box` is the composer and approvals (see Boxes). `input` fills form fields.
- `selected` is the open session, section or panel button. `message` is what the user wrote in the thread. Both are plain fills.
- `machine` and `terminal` hold what a machine prints or reads: code blocks, tool output, diffs, the file editor and the terminal. They follow the theme, light in light and dark in dark, with a `machine-line` edge.
- Every neutral is a true grey. Do not tint them.
- `action` is the primary button and the send button: near-black in light, near-white in dark. `switch` is a switch that is on, and ticked checkboxes. Links in agent messages are `link`; links in the app's own text are `ink` with an underline.
- Hue otherwise means status, and only these: green for live or passed, amber for waiting on the user or asking for their care before they go on, red for failed or destructive, violet (`merged-text`) for a merged pull request.
- One exception: the syntax colours (`code-*`) on machine panels.
- Never signal status by colour alone; keep the word next to it, or in the heading above it.
- Put `ink-soft` on `canvas`, `ground`, `raised`, `selected` or `message` only. On tints use the matching `-text` colour. On machine panels the dimmest text is `machine-ink-soft`.
- `live` and `waiting` are for dots and bars, not text. Words in amber are `warning-text`.
- The app icon is a cloud with a terminal prompt (`>_`) for a face: near-white on a near-black tile, in both themes, with no hue. A thin light edge keeps the tile visible on the dark canvas.

## Themes

Light is the default token set above. Dark replaces these values and changes nothing else: same type, spacing, shapes and layout.

| Token | Dark |
| --- | --- |
| `canvas` | `#141414` |
| `ground` | `#181818` |
| `raised` | `#1f1f1f` |
| `box` | `#242424` |
| `input` | `#2a2a2a` |
| `selected` | `#2e2e2e` |
| `message` | `#222222` |
| `action` | `#f0f0f0` |
| `on-action` | `#191919` |
| `on-switch` | `#ffffff` |
| `switch` | `#407bd9` |
| `switch-off` | `#4c4c4c` |
| `link` | `#79a9eb` |
| `ink` | `#efefef` |
| `ink-soft` | `#a0a0a0` |
| `ink-medium` | `#d0d0d0` |
| `on-ink` | `#141414` |
| `line` | `#ffffff17` |
| `edge` | `#ffffff24` |
| `field` | `#737373` |
| `fill` | `#ffffff0f` |
| `fill-hover` | `#ffffff1a` |
| `scrim` | `#00000099` |
| `machine` | `#1a1a1a` |
| `machine-raised` | `#262626` |
| `terminal` | `#141414` |
| `machine-ink` | `#efefef` |
| `machine-ink-soft` | `#a0a0a0` |
| `machine-line` | `#ffffff17` |
| `live` | `#34d399` |
| `waiting` | `#fbbf24` |
| `success-text` | `#34d399` |
| `success-tint` | `#10b98126` |
| `warning-text` | `#fbbf24` |
| `warning-tint` | `#f59e0b29` |
| `danger-text` | `#f87171` |
| `danger-tint` | `#ef444429` |
| `merged-text` | `#c4b5fd` |
| `merged-tint` | `#8b5cf633` |
| `diff-add` | `#34d399` |
| `diff-add-tint` | `#10b98121` |
| `diff-del` | `#f87171` |
| `diff-del-tint` | `#ef444421` |
| `code-yellow` | `#fbbf24` |
| `code-blue` | `#60a5fa` |
| `code-magenta` | `#c4b5fd` |
| `code-cyan` | `#22d3ee` |

- **Depth is lightness.** `canvas` is the darkest, `ground` a step lighter, then `raised`, `box` and `input`; hairlines do the rest. Avoid milky grey fills over large areas.
- Shadows barely show on dark. Floating things rely on `raised` and the hairline.
- Follow the system setting by default, with a System, Light or Dark choice that is remembered. Apply it before the first paint so the page never flashes the other theme.
- Switch everything together, including `color-scheme`, scrollbars, form controls and the xterm theme. Switching is instant, without a transition.
- Components use roles only, never a raw colour or a per-theme exception. Check every new screen in both themes.

## Boxes

- **Box** (`.box`): where the user writes or answers on the page: the composer and approvals. `box` with a 1px `edge` and, in light, a faint shadow. While the user writes, its edge is `field`.
- **Floating** (`.box-float`, through `floatCls`): menus, dialogs, toasts, tooltips and the buttons over the chat. The same shape on `raised`, with `--shadow-float`.
- Everything is opaque and flat: no gradients, no glow, no blur, no shine.

## Typography

- Three weights, each with one job: 400 for text, 500 for things you act on or pick out (buttons, labels, `title`, the open session), 600 for `heading` and bold in messages. Never go above 600. `display` stays at 400: at its size, weight would shout. Colour stays quiet, so headings carry the structure of a screen.
- A heading is set in a heading role, not by adding weight to body text. Setting labels and form labels are `label`, not `title`.
- `display` is for the new-session page and sign-in. `heading` opens every other page. `title` names a session, a card, a dialog or a section inside a page.
- `lead` is the large 400 sentence of a two-tone statement, never a heading. **Two-tone lead-in:** where a short statement is followed by its explanation, set the first sentence in `ink` and the rest in `ink-soft`. Use it for empty states and setup help. Do not apply it to agent messages, which are plain `ink`.
- `prose` is for the conversation: what the user and the agent write. The rest of the app uses `body` and smaller. Paragraphs and lists in agent messages stop at 72 characters; code blocks, diffs and tables use the full width.
- Inter loads with its optical-size axis, so `display` and `heading` get Inter's display cut, which is tighter and sharper. Keep `font-optical-sizing: auto`.
- Headings balance their lines (`text-wrap: balance`); agent messages avoid single-word last lines (`text-wrap: pretty`).
- Write headings and labels in sentence case, with no uppercase tracking.
- Use mono for anything a machine reads or prints: commands, paths, branches, diffs, tokens. Ligatures are off there, so "===" stays three characters. Use tabular numerals for times and counts.
- Bundle Inter (with its weight and optical-size axes) and JetBrains Mono with the UI. The content security policy blocks font CDNs, and Cot must work offline.

## Words

Rules for all text in the app, wherever it is written: components, toasts, alerts, and errors from the server. Show less. Text that explains how Cot works belongs in `docs/features.md`.

**Before adding a hint,** try in this order: a clearer label, a better default, a placeholder with an example, no text at all. A hint earns its place only if the user would choose wrongly without it.

| Text | Limit | Write |
| --- | --- | --- |
| Button, menu item | 1–3 words | A verb and what it acts on: "Add skill". The dialog it opens uses the same words. |
| Label, title | 1–4 words | The name of the thing, not a sentence: "Startup script" |
| Hint, page subtitle, text under an option | One sentence, 12 words | What it does for the user, or the one limit they must know |
| Toast | 2–5 words | What happened: "Limit saved", "Could not copy the link" |
| Empty state | Two short sentences | What is missing, then the next step: "No app is running. Ask the agent to start the dev server." |
| Error | Two short sentences | What failed, then the fix. Raw output goes behind "Details". |
| Step in setup instructions | One action, 20 words | What to do, in the words of the other service: "Under OAuth & Permissions, install the app." |
| Confirmation | Two short sentences | What is lost, and what stays if they might fear for it |

Names and values put into a text do not count. Only a warning about lost data, security or cost may run longer, and then by one sentence.

- **Leave out** how it works inside, when it runs, what stays the same, edge cases, and reasons. An edge case is explained when it happens, by the message about it.
- **Don't repeat** the label, the title or what the screen already shows. A switch named "Word wrap" needs no "Turns on word wrap".
- **Same hint in both states.** A switch says what it does when on. Don't write a second text for off.
- **Say "you", or start with the verb.** Use the present tense and the active voice. Cot is "Cot", never "we"; the agent goes by its name or "the agent".
- **Use the user's words** and one word per thing: session, project, thread (a session of a project), environment, repository, agent, automation. Not sandbox, container, instance, payload or runner, except on admin pages.
- **Be plain.** No "please", "sorry", "simply", "successfully" or exclamation marks. No praise, no jokes.
- **Be exact.** "Could not reach GitHub", not "Something went wrong". Use numerals: "3 files".
- **Punctuation:** sentence case. A full stop after sentences, none after labels, buttons and toasts. "…" on a menu item or button that asks for more first, and on work in progress: "Cloning…".

| Too long | Right |
| --- | --- |
| When a session has been quiet for a while, its agent reads what you two said and adds what will matter later. This uses a little of your plan with that agent. You see each change in the session and can undo it. | Agents save useful facts from your sessions. Uses some of your plan. |
| What sessions start with: a Debian setup script, a startup script and network access. Each machine builds an environment when a session first needs it, and keeps it until the setup script changes. | The setup, scripts and network access that sessions start with. |
| Continue with another agent when one's plan limit is used up. Sessions and automations both follow this. | Switch agents when a plan limit is used up. |
| As you open it in a browser. Cot on this computer calls the server; the server cannot reach this computer. | The address you open in a browser. |

The first one keeps a second sentence because it is about cost.

**Check before you finish:** list every text you added or changed, count the words, and cut what breaks a limit. Then read each screen with its hints covered; a hint you did not miss goes.

## Layout

- Scrollbars are thin and hidden until the pointer or the keyboard focus is in the area. They use `scroll`, or `machine-scroll` on machine panels.
- The shell is two flat columns: the sidebar on `ground`, a `line`, and the page on `canvas`. The sidebar has the toggle and search as icons on top, then New session, then the projects, a row each, the sessions, and Settings and Automations as icons at the bottom. The toggle and search stay in the top-left corner when the sidebar is hidden; in the Mac app they sit beside the window buttons and there is no title bar.
- A session's header is part of the page, not a panel: an icon for where the session works and the title, with the session menu next to it, the status, and the buttons of the details and the side panels, which are icons. In place of the icon, the session of a project or an automation has its name before the title ("Website / Fix the tests"). The header is one line and the same whatever is open beside the chat: no repository, environment or branch. In the Mac app it is the title bar and moves the window.
- A session has three places: the rail of sessions, the thread, and an optional side panel for changes, files, the terminal or a preview of the session's web app. The buttons in the header open and close it; there is no button for the thread, which is always there. The side panel is flat, on `canvas`, and takes the full height of the window, beside the header too; a single `line` divides it from the header and the thread. In full view, and in windows under 1280px, it takes the place of the thread and the header, whose panel buttons stay in the top-right corner, and the chat floats over it (see Floating chat). The line can be dragged, also with the arrow keys, and Cot remembers the width.
- **Floating chat:** over a side panel in full view, centered at the bottom, up to 640px wide. As one line it is the message box without its pickers, floating, in a 64px strip that the panel leaves free, so it never covers a prompt or the last lines of a file. The arrow in it, or the quiet text on its left (what the agent does now, or how its last answer starts, where there is room), opens the whole conversation as a floating card over the panel. So does the focus in the message box. A click or the focus outside the card, Escape or the arrow makes it one line again. The card grows out of the line, and shrinks back into it, in 240–280ms; the message box moves along. An approval stands above the line, also over the panel. Nothing restarts when switching: the thread and the panel stay mounted.
- **New session:** one row above the message box says where the agent works: a menu with this computer and the cloud's environments in one list, then the folder or the repositories, then Worktree, only for a folder with Git. Several repositories are one button, "pos-backend +2". Branches are in the menu, on the right of each picked row, and open a second menu beside it; on a phone it takes the first one's place. Picked rows keep their place while the menu is open.
- **Details:** where there is room beside the chat (1000px without the sidebar) and no side panel is open, a `raised` card on the right says where the agent works (environment, repositories, branch), what it used (each plan limit, context) and what became of it (changes). Changes are one row with the totals until there is a pull request. Then each pull request has a row: its icon and title, and in small type the repository, number, totals and checks (a green dot once they passed, else words); its "⋯" menu has the rest, with **Follow** as a checkbox. Repositories with changes but no pull request follow. Its button in the header hides it, and Cot remembers that. Without it, the environment and the branch are in the session menu, and plan and context usage under the composer.
- In the rail, put sessions that wait on the user where they cannot be missed, grouped apart from those that are working. Order follows the conversation: looking at a session never moves it.
- Inside a panel, separate sections with space first, then a single `line` hairline.
- Narrow windows and phones get the phone layout (see Phone), not a squeezed version of this one.

- **Project:** its conversation is a chat like any other. The overview of its threads is a card on the right, where a session has its details. While it stands beside the chat, it has the plan and context usage at its foot; else they are under the composer, also while a thread is open. A thread opens in that place as a small chat, divided by a `line`: only its title, messages, approvals and message box with its pickers, and buttons to mark it as done, open the full session and close it. A thread's plan and context usage are in its full session. Both message boxes stand at the same height. The line can be dragged, also with the arrow keys, and Cot remembers the width; the thread gets at least 320px and leaves the conversation 352px. In the conversation, threads that were started are one tile with a row each, and what they report is one quiet line. In windows without room for both, the thread takes the chat's place. On the phone, the overview and each thread are screens.
- **Automation:** its page is for reading: Edit, Run now and the Active switch beside the title, then the history of runs on the left and what it does on the right, split by hairlines. The form is a page of its own, behind Edit. On the phone the history comes first, and what it does under it.

## Phone

Phones have a layout of their own, in `apps/web/src/phone`. It shares colours, boxes, messages, approvals and dialogs with the desktop layout, but none of its arrangement. A window narrower than 768px gets it, and so does a phone held sideways; tablets get the desktop layout. The addresses are the same.

- **One screen at a time**, under one 56px bar: back on the left, the title with a quiet line under it, one "⋯" on the right. Back goes one level up, and the phone's own Back does the same.
- **Tabs:** Sessions, Projects, Automations and Settings have a bar at the bottom instead of a way back, with a `line` above it. Icons only, 48px high; the open one is `ink` on a `selected` pill, and a dot marks another that needs approval. The message box of the sessions stands in the same bar. Deeper screens have no tabs. The phone's own Back leads from any tab to the sessions.
- **The conversation gets at least 80% of a session's screen**, not counting the system bar. The line under the title says the status when there is one, else the repository. Everything else waits in a sheet.
- **Sheet:** rises from the bottom over the `scrim`, with a handle. Rows are 48px, with the current value in `ink-soft` on the right. It closes on a tap beside it, a pull down, Escape and Android's Back. Pickers in it are the phone's own.
- **Message box:** one line that grows with the text, between "+" and the send button. Files, agent, model and mode are behind "+". Enter is a new line; the button sends and puts the keyboard away. On the list the same box starts a session: it opens a sheet with the repositories, the agent and the text.
- **Session row:** as in the sidebar, 64px high, and a session that waits says what for in a third line, in `warning-text`.
- **Next actions:** chips above the message box while the agent rests: Review with the totals, the furthest Git step, and "⋯" for the others. They make way while a message is written.
- **Approval:** Deny and Allow side by side, 48px high, without their keys. Options with a longer name get a row of their own above.
- **Size:** controls are at least 44px in both directions, 36px for the small ones inside the conversation. Text in fields is 16px, or Safari zooms in. Nothing depends on hovering, and there are no tooltips.
- **Type:** `title` and `prose` are 16px, `body` and `label` 15px, `caption` and `code-small` 13px; weights and the other sizes stay.
- Toasts come from the top, as on the desktop.
- **System bars:** every screen and sheet keeps its controls clear of the phone's own bar at the bottom (`--safe-bottom`) and of the notch. Their background runs under it.
- **Changes:** long lines wrap, and one narrow column has the numbers: the new ones, and the old ones of removed lines. The file's name stays in view while its lines scroll by. A tap on a line comments on it in a sheet.
- **Files:** the list, then the file over the whole screen, with Save in the bar. Lines wrap, and the keyboard waits for a tap.
- **Terminal:** a row of the keys that a phone's keyboard lacks: Esc, Tab, Ctrl (for the next key), the arrows, | and ~. Tapping them keeps the keyboard.
- **Preview:** the app gets the screen; the bar holds its address, and "⋯" the rest.
- **Settings and Automations:** a list, then one screen each. The page's title and its button sit in the bar; on the tabs, the button for a new one is a plain plus. Tables become rows with one thing under another, and the page about keyboard shortcuts is left out. A tap anywhere on a checkbox's line counts.

## Elevation & Depth

- Panels, cards and rows are flat. Their edge is an inset 1px `line`, or `machine-line` on machine panels. The composer and approvals are boxes (see Boxes).
- Only things that float get a real shadow: menus, dialogs, toasts and the Git actions over the chat, with one soft neutral shadow and a hairline (`--shadow-float`).
- Nothing is translucent but the scrim behind a dialog.

## Shapes

- Buttons, form fields, option pickers, session rows and icon buttons are controls (`control`). So is the send button. Badges, meters and switches are pills.
- Tool output, plans and settings groups are tiles. What the user wrote is a card. The composer, approvals, the details, menus and dialogs have the `box` radius; small floating things keep the shape of a control or a pill. Code inside a tile uses `code`.
- A nested shape never has a larger radius than its container.

## Components

- **Buttons:** one primary per view or decision. Everything else is secondary: `raised` with a 1px `edge` and `ink` text, so it never reads as disabled. Pickers outside a box look the same; inside a box with its own edge, such as the composer, they are only text and a chevron, with a `fill` on hover. Inputs, selects and pickers that stand in a form are filled with `input`, without an edge. What deletes is red text where it is offered ("Delete…"), and the solid danger button only confirms it. Pressing scales to 0.97.
- **Focus:** a thin 1px `ink-soft` outline with a 1px offset on every control, `machine-ink` on machine panels. On the composer the line runs along the box's own edge. Never remove it without a replacement.
- **Session row:** two lines. First the repositories without their owner ("app, web"), after a neutral icon for where the session works (a laptop for this computer, a cloud for a server), or "No repository"; never the environment. On the right, the age and a mark for the status: an 8px `waiting` dot while it waits on the user, a pulsing `live` dot while it works, a red circle with an exclamation mark after it failed, a check mark once it finished since the user last looked. The marks have no text beside them, because the group heading carries the status in words. Then the name, with the pull request's icon on the right. The branch, the agent and the current step stay out of the row. A pull request's icon is a pull-request icon in `success-text` while it is open, a merge icon in `merged-text` once it is merged, and the pull-request icon in `ink-soft` while it is a draft or if it was closed unmerged; the tooltip says the state in words. The tooltip has the full name, the request or the current step, and all repositories by their full names. Groups have a small heading and a count. A session that just waits for the next message, paused or not, shows no status.
- **Tool card:** a quiet line with an icon for the kind of step (read, search, command, edit, fetch), its target, and the counts in mono and the status in words on the right. The icon is red after a failure and pulses while the step runs. Opening it shows the output in a machine tile. Edits and failures start open, except commands: those stay one line until the user opens them, and then show the whole command and its output in a tile of one fixed height that scrolls. Show commands and edits as such, never as raw JSON. Never truncate output without a way to see the rest. Steps in a row that only read, search, fetch or run something share one line from the second on: it names the one that runs now, and counts them once they are done. Thoughts between and after them are in it too. So the thread keeps its height while the agent works. Edits and failures never fold.
- **Thoughts:** a closed line, "Thought", from the first word on. Opened, it stays open.
- **While the agent works,** "Thinking…" or "Working…" stands at the end of the thread for the whole turn, except while an approval waits. Nothing in the thread comes and goes in between, so it never jumps.
- **Diff:** tint the whole line and keep the `+` and `-` signs. In the thread, show three unchanged lines around a change and fold the rest into a line that says how many. Long lines wrap. In Changes, "24 files" lists all of them and jumps to one; above 10 files, every file starts closed.
- **Approval:** show the exact command or file in mono, once. Put it directly above the composer with Deny as secondary and Allow as primary. Use our short names for the options and write out what "Always allow" covers; keep the agent's names where ours would hide a difference. Ctrl or ⌘ with Enter allows and with Backspace denies, unless a message is being written. A long command or plan fades out at the bottom and says how many lines there are. Steps the user denied are one closed neutral line, not a failure.
- **File editor:** the list of files sits on `ground`, the file itself on `machine`. Syntax colours are the hues of the terminal (`code-*`). Say "Unsaved" in words. When the file changed underneath, keep both versions until the user chooses.
- **Markdown preview:** a Markdown file opens as a document on `canvas`, one readable column, with `display`, `heading` and `lead` for its first three levels of headings. One button switches between "Edit" and "Preview"; the preview shows edits that are not saved yet.
- **Preview:** the address row (back, reload, address, open in a tab) is Cot's; everything under its `line` is the app's, on white unless the app says otherwise, in both themes.
- **Git actions:** one button floating over the end of the chat, just above the composer, only while the agent rests and there is something to commit, push or open a pull request for. A merged pull request at the branch's commit leaves nothing to open. It names the furthest step, such as "Commit & create PR"; the arrow has the smaller ones. A click sends the agent a one-line request; there are no forms. While the details are not shown, open pull requests are linked next to it. The diff view is for reading and commenting.
- **Toast:** top right under the header, away from the message box, with a button to dismiss it. Errors have the danger colour.
- **Tooltip:** a small floating label under the control, or above it where there is no room, with the control's keys after it in `ink-soft`, like "Open Files ⇧⌘E". It shows after the pointer rests for half a second, at once while another one is shown, and on keyboard focus. Give one to every icon-only button and every control with a key, through `tip()` in `apps/web/src/lib/keys.ts`; it also sets `aria-keyshortcuts`. Don't use the browser's `title` for these.
- **Keyboard:** every action can be reached from the keyboard, at least through the command palette (⌘K or Ctrl+K), which offers what the page can do now. Frequent actions get a key of their own in `apps/web/src/lib/keys.ts`, which also feeds the list under **?**. Single keys (`n`, `j`, `k`, `c`) wait while the user types; keys meant to work while typing use ⌘ or Ctrl. The terminal and the file editor keep their keys, apart from the ones that switch panels: ⌘⇧G, ⌘⇧E, ⌘⇧F (Ctrl+Shift elsewhere, which terminals leave to the window) and Ctrl+`. Avoid keys the browser keeps (⌘N, ⌘T, ⌘W, ⌘,). Show a key in the tooltip of its control and in the palette (`Kbd` keycaps); never on the control itself, except in approvals.
- **Dialog:** it takes the keyboard and gives it back. Focus starts on the first field, or on Cancel when the action is destructive. Never use the browser's own `confirm`. Once something was typed, a click beside it does nothing, and Escape and Close ask before they discard it. Longer forms on a page of their own keep what was typed while the user looks elsewhere, and say "Not saved yet".
- **Composer:** one line: "+" for files, the text, and the send button. Once the text needs a second line, or something is attached, the text gets the whole width above the two buttons, until the box is empty again. The send button is `action`, and a quiet `fill` while there is nothing to send. While the agent works, a plain stop square stands in its place, until something is typed. Under the box, as quiet pickers of text and a chevron: the mode on the left; on the right plan and context usage (once the agent reports a figure, and only while neither the details nor a side panel is shown; in a project, while its overview is not beside the chat), the agent, and the model with its options. The row never wraps: with less room the meters lose their words, then the agent its name. A new session has the environment and the repositories in a row above the box. Messages that wait for the agent are listed directly above it.
- **Switch:** 36 by 20px with a white knob, `switch` when on and `switch-off` when off (`switchCls`). Use it for a setting that is on or off; picking from a list is a checkbox.
- **Progress:** setup steps show while they happen and leave no trace in the thread. Only problems stay.
- **Menus:** rare or destructive actions live behind a "⋯" or the user's name, not in the header. Rows of a list have one "⋯" on the right (`RowMenu`) for what can be done with them, never a row of text buttons.
- **Lists in settings:** the name of the list above its card (`SectionTitle`), with what it holds in small type under it. A page with one list has its primary button beside the page's title; a page with several has a secondary one beside each list's name. The button and its dialog use the same words: "Add skill".
- **Text links** are 24px high on the desktop and 44px on the phone (`textLinkCls`). A page below another one has the other's name as a link above its title (`upLinkCls`).
- **Words for status:** "Needs approval", "Working", "Setting up", "Failed", "Denied", "Paused", the same in the list, the thread, the alerts and the runs.
- **Meters:** grey, `waiting` from 80%, red from 95%, for the plan and the context alike.
- **Times of day** follow the browser's language, with or without AM and PM (`clock` in `lib/schedule.ts`).
- **Narrow pages:** tables become rows with one thing under another when the page is under 768px, also on the desktop. Nothing that holds a menu clips it.
- **No connection:** after 3 seconds a pill at the top says so, on every page. What is running is then not known, so nothing pulses.
- **Credentials:** the connected ones in one list, broken first, each on one line: provider mark, name, status, then the account and when it last worked. A working one has only the "⋯" (Reconnect, Check again, Disconnect); a broken one also shows Reconnect as the primary button. The rest are chips under "Add". The provider's instructions are in the Connect dialog, not on the page.
- **Provider marks:** monochrome in `ink` on a `fill` tile, from Simple Icons (CC0) and bundled in `BrandIcon.tsx`. Never brand colours. A provider without a mark gets its initials.
- **Added lines:** while something is selected in a file or the terminal, "Add to message" floats under the end of the selection, or above its last line where there is no room. What was added is a `fill` chip in the message box ("queue.ts:17-21") with a button to remove it, and is sent below the text.
- **Attached files:** images are 56px thumbnails in the message box; other files are `fill` chips with a file icon, the name and the size. The sent message shows the same chips, without the button to remove them.
- **Reply to selected text:** while text of the conversation is selected, a floating field, "Reply to this…", stands above it, or below where there is no room. It doesn't take the focus, so the text can be copied, but typing goes to it; then the passage stays marked with the `reply` highlight. On a phone a "Reply" button under the text opens a sheet. Each reply is a two-line `fill` card in the message box: the reply, then the quoted text in `ink-soft`. In the sent message the quotes have a `field` line at their left.
- **Review comment:** a `raised` note inside the diff, under its line. All comments are sent together.
- **Empty and error states:** say what happened and what to do next, with one action. Something that did not load says what ("The skills could not be loaded.") and offers Try again (`LoadError`). A turn or a start that failed says why in one plain line, with the raw text behind "Details".
- **First run:** until an agent is connected, the place to start a session lists the agents as buttons that open their Connect dialog, then GitHub.

## Motion

- Colour and opacity change in 150ms with `ease`. Movement uses `cubic-bezier(0.32, 0.72, 0, 1)`: 140ms for presses, 240–320ms for panels and pills that slide.
- A live dot pulses between 60% and 100% opacity every 1200ms, and stands still while Cot is not reachable. Only something that is running right now may loop.
- Do not animate streamed text, terminal output or layout while the user reads.
- With `prefers-reduced-motion`, drop transitions and loops and show the final state.

## Do's and Don'ts

- Do keep one accent of attention per screen: what waits on the user.
- Do reuse the named roles above. If a value is missing, add it here first.
- Don't use pure black, or pure white for body text.
- Don't explain in a hint what a clearer label would say.
- Don't use heavy shadows. Don't use gradients.
- Don't use saturated fills outside status.
- Don't draw fake window chrome, such as traffic-light buttons, in the web UI.
