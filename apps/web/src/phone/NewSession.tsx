import { useRef, useState } from "react";
import { Link } from "react-router";
import { Attachments } from "../components/Attachments";
import { optionList } from "../components/Options";
import { FolderList, PlaceList, placeLabel, WorktreeSwitch } from "../components/Places";
import { RepoList } from "../components/RepoPicker";
import { FirstRun, useFirstRun } from "../components/FirstRun";
import { StorageFull } from "../components/Storage";
import { SharedLink } from "../components/SharedLink";
import { cx, ErrorText, Inline, sendCls, SendIcon, Spinner, textLinkCls } from "../components/ui";
import type { Harness } from "../lib/api";
import { SideContext } from "../lib/cloud";
import { folderName, type NewSession } from "../lib/newSession";
import { repoSummary } from "../lib/repos";
import { NewEnvironmentModal } from "../pages/Environments";
import { settingsLink } from "../pages/Settings";
import { iconCls, PlusIcon } from "./Bar";
import { FileInput } from "./Composer";
import { sends, useGrow } from "./field";
import { ModeRow, OptionRows } from "./Options";
import { Divider, Row, SelectRow, Sheet } from "./Sheet";

// What the message box of the list grows into: where the agent works, who it
// is, and what to do.
export function NewSessionSheet({ n, onClose }: { n: NewSession; onClose: () => void }) {
  const { both, local, unlinked, away, trouble, at, setEnv, repos, setRepos,
    agents, agent, setAgent, connected, options, config, setConfig, modes, mode, setMode, prompt, setPrompt, att, ready, start, submit } = n;
  const [sheet, setSheet] = useState<"place" | "folder" | "repos" | "more" | "environment" | null>(null);
  const first = useFirstRun() && !!agent && !connected(agent);
  const box = useRef<HTMLTextAreaElement>(null);
  const files = useRef<HTMLInputElement>(null);
  useGrow(box, 200);
  const name = (h: Harness) => h.display_name.replace(/ \(test agent, no AI\)$/, " (no AI)");
  const { model, summary } = optionList(options?.config, config);
  return (
    <SideContext.Provider value={at.cloud ? "cloud" : "here"}>
      <Sheet title="New session" onClose={onClose}>
        <form onSubmit={(e) => { e.preventDefault(); submit(); }}>
          {!unlinked && !away && <ErrorText error={n.error} />}
          <Row label={both ? "Runs on" : "Environment"} note={placeLabel(n)} more onClick={() => setSheet("place")} />
          {local ? (
            <>
              <Row label="Folder" note={n.folder ? folderName(n.folder) : "None"} more onClick={() => setSheet("folder")} />
              <WorktreeSwitch n={n} className="min-h-12 justify-between px-3 text-prose! text-ink!" />
              <div className="px-3 empty:hidden"><ErrorText error={n.place.error} /></div>
            </>
          )
            : unlinked ? <p className="px-3 pb-2 text-ink-soft">Cloud sessions run on your Cot server. <Link className="link" to={settingsLink("cloud")}>Connect your server</Link> first.</p>
            : away ? <p className="px-3 pb-2 text-warning-text">{trouble} <Link className={textLinkCls} to={settingsLink("cloud")}>Open the cloud settings</Link></p>
            : <Row label="Repositories" note={repoSummary(repos) || "None"} more onClick={() => setSheet("repos")} />}
          <Row label="Agent and options" note={agent ? `${name(agent)}${model ? ` · ${summary}` : ""}` : "None"} more onClick={() => setSheet("more")} />
          <div className="box mx-1 mt-2 p-1 has-[textarea:focus-visible]:outline-1 has-[textarea:focus-visible]:-outline-offset-1 has-[textarea:focus-visible]:outline-field" {...att.drop}>
            <Attachments list={att.list} onRemove={att.remove} />
            <div className="flex items-end">
              <button type="button" aria-label="Add files" className={cx(iconCls, "rounded-pill!")} onClick={() => files.current?.click()}><PlusIcon /></button>
              <textarea ref={box} data-autofocus aria-label="First message" rows={1} className="min-h-11 min-w-0 flex-1 resize-none bg-transparent px-1 py-2.5 text-prose leading-6 outline-none"
                placeholder="Describe a task" value={prompt} disabled={start.isPending} onChange={(e) => setPrompt(e.target.value)}
                onKeyDown={(e) => { if (sends(e)) { e.preventDefault(); submit(); } }} />
              <button type="submit" aria-label={start.isPending ? "Preparing…" : "Start session"} disabled={!ready || start.isPending} className={sendCls}>{start.isPending ? <Spinner /> : <SendIcon />}</button>
            </div>
          </div>
          <FileInput input={files} onFiles={att.add} />
          {first ? <FirstRun className="px-3 pt-3" /> : agent && n.signedIn && !connected(agent) && (
            <p className="px-3 pt-2 text-warning-text">{agent.display_name} is not connected. <SharedLink className={textLinkCls} to={settingsLink("credentials")}>Connect it</SharedLink> first.</p>
          )}
          {!first && !local && agent?.strategy === "dir_mount_rw" && !n.hasLogin(agent.id) && <p className="px-3 pt-2 text-ink-soft">First time with {agent.display_name}? <Inline text={agent.login_hint ?? ""} /></p>}
          {!both && <StorageFull className="px-3 pt-2" />}
          <div className="pt-2 empty:hidden"><ErrorText error={start.error ?? att.error} /></div>
        </form>
        {sheet === "place" && <Sheet title={both ? "Runs on" : "Environment"} heading onClose={() => setSheet(null)}><PlaceList n={n} onPicked={() => setSheet(null)} onNew={() => setSheet("environment")} /></Sheet>}
        {sheet === "environment" && <NewEnvironmentModal onClose={() => setSheet(null)} onCreated={(e) => { setSheet(null); setEnv(e); }} />}
        {sheet === "folder" && <Sheet title="Folder" heading onClose={() => setSheet(null)}><FolderList n={n} onPicked={() => setSheet(null)} /></Sheet>}
        {sheet === "repos" && (
          <Sheet title="Repositories" heading onClose={() => setSheet(null)}>
            <div className="px-3"><RepoList value={repos} onChange={setRepos} github={n.github} listClass="h-[40vh]" /></div>
          </Sheet>
        )}
        {sheet === "more" && (
          <Sheet title="Agent and options" heading onClose={() => setSheet(null)}>
            <SelectRow label="Agent" value={agent?.id} onChange={setAgent} options={agents.map((h) => ({ value: h.id, name: `${name(h)}${connected(h) ? "" : " (not connected)"}`, short: name(h) }))} />
            {options ? <OptionRows config={options.config} values={config} onConfig={(id, v) => setConfig((c) => ({ ...c, [id]: v }))} />
              : n.optionsKnown && agent && connected(agent) && <><Divider /><p className="px-3 py-2 text-ink-soft">Models load after you start the session.</p></>}
            {agent && <ModeRow modes={modes} mode={mode} onMode={setMode} />}
          </Sheet>
        )}
      </Sheet>
    </SideContext.Provider>
  );
}
