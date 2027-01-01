import { useRef, useState } from "react";
import { Link } from "react-router";
import { Attachments } from "../components/Attachments";
import { optionList } from "../components/Options";
import { RepoChip, RepoList, pickKey } from "../components/RepoPicker";
import { FirstRun, useFirstRun } from "../components/FirstRun";
import { StorageFull } from "../components/Storage";
import { SharedLink } from "../components/SharedLink";
import { cx, ErrorText, Inline, sendCls, SendIcon, Spinner, textLinkCls } from "../components/ui";
import type { Harness } from "../lib/api";
import { SideContext } from "../lib/cloud";
import { modeChoices, type NewSession } from "../lib/newSession";
import { baseName } from "../lib/sessions";
import { FolderPlace, SidePicker } from "../pages/NewSession";
import { settingsLink } from "../pages/Settings";
import { iconCls, PlusIcon } from "./Bar";
import { ImageInput } from "./Composer";
import { sends, useGrow } from "./field";
import { OptionRows } from "./Options";
import { Divider, Row, SelectRow, Sheet } from "./Sheet";

// What the message box of the list grows into: where the agent works, who it
// is, and what to do.
export function NewSessionSheet({ n, onClose }: { n: NewSession; onClose: () => void }) {
  const { both, side, setSide, local, unlinked, away, trouble, at, envs, env, setEnv, repos, setRepos,
    agents, agent, setAgent, connected, options, config, setConfig, mode, setMode, prompt, setPrompt, img, ready, start, submit } = n;
  const [sheet, setSheet] = useState<"repos" | "more" | null>(null);
  const first = useFirstRun() && !!agent && !connected(agent);
  const box = useRef<HTMLTextAreaElement>(null);
  const files = useRef<HTMLInputElement>(null);
  useGrow(box, 200);
  const name = (h: Harness) => h.display_name.replace(/ \(test agent, no AI\)$/, " (no AI)");
  const repoNote = repos.length ? `${baseName((repos[0].repo ?? repos[0].path ?? "").replace(/\.git$/, ""))}${repos.length > 1 ? ` +${repos.length - 1}` : ""}` : "None";
  const { model, summary } = optionList(options?.config, config);
  const modes = options?.modes && modeChoices(options.modes);
  return (
    <SideContext.Provider value={at.cloud ? "cloud" : "here"}>
      <Sheet title="New session" onClose={onClose}>
        <form onSubmit={(e) => { e.preventDefault(); submit(); }}>
          {both && <div className="px-2 pb-2"><SidePicker side={side} onPick={setSide} /></div>}
          {!unlinked && !away && <ErrorText error={n.error} />}
          {local ? <div className="px-2 pb-2"><FolderPlace n={n} /></div>
            : unlinked ? <p className="px-3 pb-2 text-ink-soft">Sessions in the cloud run on your Cot server, also while this computer is off. <Link className="link" to={settingsLink("cloud")}>Connect your server</Link> first.</p>
            : away ? <p className="px-3 pb-2 text-warning-text">{trouble} <Link className={textLinkCls} to={settingsLink("cloud")}>Open the cloud settings</Link></p>
            : (
              <>
                <Row label="Repositories" note={repoNote} more onClick={() => setSheet("repos")} />
                {envs.length > 1 && <SelectRow label="Environment" value={env} options={envs.map((e) => ({ value: e, name: e }))} onChange={setEnv} />}
              </>
            )}
          <Row label="Agent and options" note={agent ? `${name(agent)}${model ? ` · ${summary}` : ""}` : "None"} more onClick={() => setSheet("more")} />
          <div className="glass mx-1 mt-2 p-1 has-[textarea:focus-visible]:outline-1 has-[textarea:focus-visible]:-outline-offset-1 has-[textarea:focus-visible]:outline-ink-soft" {...img.drop}>
            <Attachments images={img.images} onRemove={img.remove} />
            <div className="flex items-end">
              <button type="button" aria-label="Add images" className={cx(iconCls, "rounded-pill!")} onClick={() => files.current?.click()}><PlusIcon /></button>
              <textarea ref={box} data-autofocus aria-label="First message" rows={1} className="min-h-11 min-w-0 flex-1 resize-none bg-transparent px-1 py-2.5 text-prose leading-6 outline-none"
                placeholder="Describe a task" value={prompt} disabled={start.isPending} onChange={(e) => setPrompt(e.target.value)}
                onKeyDown={(e) => { if (sends(e)) { e.preventDefault(); submit(); } }} />
              <button type="submit" aria-label={start.isPending ? "Preparing…" : "Start session"} disabled={!ready || start.isPending} className={sendCls}>{start.isPending ? <Spinner /> : <SendIcon />}</button>
            </div>
          </div>
          <ImageInput input={files} onFiles={img.add} />
          {first ? <FirstRun className="px-3 pt-3" /> : agent && n.signedIn && !connected(agent) && (
            <p className="px-3 pt-2 text-warning-text">{agent.display_name} is not connected. <SharedLink className={textLinkCls} to={settingsLink("credentials")}>Connect it</SharedLink> first.</p>
          )}
          {!first && !local && agent?.strategy === "dir_mount_rw" && !n.hasLogin(agent.id) && <p className="px-3 pt-2 text-ink-soft">First time with {agent.display_name}? <Inline text={agent.login_hint ?? ""} /></p>}
          {!both && <StorageFull className="px-3 pt-2" />}
          <div className="pt-2 empty:hidden"><ErrorText error={start.error ?? img.error} /></div>
        </form>
        {sheet === "repos" && (
          <Sheet title="Repositories" heading onClose={() => setSheet(null)}>
            {repos.length > 0 && (
              <div className="flex flex-wrap gap-2 px-3 pb-3">
                {repos.map((p, i) => <RepoChip key={pickKey(p)} pick={p} first={i === 0} many={repos.length > 1} onChange={(v) => setRepos(repos.map((x) => (x === p ? v : x)))} onRemove={() => setRepos(repos.filter((x) => x !== p))} />)}
              </div>
            )}
            <div className="px-3"><RepoList value={repos} onChange={setRepos} github={n.github} listClass="h-[40vh]" /></div>
          </Sheet>
        )}
        {sheet === "more" && (
          <Sheet title="Agent and options" heading onClose={() => setSheet(null)}>
            <SelectRow label="Agent" value={agent?.id} onChange={setAgent} options={agents.map((h) => ({ value: h.id, name: `${name(h)}${connected(h) ? "" : " (not connected)"}`, short: name(h) }))} />
            {options ? <OptionRows config={options.config} values={config} modes={modes} mode={mode} onConfig={(id, v) => setConfig((c) => ({ ...c, [id]: v }))} onMode={setMode} />
              : n.optionsKnown && agent && connected(agent) && <><Divider /><p className="px-3 py-2 text-ink-soft">Models load after you start the session.</p></>}
          </Sheet>
        )}
      </Sheet>
    </SideContext.Provider>
  );
}
