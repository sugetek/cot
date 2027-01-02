# Cot — Feature Overview

Cot lets you run AI coding agents in isolated Linux sandboxes on your own hardware and work with them from a browser, desktop app, phone, or CLI. This document summarizes what Cot provides today.

## Sessions & Automatic Sandbox Lifecycle

Users work with **sessions**, not containers. Cot manages the sandbox behind each session automatically:

- **One isolated sandbox per session:** Starting a session clones an isolated Incus container (with nested Docker and Docker Compose) from a cached copy-on-write snapshot. Parallel sessions never collide on files, ports, databases, or background services.
- **Multi-repository workspaces:** Pick one or more repositories when starting a session—recently used ones, your GitHub account, or any HTTPS URL—each with a base branch. The menu shows the list of the last time at once, and refreshes it. Cot clones missing repositories and puts each on a fresh `cot/...` branch.
- **Auto-pause and resume:** Idle sessions pause automatically (default 30 minutes via `--idle-timeout`), freeing CPU and RAM while keeping disk state. Sending a message, opening the terminal, or opening a file resumes the sandbox and reloads the conversation where the agent supports ACP `session/load`.
- **Per-user running caps:** Each user has a limit on concurrently running sandboxes (default 10). When at the cap, Cot pauses the longest-inactive session automatically to make room.
- **Unsaved work protection:** Deleting a session checks for uncommitted files, unpushed commits, and stashes across its repositories (also recorded at pause) and asks for confirmation before discarding work.
- **Storage that cleans up after itself:** **Settings → Storage** shows how full each machine is and what takes the space: environment builds, your sessions, and the total of everyone else's. From 80% full, Cot removes what nobody has used for a week, oldest first, until the machine is below 75%: first environment builds, which the next session builds again, then the files of finished sessions. Such a session keeps its conversation, and your next message clones its repositories into a new sandbox, on the branches they were on. What Git ignores, such as `.env` files and local databases, is lost. **Free up** does the same for one of your sessions at once.
  - Cot only removes files by itself if the session is paused, has a repository, and all its Git work is pushed. It keeps sessions that follow a pull request, have messages waiting, or could not be checked.
  - Admins get a notification at 75% full, and another when no new sessions can start (85%, see `--min-free`). Cot then also holds back scheduled and GitHub runs of automations, for up to an hour.

## Local Folders

Cot also works in folders of your own computer, as you, without sandboxes. The Mac app starts Cot by itself and stops it when you quit. Pick **This Mac** and a folder on the New session page, or use **Open Folder…** (`⌘O`). Without the app, run `cotd --local` in a terminal and open the address it prints, which works once.

- **Your folder as it is:** the agent works on the branch that is checked out. Cot switches no branches, except when you [move a cloud session here](#move-a-cloud-session-to-your-computer), and never deletes the folder; deleting a session removes only its conversation.
- **Or a worktree:** with **Worktree** on, a new session works in a Git worktree of its own, on a new branch from the last commit, in `~/.cot/worktrees`. Pick another branch in the folder menu to start from that one; this turns **Worktree** on, because Cot never switches the branch of your folder. Deleting the session leaves it there, for `git worktree remove`.
- **Your own logins:** Claude Code and Codex use the accounts they are signed in to on the computer. They and their ACP adapters must be installed; the session says what to run if not.
- **No isolation:** the agent can read your files and use your network, as if you had started it in a terminal. It asks for approval as its permission mode says.
- **Not available here:** a decision model for Auto, environments, previews (open your dev server in the browser), network secrets, skills managed in Cot, and pull request status.

### Local and cloud sessions in one window

Connect your Cot server once in **Settings → Cloud**. The Mac app does that by itself for the server it showed in an earlier version. Its sessions then show in the same list as those of your computer, the latest first: a laptop marks a session on this computer, a cloud one on the server. You read, message, stop and delete both kinds the same way, with changes, files and a terminal, and get notifications for both.

- **New session:** the first menu has **This Mac** and the environments of your server. Then pick a folder, or repositories.
- **Settings:** with a server connected, they are the server's, as on its own page: credentials, environments, and for admins the team. **General** also has the version of the app. To disconnect or change the server, search for **Settings: Cloud**.
- **On the server's own pages:** previews and automations of the server open in your browser.
- **When the server cannot be reached,** the sidebar says so, and your local sessions work as before.

### Continue in the cloud

A local session can go on at your server, in a sandbox, while your computer is off. It stays one row in the list and the same chat, also when it comes back.

- **Continue in the cloud…** sends the conversation, your unpushed commits and your uncommitted and new files. The dialog lists them first. Ignored files, such as `.env`, stay on your computer and are named. Nothing is pushed to GitHub, your folder stays as it is, and the session works on a new `cot/…` branch.
- **One copy at a time:** the copy that was left behind can only be read. If the server is gone, **Use this copy again** goes on with the local one, without what happened in the cloud. To go on here with that, [move the session to your computer](#move-a-cloud-session-to-your-computer).
- **Limits:** the folder must be in one Git repository whose `origin` is on GitHub or another https host, and the server needs access to it. At most 40 MB of work can move.

### Move a cloud session to your computer

A session on the server can go on in the checkouts that you already have, wherever it started. Choose **Move to this computer…** in its menu or details.

- **Every repository of the session must be checked out here.** Cot recognizes a checkout by its `origin`, and looks in the folders of earlier local sessions and beside them. You can also name a folder. It does not clone for you.
- **Local changes stop the move.** If any of the checkouts has uncommitted or new files, the dialog names them, and nothing moves until you commit or stash them. An unfinished merge or rebase, or another agent that works there, stops it too. If the session was sent from here with uncommitted files and the folder has not changed since, those files do not count: they are part of its work.
- **What happens:** each checkout switches to the session's branch, with its commits, and what was not committed is uncommitted here too. The branch you were on stays as it is, and the chat names it. Either all checkouts switch or none.
- **What stays:** ignored files such as `.env`, and repositories without a remote. The dialog lists them. The copy on the server is closed.
- **Permission mode:** a session that started on the server starts in Ask, not in the mode it had in its sandbox. One that was sent from here keeps its own, and its place in the list.
- **Agents:** only Claude Code and Codex work on your computer; switch a session of another agent first. A session in several repositories cannot go back to the cloud yet.

## Multi-Agent Thread UI (ACP)

Cot drives coding agents through the **Agent Client Protocol (ACP)** in one unified conversation interface:

- **Supported agents:**
  - **Claude Code** (`claude-agent-acp`)
  - **Codex** (`codex-acp`)
  - **Grok Build**, formerly Cursor (`cursor-agent acp`; its id in `cot` is still `cursor`)
  - **OpenCode** (`opencode acp`)
  - **Antigravity** (`agy acp`)
  - **Echo** — built-in test agent requiring no AI account
- **Structured event stream:** Streams assistant messages, reasoning/thought blocks, plans, tool calls and outputs, unified file diffs, and interactive permission approvals (`Allow` / `Deny`). History is persisted on `cotd`, so reloading a tab, switching devices, or restarting `cotd` never loses output.
- **Session names:** A new session is named after the start of its first message. If the agent then sends a title of its own (Claude Code does, a few seconds after the first message), that replaces it once. Names you give, and automations' names, are never replaced.
- **Model and effort controls:** Choose or change the agent's model and effort level at session start or at any time (including while paused). Choices persist across restarts. Before your first session with an agent the new session page cannot list its models; it says they load once the session starts. Until you have connected an agent, that page offers to connect one.
- **Permission modes:** Every agent has the same modes, and a session keeps its mode when it switches agent, falls back to another one, or is forked. Change it at any time, also while the agent waits for an answer.
  - A new session starts in the mode you used last, kept apart for this computer and the cloud. The first one starts in Ask.
  - **Ask:** you answer what the agent asks before edits and commands.
  - **Auto:** safe steps go ahead, and you are asked about the rest, with the reason. Claude Code and Codex check their own steps in an auto mode of their own, and what they still ask goes to you. For Grok Build, Antigravity and OpenCode, which have none that works reliably, and for Claude models without one, a decision model checks each request: whether it could destroy something, leak data, change what other people use, or weaken security, and whether it fits what you asked for. It never denies anything. When it is unsure, fails or takes too long, you are asked.
  - **YOLO:** everything is allowed.
  - **Plan**, for agents that can plan first: nothing changes until you approve the plan.
  - Plans, questions with several answers, and changes to environments, projects or automations always go to you.
  - **Grok Build, Antigravity and OpenCode have no Auto until an admin chooses a decision model**, under Settings → Server. It is one choice for everyone on the server. For now that is Gemini Decision 2, with the Gemini API key of the admin who turned it on, which pays for everyone's checks and which others cannot see. It ends if that key is removed or that user is no longer an admin. Google then gets the last messages of a session in Auto and the commands and changes that its agent asks about, with the secrets that Cot knows removed. Without one, their sessions and automations set to Auto ask you instead.
- **Switch agents mid-session:** Pick another agent you are signed in to beside the composer, between turns. It starts in the same sandbox, so the files and branch are as the last agent left them, installing itself there first if needed. With the next message it gets a summary of the conversation so far: the messages, the steps by name, and the latest plan. Switching back to an earlier agent resumes its own conversation where it can, with a summary of only what it missed.
- **Fork a session:** Pick **Fork…** in the session menu to try something else in a copy, while the agent is not working. The fork is a new session on the same machine with all files as they are now, also uncommitted ones, and each repository on a new `cot/...` branch. It shows the conversation so far, and its agent, the same one or another, gets a summary of it with the first message. The first session does not change. Programs that run there, such as a dev server, do not run in the fork. The two link to each other, and deleting one leaves the other. A fork counts toward your running sessions. Sessions in a folder of your computer cannot be forked.
- **Continue when a limit runs out:** Under "When a limit runs out" on the Credentials page, list agents to continue with, in order, each on its default model or one you choose. When the session's agent reports its plan limit used up, Cot switches the session to the first listed agent that is signed in and not out itself, and sends it the failed message again. A session or automation that would start on a used-up agent starts on the fallback instead. The session stays on the new agent; if no agent is left, the thread shows the agent's own limit error.
- **Message queue:** Keep typing while the agent is busy; the stop button turns into the send button. Claude Code, Codex and OpenCode read a queued message at their next step, in the turn that is running. Other agents get queued messages one by one as turns finish. A message also waits while an approval is open, and a slash command and everything after it wait for the turn to end. Queued messages can be edited or removed until the agent has them. **Stop and send** interrupts the active turn, such as a long command, and sends a message immediately; stopping a turn holds the rest of the queue back.
- **Rich input & telemetry:**
  - Attach images, text files (code, Markdown, CSV, logs) and documents (PDF, Word, Excel, PowerPoint, OpenDocument, EPUB) by pasting, dragging, or picking them: up to 8 in a message, 10 MB each and 20 MB together. The agent sees images directly. Other files are saved on the session's machine outside the repositories, and the agent gets their paths. They go along when a session is forked, moved, or handed to another agent.
  - Mention workspace files with `@` and invoke agent commands with `/`.
  - View context window usage and compact conversations.
  - See images the agent shows: when a reply points to an image file in the sandbox with Markdown (`![a screenshot](/tmp/shot.png)`), the thread shows it. PNG, JPEG, GIF and WebP up to 10 MB are shown; the file is read each time, so a deleted file shows a note instead, and viewing a paused session resumes it. Cot gives every agent a built-in `cot-show-images` skill that explains this.
  - Track live account plan limits (such as Claude's 5-hour/weekly limits, Codex rate limits and Antigravity's limits for each group of models) in the session: in the details, or beside the composer while those are hidden and no side panel is open. Once a limit's reset time passes, usage is hidden until the agent reports it again; a limit that is still used up, such as a full weekly limit after the 5-hour one resets, stays visible. Antigravity reports its limits from version 1.5.31, when a session starts and after a turn, at most once a minute unless the turn failed. Sessions with an older version show none.
- **Reply to selected text:** Select text in the conversation and write in the field that opens beside it, or just start typing. Enter adds the reply to the message box, where you can collect several, also next to lines from files and the terminal, and send them all as one message. Each reply goes out with the text it quotes. On a phone, select text and tap **Reply**.
- **Attention & notifications:** Sessions that finish, fail or wait for approval while you are elsewhere show it in the list and in the tab count, with optional browser or native desktop notifications. Over HTTPS, a browser also gets them while Cot is closed, such as on a phone in your pocket: one per session, where a newer one replaces the last. Under **Settings → General → Notifications**, choose all of them or only approvals, for each browser. They travel through the push service of the browser's maker (Google, Apple, Mozilla or Microsoft), encrypted so that only your browser can read them. They end in a browser where Cot was not opened for 30 days.

## Built-in Workbench

Every session includes side panels alongside the chat thread. On narrower windows a panel always opens in full view.

- **Full view (`⌘⇧F`):** Any side panel can take the space of the chat and the header too, with the button at the top right of the panel. The chat then floats over it, centered at the bottom: one line to write in, below the panel so that it covers nothing, which opens to the whole conversation when you click into it, and closes when you click elsewhere or press Escape. Approvals always show above the line. The shell, unsaved edits and a half-written message stay when switching. It ends when the panel is closed.
- **Add to message:** Select lines in a file or text in the terminal and press the button that appears: the text goes along with your next message, with the file's path and line numbers.
- **Failed sessions:** A session whose setup or last turn failed is marked in the list, and the thread says why in plain words, with **Try again**. If its repositories could not be cloned, it can start again with others.
- **Details:** On wide windows, a card beside the chat shows the environment, repositories and branch, plan and context usage, and the size of the changes or each pull request with its checks. Click a pull request to open it on GitHub, or its diff size to open Changes. Hide it with its button in the header; it gives way to an open side panel.
- **Changes (`⌘⇧G`):** Inspect diffs per repository relative to the base branch (including uncommitted and untracked files), jump to a file from the list of them, leave line comments and send them to the agent, and ask the agent to commit, push, and open a pull request. Cot instructs the agent never to commit directly to the base branch or force-push, and displays GitHub PR and check status. While a session is open, Cot checks its pull requests again every minute, so one merged or closed on GitHub shows without another turn. With the organization GitHub App and its webhook, it shows within seconds, also for sessions that nobody has open.
- **Follow a pull request:** Turn on **Follow** in the "⋯" menu of the pull request, in Changes or in the details, or ask the agent: "follow this PR and fix what fails". Agents have the tool `follow_pull_request` from Cot's own MCP server, which turns following on or off for the session's own pull requests only. While it is on, Cot asks GitHub about the pull request every 2 minutes, and within seconds of each change that the organization GitHub App reports, also when the session is paused or nobody has it open. When all checks of the newest commit have finished and some failed, the session gets one message that names them and links to them, never their output. The message joins the queue and resumes a paused session. Following ends, with a note in the thread, when the pull request is merged or closed, when 5 attempts in a row did not get the checks to pass, or when Cot repeatedly cannot read the checks or reach the session. It uses your GitHub token and your agent's plan. It does not react to reviews or merge conflicts.
- **Files (`⌘⇧E`):** Browse non-ignored repository files and edit text files up to 1 MB in a CodeMirror editor. Saves check content hashes so you never accidentally overwrite a file the agent modified since you opened it. Markdown files open as a preview, with their images and with links that lead to the other files; **Edit** switches to the text. PNG, JPEG, GIF and WebP images up to 10 MB are shown.
  - A link to a file in a message or plan opens that file here, at the line it names, such as `src/queue.ts:42`. Links to web sites open in a new tab.
- **Terminal (``Ctrl+` ``):** Open a full interactive shell (`xterm.js` with resize) inside the session's repository. The shell stays alive when you navigate away and closes only when the session pauses or `cotd` restarts.
- **Preview:** Use a web app that runs in the session, such as a dev server on `localhost:3000`, right beside the chat. Pick one of the open ports or type an address. Hot reload, WebSockets and calls that the page makes to other `localhost` ports of the session (`fetch("http://localhost:8000/…")`) work without changes, and each session keeps its own cookies, so two sessions can be signed in to the same app side by side. It shows only apps of the session, not other sites, and works on the box and in the tailnet, not at a public address (`--public-url`). See [what previews cannot do](architecture.md#previews).
- **Plan:** When the agent asks to approve a plan, it opens beside the chat on wide screens, where it is easier to read than in the approval card. It stays there for the rest of the session and can be copied.

## Scripted Environments

Environments define the baseline software every session starts with—toolchains, databases, Docker images, and network rules—without manual container snowflakes:

- **Setup script:** Runs as root on a Debian base image (`debian/13` by default) the first time a session needs the environment on a machine. Cot caches the result as a copy-on-write snapshot keyed by the script's hash, so subsequent sessions clone in seconds. Changing the setup script triggers a fresh build on the next session.
- **On-demand agent installs:** Coding agent CLIs are installed into an environment build the first time a session requests that agent, and refreshed automatically when an install is more than 7 days old.
- **Credential-free builds:** Setup scripts receive no secrets, and every build snapshot is scanned on the host for stray credentials (agent logins, SSH keys, Git/Docker/cloud tokens, shell history). Builds that leave credentials behind are refused and deleted.
- **Startup script:** Runs inside the session's repository once in every new session, and not when a paused one resumes, so what it left running, such as a dev server, does not come back after a pause. It also runs in a fork and in a session that opens again after its files were removed (`$COT_FIRST_START` is `0` in these two, else `1`). It has access to the session's secrets. Failures show the tail of the output in the thread and save full logs to `/tmp/cot-startup.log`.
- **Governance:** Every server includes a `default` environment. Any user can create environments; only an environment's **maintainers** and **admins** can edit its scripts, network access, secrets, or maintainers, or delete it.
- **Changes proposed by agents:** An agent can read its session's environment and propose a new setup script, startup script or network allowlist through Cot's own MCP server (`get_environment`, `propose_environment_change`). The change shows as an approval card with a diff against the environment as it is now. Nothing changes until you pick **Apply**, and only if you may edit the environment; the agent hears what happened. A new setup script is built when the next session starts.

## Credentials, Secrets & Security

Cot shares environments across a team while strictly isolating each user's credentials and running sandboxes:

- **Per-user credential vault:** Each user connects their own accounts in **Settings → Credentials** (or `cot auth`):
  - **Interactive Sign in** for Claude Code, Codex (ChatGPT), and Antigravity (Google), running the CLI's own login inside a short-lived temporary sandbox.
  - **API keys & tokens** for Claude, Grok Build (made at cursor.com/dashboard), OpenCode, OpenAI, Gemini, and GitHub. GitHub, OpenAI, and Gemini keys are verified against the provider on save. OpenCode works with its free models without a key; for another provider, connect OpenAI or Gemini, or save a key such as `ANTHROPIC_API_KEY` as a secret.
  - **Organization GitHub App (optional, admin-configured):** One-click GitHub App setup in **Settings → GitHub App** grants all active users access to the organization's repositories with automatically refreshed installation tokens injected via the egress proxy, bot commit identity, and shared `/hooks/github-app` webhook delivery for GitHub automations. Individual users can still add an optional personal GitHub token to override it.
- **Host-side token injection:** For supported tokens (Claude Code, OpenCode, OpenAI, Gemini, GitHub), sessions never see the real token—they receive a placeholder that Cot's host egress proxy swaps for the real credential only on outbound HTTPS requests to that provider's hosts. Changing or removing a token restarts the agents of your idle sessions, so their next message uses the new one; a session that is working picks it up when it next starts.
- **Layered Secrets:** Manage encrypted environment variables across three scopes—**personal**, **environment** (maintainer-managed), and **global** (admin-managed)—with precedence `personal > environment > global`. Values are encrypted at rest with `/etc/cot/secrets.key` and never shown again. Any secret can be configured as a **stand-in (network secret)** bound to specific hosts so the real value stays in the egress proxy. In an environment with a network allowlist, list those hosts there too.
- **Sandbox isolation & egress allowlists:**
  - Every sandbox runs in its own isolated Linux uid/gid range (`security.idmap.isolated`), on a dedicated bridge with NIC port isolation, Incus network ACLs, and an `nftables` guard blocking sibling sandboxes, the host, and the tailnet. On a host that also runs Docker, Cot lets sandboxes past Docker's forward policy to the internet only, not to the LAN or Docker's networks.
  - Maintainers can set an environment's network policy to an **allowlist** of hostnames (agent and GitHub hosts remain allowed). Restricted sandboxes have no network interface and route solely through the per-sandbox proxy, so tools that ignore `https_proxy`, and Docker containers, cannot connect. `*.example.com` covers every host under example.com, not example.com itself; blocked hosts surface as notices in the session.
- **Role-based access & audit log:** Two roles (`admin`, `member`) plus per-environment maintainers, enforced by one centralized policy (`authz.Can`). Sandboxes, sessions, and credentials are strictly owner-only—even admins receive `404` on another user's session. Security-relevant actions write to an append-only audit log. Offboarding a user revokes access, removes their sandboxes, and wipes their vault.

## Projects

A project is one conversation that plans a larger piece of work and runs several sessions for it, its **threads**. Each thread has a sandbox, branches and an agent of its own.

- **Make one:** **New project** beside Projects in the sidebar asks for a name, and if you like a goal, instructions, an environment, repositories, and the agents of the conversation and of its threads. Or choose **Add to project…** in the menu of a session.
- **Talk to the project:** say what you want. Its agent splits the work, starts threads, reads what they did, answers them, and tells you. When a thread finishes, fails or has news of its pull request, the conversation hears of it by itself.
- **The overview** beside it lists what was suggested, what needs you, what is ready for review, what works, and what is done. Click a thread to read and answer it beside the project, where you can also change its mode, agent and model. Drag the line to resize it. You can also open it as a full session, with its changes, files and terminal. Threads stay out of your session list.
- **Ask before starting threads** (in the project's settings) makes the agent only suggest them; each starts when you press **Start**. Threads count towards your limit of running sessions: one that finds no room waits, and the overview says why. There is no limit on how many a project has.
- **Goal, instructions and memory** go to each new thread. The agents add to the project's memory, with **Undo** in the thread, as with [yours](#memory). The project's agent can propose other instructions or repositories, and only you apply them.
- **Files:** add files that all threads get, or let a thread share its results there. At most 10 MB each.
- **Automations:** agents in a project can read your automations and their results, and propose a new one. It is a normal automation: you add it, and it shows on the Automations page.
- **Share it:** add other users of this Cot by user name in the project's settings. They see the whole project, talk to it and its threads, approve what agents ask for, read changes and files, and edit its memory and files. Everything runs as the owner: **your plan, GitHub access and secrets, whoever writes**, so share only with people you trust with those. Only the owner gets terminals and previews, switches agents, and changes settings, the environment or sharing. Your own memory is left out of shared projects, and agents there see only the automations that were made in the project.
- **Pause** stops new threads and reports; **Archive** also takes the project out of the sidebar. Deleting a project removes its memory and files, and its threads become normal sessions.
- **Not for local folders:** projects are on a Cot server. The Mac app shows those of the server it is connected to.

## Memory

Cot keeps a memory that outlives a session, so that you do not have to say the same thing twice. It works with every agent.

- **What it is:** one text of up to 12,000 characters about you and your projects. Edit it freely in **Settings → Memory**. What holds everywhere goes first; facts about a project go under a heading such as `## owner/name`.
- **How agents get it:** all of it goes to the agent with the first message of a new session. The thread shows your message as you wrote it.
- **Telling an agent to remember:** agents have the tools `read_memory` and `edit_memory` from Cot's own MCP server, and may ask before they use them, as their permission mode says. They add what you state as a lasting preference or decision.
- **Learning by itself:** when a session has been quiet for 10 minutes, its agent reads what you two said since the last time, in a hidden conversation in the same sandbox, and proposes at most 5 edits. It uses the small model and low effort where the agent offers them, on your plan, and waits while 80% or more of a limit of that plan is used. Tool output is never read. An edit is only made if the words it rests on are really in one of your messages. Turn learning off for one session in its menu, or for all in **Settings → Memory**; what was said while it was off is never learned from. Sessions in local folders are left out.
- **Staying in control:** the thread shows each change that an agent or the learning makes, with **Undo**. Cot keeps what it learned and you undid for 90 days, only so that it does not learn it again; your agent sees it when Cot learns.
- **Automations have their own:** each has a second text, on its page. Its runs read both texts, and its own goes first only where the two conflict. They add to their own text, by themselves and with the tools, never to yours. There the agent's words count as well, as often nobody else says anything. **Learn from its runs** on the same page is on for schedules. It is off for GitHub and Slack, where what others write could end up in the text. The text is deleted with the automation.
- **Limits that protect you:** the memory is yours alone, and admins cannot read it in Cot. Cot refuses the value of one of your secrets, or what looks like a key. Runs of automations read your memory but cannot change it, because their input may come from others. An automation that answers in public can repeat what the memory says.
- **Not available for local folders yet:** there, Claude Code keeps its own memory as usual. In sandboxes, where that would be lost with the session, Cot turns it off while yours is on.

## Customization: Skills & MCP Servers

Customize agent behavior across sessions without rebuilding environments:

- **Skills:** Create personal skills or admin-managed global skills (personal overrides global on name collision) via form or `.zip` upload (`SKILL.md` plus supporting scripts, references, and templates up to 10 MB / 500 files). Cot syncs skills into the active agent's skills directory each time a session starts (`~/.claude/skills`, Codex's `skills`, or `~/.agents/skills`) and cleans up deleted ones. Cot adds its own `cot-show-images` and `cot-commit-pr` (how to commit, push and open a pull request) skills, unless you have one of the same name.
- **MCP Servers:** Configure personal or global **stdio** (command inside the sandbox) or **HTTP** (URL) MCP servers—with JSON paste from a server's README. Secrets are referenced as `${NAME}` in environment variables or headers and interpolated from each user's runtime environment when the agent starts, so shared servers automatically use each user's own tokens.

## Automations

Run unattended coding tasks as regular sessions owned by you:

- **Schedules:** Trigger sessions hourly, daily, on weekdays, weekly, or on any 5-field cron expression in your time zone (up to every 5 minutes), or trigger immediately with **Run now**. Missed runs while `cotd` is down are skipped rather than piled up, and a scheduled run skips if its previous run is still active or waiting for approval.
- **GitHub triggers:** Start runs on pull requests (`opened`, `labeled`), pull request reviews, issues (`opened`, `labeled`), issue/PR comments (with optional phrase matching such as `@cot`), pushes, or failed workflow runs—restricted to repository owners, members and collaborators (never bots) and verified via webhook signatures.
- **Slack triggers:** Start runs from `@app` mentions or slash commands (optionally filtered by channel and Slack user), verified via Slack's signing secret, with Cot replying in-thread with a link to the session. Mentioning the app again in the thread sends the message to the same session, under the same filters.
- **Full transparency & takeover:** Every automation run is a normal session using your credentials, so you can watch progress, approve permissions, or take over at any time. Runs stay out of your session list and its search: open them from the history on the automation's page, which also has **Run now**, a switch to pause it, and **Edit**. A run that failed says why there. The command palette finds automations by name and can run one. An automation whose agent is not connected is saved paused. Alerts still tell you when one finishes or needs you. If you delete an automation, the sessions of its runs move to the session list. Public webhook endpoints expose only `/hooks/`, with delivery deduplication and per-hook rate limits.

## Clients, Deployment & Multi-Machine Runners

- **Web UI & PWA:** Separate layouts for computers and phones, light/dark themes, keyboard shortcuts (`?` for help), and a command palette (`⌘K` / `Ctrl+K`) that also finds sessions by repository. Over HTTPS (such as Tailscale), installs to your phone's home screen as a PWA.
- **macOS Desktop App:** Lightweight Tauri v2 wrapper with native notifications, Dock unread count, overlay title bar, keyboard menu integration, and sessions in [local folders](#local-folders) and on your server in one window.
- **CLI (`cot`):** Scriptable admin and user commands over `cotd`'s Unix socket (`cot environment`, `cot sandbox`, `cot auth`, `cot runner`, `cot user`, `cot audit`, with `--json` output).
- **Flexible deployment:**
  - **Single Linux box:** Access locally on loopback, via `ssh -L`, or privately across devices with embedded Tailscale (`tsnet`).
  - **Cloud control plane (`--no-local-runner`):** Run `cotd` behind a TLS proxy with Google sign-in (`--public-listen`, `--public-url`) and sealed cloud vault storage, while all sandboxes execute on remote runners at home or in another network.
- **Remote Runners (`cot-runner`):** Attach additional Linux machines (e.g., GPU servers or larger dev hosts) using one-time admin join tokens and per-runner user allowlists. Runners connect outbound to `cotd` over a multiplexed WebSocket tunnel (no inbound ports required), update themselves to `cotd`'s release once idle, build environments on demand, and automatically place new sessions on runners with a warm build or the fewest active sandboxes.
