import { Link } from "react-router";
import type { Session } from "../lib/api";
import { useStorageWarning } from "../lib/storage";
import { settingsLink } from "../pages/Settings";
import { PanelBar } from "./SidePanel";
import { cx, textLinkCls } from "./ui";

// Above the sessions while a machine runs out of storage.
export function StorageNote() {
  const w = useStorageWarning();
  if (!w) return null;
  return (
    <Link to={settingsLink("storage")} data-testid="storage-note"
      className="flex items-center rounded-control px-2 py-1.5 text-caption text-warning-text transition-colors duration-150 hover:bg-fill phone:min-h-11">
      {w.state === "full" ? "Storage is full, so no new sessions can start. Free up space." : `Storage is ${Math.round(w.used * 100)}% full.`}
    </Link>
  );
}

// Where a session is started, before the message is written.
export function StorageFull({ className }: { className?: string }) {
  if (useStorageWarning()?.state !== "full") return null;
  return <p className={cx("text-warning-text", className)}>Storage is full, so no new sessions can start. <Link className={textLinkCls} to={settingsLink("storage")}>Free up space</Link></p>;
}

export const filesFreed = (s: Session) => s.workspace_status === "destroyed";

// In place of what shows a session's files, once Cot removed them.
export function FreedPanel({ title }: { title: string }) {
  return (
    <div className="flex h-full flex-col" data-testid="freed">
      <PanelBar title={title} />
      <div className="flex min-h-0 flex-1 items-center justify-center p-6">
        <p className="max-w-sm">Cot removed this session's files to free storage. <span className="text-ink-soft">All its Git work is pushed. Send a message to go on: Cot then clones the repositories again. What Git ignores, such as .env files and local databases, is lost.</span></p>
      </div>
    </div>
  );
}
