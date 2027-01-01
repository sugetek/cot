import type { ReactNode } from "react";
import { Link } from "react-router";
import type { Harness } from "../lib/api";
import { canPickFolder, pickFolder, SideContext, thisComputer, type Side } from "../lib/cloud";
import { modeChoices, useNewSession, type NewSession } from "../lib/newSession";
import { AttachButton, Attachments } from "../components/Attachments";
import { OptionSelects } from "../components/Options";
import { RepoPicker } from "../components/RepoPicker";
import { CloudIcon, LaptopIcon } from "../components/rows";
import { FirstRun, useFirstRun } from "../components/FirstRun";
import { StorageFull } from "../components/Storage";
import { SharedLink } from "../components/SharedLink";
import { Button, cx, ErrorText, Inline, inputCls, pillSelectCls, quietPillCls, quietSelectCls, sendCls, SendIcon, Spinner, upLinkCls, textLinkCls } from "../components/ui";
import { tip } from "../lib/keys";
import { environmentLink } from "./Environments";
import { settingsLink } from "./Settings";

// Where a session of a local Cot starts.
export function SidePicker({ side, onPick }: { side: Side; onPick: (s: Side) => void }) {
  const option = (v: Side, icon: ReactNode, label: string) => (
    <button type="button" role="radio" aria-checked={side === v} onClick={() => onPick(v)}
      className={cx("flex h-7 items-center gap-1.5 rounded-control px-2.5 text-label transition-colors duration-150", side === v ? "bg-selected text-ink" : "text-ink-soft hover:text-ink")}>
      {icon}{label}
    </button>
  );
  return (
    <div role="radiogroup" aria-label="Where to work" className="mx-1 flex w-fit gap-0.5 rounded-control p-0.5 shadow-hairline">
      {option("here", <LaptopIcon />, thisComputer)}
      {option("cloud", <CloudIcon />, "Cloud")}
    </div>
  );
}

// Where a session on this computer works.
export function FolderPlace({ n: { folders, folder, setFolder, worktree, setWorktree } }: { n: NewSession }) {
  return (
    <div className="space-y-1.5 px-1">
      <label className="flex items-center gap-2 text-caption text-ink-soft">
        Folder
        <input className={inputCls} list="cot-folders" value={folder} onChange={(e) => setFolder(e.target.value)} placeholder="~/code/myapp" spellCheck={false} autoCapitalize="off" autoCorrect="off" />
        {canPickFolder() && <Button type="button" size="sm" className="shrink-0" onClick={async () => { const f = await pickFolder(); if (f) setFolder(f); }}>Browse…</Button>}
      </label>
      <datalist id="cot-folders">{folders.map((f) => <option key={f} value={f} />)}</datalist>
      <label className="flex items-center gap-2 text-caption">
        <input type="checkbox" checked={worktree} onChange={(e) => setWorktree(e.target.checked)} />
        <span>Work in a separate copy <span className="text-ink-soft">(a Git worktree from the last commit, on a new branch)</span></span>
      </label>
      <p className="text-caption text-ink-soft">The agent works on this computer without isolation: it can read your files and use your network.</p>
    </div>
  );
}

// The home page: say what you want done; Cot prepares a private sandbox from
// the environment for it, and installs the agent there if needed.
export function NewSessionPage() {
  const n = useNewSession();
  const noAgent = useFirstRun();
  const { both, side, setSide, local, unlinked, away, trouble, at, envs, env, setEnv, repos, setRepos,
    agents, agent, setAgent, connected, options, config, setConfig, mode, setMode, prompt, setPrompt, img, ready, start, submit } = n;
  const agentOption = (h: Harness) => (
    <option key={h.id} value={h.id}>
      {h.display_name.replace(/ \(test agent, no AI\)$/, " (no AI)")}{connected(h) ? "" : " (not connected)"}
    </option>
  );

  const first = noAgent && !!agent && !connected(agent); // the test agent needs no login
  if (n.loading) return <div className="h-full p-7 text-ink-soft railless:pt-14"><Spinner /></div>;
  return (
    <SideContext.Provider value={at.cloud ? "cloud" : "here"}>
    <div className="h-full overflow-y-auto">
      <div data-tauri-drag-region className="mx-auto flex min-h-full max-w-2xl flex-col justify-center px-7 py-10">
        <>
            <h1 className="mb-7 text-center text-display text-balance">What should the agent work on?</h1>
            <form
              className="space-y-3"
              onSubmit={(e) => {
                e.preventDefault();
                submit();
              }}
            >
              {both && <SidePicker side={side} onPick={setSide} />}
              {/* Of the side that is picked: the other one still works. */}
              {!unlinked && !away && <ErrorText error={n.error} />}
              {/* Where it works: a folder, or the environment and the repositories. */}
              {local ? (
                <FolderPlace n={n} />
              ) : unlinked ? (
                <p className="px-1 text-ink-soft">Sessions in the cloud run on your Cot server, also while this computer is off. <Link className="link" to={settingsLink("cloud")}>Connect your server</Link> first.</p>
              ) : away ? (
                <p className="px-1 text-warning-text">{trouble} <Link className={textLinkCls} to={settingsLink("cloud")}>Open the cloud settings</Link></p>
              ) : <div className="relative flex flex-wrap items-center gap-x-3 gap-y-2 px-1">
                {envs.length > 1 && (
                  <label className="flex items-center gap-1.5 text-caption text-ink-soft">
                    Environment
                    <select className={cx(pillSelectCls, "text-label")} value={env ?? ""} onChange={(e) => setEnv(e.target.value)}>
                      {envs.map((t) => <option key={t}>{t}</option>)}
                    </select>
                  </label>
                )}
                {envs.length === 1 && env && <SharedLink to={environmentLink(env)} className={cx(upLinkCls, "text-caption text-ink-soft")}>Environment {env}</SharedLink>}
                <RepoPicker value={repos} onChange={setRepos} github={n.github} />
              </div>}
              <div className="glass p-2 has-[textarea:focus-visible]:outline-1 has-[textarea:focus-visible]:-outline-offset-1 has-[textarea:focus-visible]:outline-ink-soft" {...img.drop}>
                <Attachments images={img.images} onRemove={img.remove} />
                <textarea
                  aria-label="First message"
                  className="min-h-24 w-full resize-none [field-sizing:content] max-h-[50vh] px-2 py-1.5 text-prose outline-none"
                  placeholder="Describe a task, or leave this empty to start with a blank session"
                  value={prompt}
                  autoFocus
                  disabled={start.isPending}
                  onChange={(e) => setPrompt(e.target.value)}
                  onKeyDown={(e) => {
                    if (e.key === "Enter" && !e.shiftKey && !e.nativeEvent.isComposing) {
                      e.preventDefault();
                      submit();
                    }
                  }}
                />
                <div className="flex items-end gap-2">
                  <div className="flex min-w-0 flex-1 flex-wrap items-center gap-1">
                    <AttachButton onFiles={img.add} />
                    {/* Who works and how: the agent, then its model and mode. */}
                    {agents.length > 0 && <select aria-label="Agent" className={quietSelectCls} value={agent?.id ?? ""} onChange={(e) => setAgent(e.target.value)}>
                      {agents.filter((h) => h.strategy !== "none").map(agentOption)}
                      {agents.some((h) => h.strategy === "none") && <optgroup label="For testing">{agents.filter((h) => h.strategy === "none").map(agentOption)}</optgroup>}
                    </select>}
                    {options && (
                      <OptionSelects
                        config={options.config}
                        values={config}
                        modes={options.modes && modeChoices(options.modes)}
                        mode={mode}
                        onConfig={(id, value) => setConfig((c) => ({ ...c, [id]: value }))}
                        onMode={setMode}
                      />
                    )}
                    {!options && n.optionsKnown && agent && connected(agent) && (
                      <span className={cx(quietPillCls, "text-ink-soft")}>Models load after you start the session.</span>
                    )}
                  </div>
                  <button type="submit" aria-label={start.isPending ? "Preparing…" : "Start session"} {...tip("Start session")} disabled={!ready || start.isPending}
                    className={sendCls}>{start.isPending ? <Spinner className="size-3.5" /> : <SendIcon />}</button>
                </div>
              </div>
              {first ? <FirstRun className="px-1 pt-2" /> : agent && n.signedIn && !connected(agent) && (
                <p className="px-1 text-warning-text">
                  {agent.display_name} is not connected. <SharedLink className={textLinkCls} to={settingsLink("credentials")}>Connect it</SharedLink> first.
                </p>
              )}
              {!first && !local && agent?.strategy === "dir_mount_rw" && !n.hasLogin(agent.id) && <p className="px-1 text-ink-soft">First time with {agent.display_name}? <Inline text={agent.login_hint ?? ""} /></p>}
              {!both && <StorageFull className="px-1" />}
              <ErrorText error={start.error ?? img.error} />
            </form>
        </>
      </div>
    </div>
    </SideContext.Provider>
  );
}
