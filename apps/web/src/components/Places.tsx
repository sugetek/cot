import { useState, type ReactNode } from "react";
import { Link } from "react-router";
import { canPickFolder, pickFolder, SideContext, thisComputer, useShared } from "../lib/cloud";
import { folderName, folderParent, type NewSession } from "../lib/newSession";
import { environmentLink } from "../pages/Environments";
import { settingsLink } from "../pages/Settings";
import { BranchButton, BranchList, WithBranches } from "./BranchList";
import { Head } from "./RepoPicker";
import { CloudIcon, GearIcon, LaptopIcon, RepoIcon } from "./rows";
import { SharedLink } from "./SharedLink";
import { Button, Chevron, cx, inputCls, menuItemCls, placeCls, Popover, Spinner, switchCls } from "./ui";
import { tip } from "../lib/keys";

// Where a new session works: this computer or an environment of the server,
// then the folder.

const Line = () => <hr className="mx-2.5 my-1.5 border-line" />;
const Plus = () => <span aria-hidden className="w-4 shrink-0 text-center text-ink-soft">+</span>;
const Tick = () => <span aria-hidden className="ml-auto shrink-0">✓</span>;

export const placeLabel = (n: NewSession) => (n.local ? thisComputer : n.unlinked || n.away || !n.env ? "Cloud" : n.env);

// onNew makes an environment here. Those of another server are made on its
// own page, in the browser.
export function PlaceList({ n, onPicked, onNew }: { n: NewSession; onPicked: () => void; onNew: () => void }) {
  return <SideContext.Provider value={n.both ? "cloud" : "here"}><Places n={n} onPicked={onPicked} onNew={onNew} /></SideContext.Provider>;
}

function Places({ n, onPicked, onNew }: { n: NewSession; onPicked: () => void; onNew: () => void }) {
  const { page } = useShared();
  const on = (env: string) => !n.local && n.env === env;
  const created = "/settings/environments?new";
  return (
    <>
      <div role="radiogroup" aria-label={n.both ? "Runs on" : "Environment"}>
        {n.both && (
          <>
            <button type="button" role="radio" aria-checked={n.local} aria-label={thisComputer} className={cx(menuItemCls, "items-start!")} onClick={() => { n.setSide("here"); onPicked(); }}>
              <span className="flex h-5 items-center"><LaptopIcon /></span>
              <span className="min-w-0">{thisComputer}<span className="block text-caption text-ink-soft">The agent can read your files and use your network.</span></span>
              {n.local && <Tick />}
            </button>
            <Line />
            <Head>Cloud</Head>
          </>
        )}
        {n.noServer ? <Link className={menuItemCls} to={settingsLink("cloud")}><CloudIcon />Connect your server…</Link>
          : n.trouble && n.both ? <p className="px-2.5 py-1.5 text-warning-text">{n.trouble} <Link className="underline underline-offset-2" to={settingsLink("cloud")}>Open the cloud settings</Link></p>
          : n.envsLoading && <p className="px-2.5 py-1.5"><Spinner className="size-3" /></p>}
        {!(n.both && n.trouble) && n.envs.map((e) => (
          <div key={e} className="group flex items-center rounded-code pr-1 hover:bg-fill">
            <button type="button" role="radio" aria-checked={on(e)} aria-label={e} className={cx(menuItemCls, "min-w-0 flex-1 hover:bg-transparent")} onClick={() => { if (n.both) n.setSide("cloud"); n.setEnv(e); onPicked(); }}>
              <CloudIcon /><span className="truncate">{e}</span>{on(e) && <Tick />}
            </button>
            <SharedLink to={environmentLink(e)} aria-label={`Settings of ${e}`} {...tip("Settings")}
              className="grid size-6 shrink-0 place-items-center rounded-code text-ink-soft opacity-0 transition-opacity duration-150 group-hover:opacity-100 hover:text-ink focus-visible:opacity-100 phone:size-11 phone:opacity-100"><GearIcon /></SharedLink>
          </div>
        ))}
      </div>
      {!n.noServer && !(n.both && n.trouble) && (
        <>
          <Line />
          {page(created) ? <SharedLink to={created} className={menuItemCls} onClick={onPicked}><Plus />New environment…</SharedLink>
            : <button type="button" className={menuItemCls} onClick={() => { onPicked(); onNew(); }}><Plus />New environment…</button>}
        </>
      )}
    </>
  );
}

export function PlacePicker({ n, onNew }: { n: NewSession; onNew: () => void }) {
  const text = placeLabel(n);
  return (
    <Popover label={`${n.both ? "Runs on" : "Environment"}: ${text}`} panelClass="top-full left-0 mt-1.5 max-h-[min(26rem,50vh)] w-72 overflow-y-auto p-1.5" buttonClass={placeCls()}
      button={<>{n.local ? <LaptopIcon /> : <CloudIcon />}<span className="truncate">{text}</span><Chevron open={false} className="rotate-90" /></>}>
      {(close) => <PlaceList n={n} onPicked={close} onNew={onNew} />}
    </Popover>
  );
}

// The folder that is chosen, with its branch, then those of earlier sessions.
export function FolderList({ n, onPicked }: { n: NewSession; onPicked: () => void }) {
  const [row, setRow] = useState<HTMLElement>();
  const [path, setPath] = useState("");
  const { folder, folders, setFolder, place } = n;
  const pick = (f: string) => { setFolder(f); onPicked(); };
  const line = (f: string): ReactNode => <><RepoIcon /><span className="truncate">{folderName(f)}</span><span className="min-w-0 truncate text-caption text-ink-soft">{folderParent(f)}</span></>;
  const others = folders.filter((f) => f !== folder);
  return (
    <WithBranches open={row} branches={row && (
      <BranchList name={folderName(folder)} value={n.branch} branches={place.data?.branches ?? []} onPick={n.setBranch}
        onClose={() => { setRow(undefined); setTimeout(() => row.focus()); }} />
    )}>
      {folder && (
        <>
          <Head>Selected</Head>
          <div className="flex items-center pr-1">
            <div className="flex min-w-0 flex-1 items-center gap-2 px-2.5 py-1.5 phone:min-h-11" title={folder}>{line(folder)}</div>
            {place.data?.git && <BranchButton name={folderName(folder)} branch={n.branch || "no branch"} open={!!row} onOpen={(b) => setRow(row ? undefined : b)} />}
          </div>
        </>
      )}
      {others.length > 0 && (
        <div role="group" aria-label="Recent">
          <Head>Recent</Head>
          <div className="max-h-[min(18rem,35vh)] overflow-y-auto">
            {others.map((f) => <button key={f} type="button" title={f} className={menuItemCls} onClick={() => pick(f)}>{line(f)}</button>)}
          </div>
        </div>
      )}
      {(folder || others.length > 0) && <Line />}
      {canPickFolder() ? <button type="button" className={menuItemCls} onClick={async () => { const f = await pickFolder(); if (f) pick(f); }}><Plus />Open folder…</button> : (
        <div className="flex gap-1.5 p-1">
          <input data-autofocus aria-label="Folder" className={inputCls} value={path} placeholder="~/code/myapp" spellCheck={false} autoCapitalize="off" autoCorrect="off" onChange={(e) => setPath(e.target.value)}
            onKeyDown={(e) => { if (e.key === "Enter") { e.preventDefault(); if (path.trim()) pick(path.trim()); } }} />
          <Button type="button" disabled={!path.trim()} onClick={() => pick(path.trim())}>Open</Button>
        </div>
      )}
    </WithBranches>
  );
}

export function FolderPicker({ n }: { n: NewSession }) {
  const { folder } = n;
  return (
    <Popover label={folder ? `Folder: ${folderName(folder)}` : "Choose a folder"} tip={folder || undefined} panelClass="top-full left-0 mt-1.5 w-80 p-1.5" buttonClass={placeCls()}
      button={<><RepoIcon /><span className="truncate">{folder ? folderName(folder) : "Choose a folder"}</span><Chevron open={false} className="rotate-90" /></>}>
      {(close) => <FolderList n={n} onPicked={close} />}
    </Popover>
  );
}

// Only for a folder with Git.
export function WorktreeSwitch({ n, className }: { n: NewSession; className?: string }) {
  if (!n.place.data?.git) return null;
  return (
    <label className={cx("flex cursor-pointer items-center gap-2 text-label font-normal! text-ink-medium", className)} {...tip("Work in a separate copy, on a new branch")}>
      Worktree
      <input type="checkbox" role="switch" className={switchCls} checked={n.worktree} onChange={(e) => n.setWorktree(e.target.checked)} />
    </label>
  );
}
