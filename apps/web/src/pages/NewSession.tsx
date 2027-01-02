import { useState } from "react";
import { Link } from "react-router";
import type { Harness } from "../lib/api";
import { SideContext } from "../lib/cloud";
import { useNewSession } from "../lib/newSession";
import { AttachButton, Attachments } from "../components/Attachments";
import { OptionSelects } from "../components/Options";
import { FolderPicker, PlacePicker, WorktreeSwitch } from "../components/Places";
import { RepoPicker } from "../components/RepoPicker";
import { FirstRun, useFirstRun } from "../components/FirstRun";
import { StorageFull } from "../components/Storage";
import { SharedLink } from "../components/SharedLink";
import { cx, ErrorText, Inline, quietPillCls, quietSelectCls, sendCls, SendIcon, Spinner, textLinkCls } from "../components/ui";
import { tip } from "../lib/keys";
import { NewEnvironmentModal } from "./Environments";
import { settingsLink } from "./Settings";

// The home page: say what you want done; Cot prepares a private sandbox from
// the environment for it, and installs the agent there if needed.
export function NewSessionPage() {
  const n = useNewSession();
  const noAgent = useFirstRun();
  const [creating, setCreating] = useState(false);
  const { both, local, unlinked, away, trouble, at, setEnv, repos, setRepos,
    agents, agent, setAgent, connected, options, config, setConfig, modes, mode, setMode, prompt, setPrompt, att, ready, start, submit } = n;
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
              {/* Of the side that is picked: the other one still works. */}
              {!unlinked && !away && <ErrorText error={n.error} />}
              {/* Where it works: this computer and a folder, or an environment and repositories. */}
              <div className="flex flex-wrap items-center gap-1.5">
                <PlacePicker n={n} onNew={() => setCreating(true)} />
                {local ? <><FolderPicker n={n} /><WorktreeSwitch n={n} className="ml-1.5" /></>
                  : !unlinked && !away && <RepoPicker value={repos} onChange={setRepos} github={n.github} />}
              </div>
              {local ? <ErrorText error={n.place.error} /> : unlinked ? (
                <p className="px-1 text-ink-soft">Cloud sessions run on your Cot server. <Link className="link" to={settingsLink("cloud")}>Connect your server</Link> first.</p>
              ) : away && (
                <p className="px-1 text-warning-text">{trouble} <Link className={textLinkCls} to={settingsLink("cloud")}>Open the cloud settings</Link></p>
              )}
              <div className="box p-1.5 has-[textarea:focus-visible]:outline-1 has-[textarea:focus-visible]:-outline-offset-1 has-[textarea:focus-visible]:outline-field" {...att.drop}>
                <Attachments list={att.list} onRemove={att.remove} />
                <textarea
                  aria-label="First message"
                  className="min-h-24 w-full resize-none [field-sizing:content] max-h-[50vh] px-2 py-1.5 text-prose outline-none"
                  placeholder="Describe a task, or leave empty for a blank session"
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
                <div className="flex items-center justify-between">
                  <AttachButton onFiles={att.add} />
                  <button type="submit" aria-label={start.isPending ? "Preparing…" : "Start session"} {...tip("Start session")} disabled={!ready || start.isPending}
                    className={sendCls}>{start.isPending ? <Spinner className="size-3.5" /> : <SendIcon />}</button>
                </div>
              </div>
              <div className="-mt-1 flex flex-wrap items-center gap-1 px-0.5 empty:hidden">
                {/* Who works and how: the agent, then its model and mode. */}
                {agents.length > 0 && <select aria-label="Agent" className={quietSelectCls} value={agent?.id ?? ""} onChange={(e) => setAgent(e.target.value)}>
                  {agents.filter((h) => h.strategy !== "none").map(agentOption)}
                  {agents.some((h) => h.strategy === "none") && <optgroup label="For testing">{agents.filter((h) => h.strategy === "none").map(agentOption)}</optgroup>}
                </select>}
                {options && (
                  <OptionSelects
                    config={options.config}
                    values={config}
                    part="options"
                    onConfig={(id, value) => setConfig((c) => ({ ...c, [id]: value }))}
                    onMode={setMode}
                  />
                )}
                {agent && <OptionSelects part="mode" modes={modes} mode={mode} onConfig={() => {}} onMode={setMode} />}
                {!options && n.optionsKnown && agent && connected(agent) && (
                  <span className={cx(quietPillCls, "text-ink-soft")}>Models load after you start the session.</span>
                )}
              </div>
              {first ? <FirstRun className="px-1 pt-2" /> : agent && n.signedIn && !connected(agent) && (
                <p className="px-1 text-warning-text">
                  {agent.display_name} is not connected. <SharedLink className={textLinkCls} to={settingsLink("credentials")}>Connect it</SharedLink> first.
                </p>
              )}
              {!first && !local && agent?.strategy === "dir_mount_rw" && !n.hasLogin(agent.id) && <p className="px-1 text-ink-soft">First time with {agent.display_name}? <Inline text={agent.login_hint ?? ""} /></p>}
              {!both && <StorageFull className="px-1" />}
              <ErrorText error={start.error ?? att.error} />
            </form>
            {creating && <NewEnvironmentModal onClose={() => setCreating(false)} onCreated={(name) => { setCreating(false); setEnv(name); }} />}
        </>
      </div>
    </div>
    </SideContext.Provider>
  );
}
