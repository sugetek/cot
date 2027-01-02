# Cot

Cot runs coding agents on your own Linux machine. Each session gets its own isolated sandbox (an Incus container), and people use it through a web UI.

## Direction

- **Single box first.** People use it on the box, or from another computer through Tailscale. More CLI commands and more offboarding are deferred. Do not build them unless asked.
- **Sessions, not sandboxes.** Users start, message and delete sessions. Cot manages the sandboxes, and the UI never mentions them.
- **Two layouts.** Phones have a layout of their own (`apps/web/src/phone`), which shares parts, data and addresses with the desktop one. A feature with a screen needs a design for each.
- **Backward compatibility is not a priority yet.** Prefer simple code to upgrade paths. Databases still upgrade through migrations.

Read before larger changes: [features](docs/features.md), [architecture](docs/architecture.md), and [DESIGN.md](DESIGN.md) for anything visual or any text in the app.

- **Local folders are the exception.** `cotd --local` works in folders of the user's own computer, without sandboxes. The desktop app starts it, as "This Mac", and its sessions can continue on a server and come back.

## How it fits together

`browser, desktop app or cot CLI → cotd (API, authorization, SQLite or Postgres) → runner (Incus) → cot-agent in the sandbox → the agent, over ACP`

- `internal/service` holds the use cases. Handlers in `internal/api` stay thin.
- `cotd` talks to Incus only through the `runner.Runner` interface. Tests use `internal/runner/fake`.
- The agent keeps events until `cotd` has stored them. Session history is an append-only event log.
- `internal/tailnet` joins the tailnet and says who each caller is. `internal/auth` turns that, or a Unix uid, into a user.
- `apps/desktop` (Tauri) shows the UI of the local `cotd` that it starts, which may call `notify`, move the window and pick a folder. Without one, it shows the UI of a server. Treat that page as a web site: it may notify and move the window, nothing else.
- `internal/driver/host` and `internal/service/local.go` are the local mode. A folder's path goes through `service.Folders`, never through `runner.Runner`, so that no remote runner gets one.
- `internal/service/handoff.go`, `cloud.go` and `arrive.go` move sessions between a local cotd and a server; `internal/carry` packs the Git work. The local side always calls the server, never the other way round.
- A local cotd's page also shows the server's sessions, with ids `cloud-…`. Its Settings are the server's; what only the computer has is reached from General. It reaches the server only through the list in `internal/api/cloud.go`. A new request of the UI for sessions or settings belongs in that list, and goes through `useShared`, or it fails there.
- `internal/proto` is the contract between `cotd` and `cot-agent`. Change both sides together.

## Commands

Go code needs Linux to run. On macOS, use the Lima VM:

```bash
scripts/dev-vm/dev-vm.sh up      # create or start the VM, build, run cotd on http://localhost:7780
scripts/dev-vm/dev-vm.sh sync    # rebuild and restart after a change
scripts/dev-vm/dev-vm.sh shell   # shell in the VM; use `sudo cot ...` there
scripts/dev-vm/dev-vm.sh logs
```

The VM mounts the checkout read-only, so run `gofmt -w` and `npm` on the host side.

```bash
make vet                                  # includes the dev build tag
make test && make test-dev
make test-postgres                        # needs COT_TEST_DATABASE_URL; after changes to internal/store
cd apps/web && npm run typecheck
make web                                  # builds the UI that is embedded in cotd
make web-dev                              # live reload against a running cotd
make desktop                              # the Mac app; run `cargo test` in apps/desktop/src-tauri
```

End-to-end tests need root, Incus and Chromium, and they stop a running `cotd`. They create host users `alice` and `bob`, so run them in the VM, not on someone's machine. Copy the checkout to a writable directory there first, and run `dev-vm.sh sync` afterwards to restore the normal daemon:

```bash
sudo make e2e-isolation   # environments, isolation, credentials, offboarding
sudo make e2e-sessions    # sessions through a real browser
sudo make e2e             # both
```

## Before you finish

- Go: `gofmt`, `make vet`, `make test`. Add a test for changed behaviour.
- UI: typecheck, then look at the page in a browser, including the empty, busy and error states, in every theme the UI supports.
- UI text: check every text you added or changed against the limits in [Words](DESIGN.md#words).
- Run the matching end-to-end suite after changes to sessions, sandboxes, the agent, isolation or the pages it clicks through. The browser flows in `e2e/browser/flows` find controls by their visible text, so update them when labels change.
- Update the README and docs if commands or behaviour changed.
- Say plainly what you did not test.

## Rules that protect users

- Every use case goes through `authz.Can`. Add new actions to the matrix test in `internal/authz`. Changes that matter for security also write an audit event.
- Sessions, sandboxes and credentials belong to one user. Admins get no exception; others receive 404, not 403. One exception: members of a shared project work in its sessions, as the owner, through `inSession` in `internal/service`. Use that only for what every member may do; terminals, previews, settings and everything that reaches beyond the project stay with the owner.
- Never log credentials, put them in instance configuration or a command line, or bake them into an environment or snapshot.
- Sandboxes must not reach the host, each other or the tailnet. Do not loosen the ACL, the nftables guard or port isolation to make something work.
- The web UI listens on loopback and, through `tsnet`, in the tailnet. Never on the host's other interfaces. Keep its Host, Origin and `X-Cot-Request` checks and the content security policy; load no scripts, styles or fonts from other hosts.
- Apps in previews are untrusted. Serve them on the preview ports only (`internal/preview`), never on Cot's own origin, and never pass them Cot's or another session's cookies.
- Only `/hooks/` may reach the internet (Tailscale Funnel or a proxy). Hook requests carry no user: check each one's signature before anything else, and act only as the automation's owner.
- The memory reaches every later session, so planted words last. Sessions that an automation started never change their user's, only the automation's own if its owner allows that (off for GitHub and Slack triggers), each change by an agent shows in the thread, and nothing from one user's sessions may reach another's. A project's memory belongs to the project and its members; the owner's own text stays out of a shared one.
- Alerts go out only to the push services listed in `internal/webpush`: a browser names the address, so any other host would let a user make `cotd` call it. The address is a secret; keep it out of answers, logs and audit events.
- The one exception is `--public-listen`, for a TLS proxy in front of a cotd in a cloud. There, only a Google sign-in session cookie identifies the caller: no header, socket or tailnet identity may stand in for it (`auth.WithWebSession`). A Google account signs in only as the user an admin gave its verified email.
- `cotd --local` listens on loopback only and refuses every flag that would open it to others. There, only the cookie of `auth.Local` identifies a browser. It has no previews: a previewed page may call any port of its session's machine.
- The page of `cotd --local` can start agents on the user's computer. What a server answers reaches it only as data (`internal/cloud/forward.go`): never pass on HTML, SVG, scripts, cookies or redirects.
- A local session's folder belongs to the user. Never delete it, switch its branches, or write to the user's own agent directories, such as `~/.claude`. The one exception: a session that the user moves here from a server switches its checkouts to the session's branch. It is refused if any has local changes (`carry.Settle`).
- Cot tells the agent never to commit to the base branch and never to force-push. Keep that in the built-in `cot-commit-pr` skill, which local sessions get with the message (`localGitRules`).

## Conventions

- Errors shown to users say what went wrong and how to fix it.
- Keep text in the app short: a hint is one sentence of at most 12 words, or is left out. Before you write or change any, read [Words](DESIGN.md#words) for the limits. Explanations go in the docs.
- Comments explain why, not what. Keep them short.
- Schema changes are a new file in `internal/store/migrations`. Never edit or rename one that has been merged: they are tracked by file name. Each needs a file of the same name in `internal/store/migrations_postgres`; a test compares the two schemas.
- Queries in `internal/store` run on SQLite and Postgres. A transaction that reads before it writes calls `tx.lock` first, because Postgres runs transactions side by side.
- Shared UI parts live in `apps/web/src/components/ui.tsx`. Extend them before styling one page.
- The values of DESIGN.md live in `apps/web/src/index.css`. Tailwind's own colors, text sizes, radii and shadows are turned off, so classes like `bg-slate-800` or `text-sm` do nothing. Change a value in both files.
- What a screen does lives in hooks in `apps/web/src/lib` (`useConversation`, `useComposer`, `useNewSession`); each layout only draws it. Shared parts grow for fingers with the `phone:` variant. Do not fit a desktop screen to a phone with breakpoints.
- The theme is set by `apps/web/public/theme.js` before the first paint. Use color roles only, so that both themes follow.
- `npm run build` deletes `internal/web/dist/.gitkeep`. Use `make web`, which restores it, and do not commit the rest of that folder.
