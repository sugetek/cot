import { useQueryClient } from "@tanstack/react-query";
import { useState } from "react";
import { useLocation, useNavigate, useSearchParams } from "react-router";
import { FileList, NewFileModal, OpenFile } from "../components/Files";
import { PanelBar } from "../components/SidePanel";
import { Button } from "../components/ui";
import type { Session } from "../lib/api";
import { resolvePath } from "../lib/fileLinks";
import { baseName } from "../lib/sessions";
import { Panel } from "./Bar";

// The list, and over it the file that is open. The list stays where it was.
export function FilesScreen({ s }: { s: Session }) {
  const qc = useQueryClient();
  const nav = useNavigate();
  const loc = useLocation();
  const asked = useSearchParams()[0].get("file");
  const file = asked ? resolvePath(s.cwd, asked) : "";
  const home = `/sessions/${s.id}`, list = `${home}/files`;
  // From Changes, Back returns there.
  const from = (loc.state as { up?: string } | null)?.up ?? list;
  const [creating, setCreating] = useState(false);
  // Opened straight at a file, as from Changes: no list to keep.
  const [listed, setListed] = useState(!file);
  if (!file && !listed) setListed(true);
  const open = (path: string) => nav(`${list}?file=${encodeURIComponent(path)}`, { state: { up: list } });
  const dir = file.startsWith(`${s.cwd}/`) ? file.slice(s.cwd.length + 1, -baseName(file).length - 1) : file.slice(0, -baseName(file).length - 1);
  return (
    <div className="relative flex h-full flex-col" data-testid="files">
      {listed && (
        <div inert={!!file} className="flex min-h-0 flex-1 flex-col">
          <Panel up={home} title="Files" sub={s.title || "New session"}>
            <PanelBar title="Files">{!s.member && <Button size="sm" onClick={() => setCreating(true)}>New file…</Button>}</PanelBar>
            <FileList s={s} current="" onOpen={open} />
          </Panel>
        </div>
      )}
      {file && (
        <div className="absolute inset-0 flex flex-col bg-canvas">
          <Panel up={from} title={baseName(file)} sub={dir || s.title}><OpenFile key={file} s={s} path={file} onBack={() => nav(from, { replace: true })} /></Panel>
        </div>
      )}
      {creating && <NewFileModal s={s} onClose={() => setCreating(false)} onMade={(p) => { qc.invalidateQueries({ queryKey: ["tree", s.id] }); open(p); }} />}
    </div>
  );
}
