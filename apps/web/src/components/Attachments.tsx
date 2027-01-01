import { useRef } from "react";
import { bytes, isFile, sizeText, type Attachment } from "../lib/attachments";
import { removeCls } from "./Quotes";
import { CloseIcon, IconButton } from "./ui";
import { useCommands } from "../lib/keys";

export function AttachButton({ onFiles }: { onFiles: (f: File[]) => void }) {
  const input = useRef<HTMLInputElement>(null);
  useCommands([{ id: "attach", label: "Attach files…", group: "Message", run: () => input.current?.click() }]);
  return (
    <>
      <IconButton label="Attach files" tip="Attach files. You can also paste or drop them." onClick={() => input.current?.click()}>
        <svg className="size-4" viewBox="0 0 16 16" fill="none" aria-hidden><path d="m13.3 7.4-5.5 5.5a3.2 3.2 0 0 1-4.5-4.5L8.900 2.800a2.100 2.100 0 0 1 3 3L6.300 11.400a1.050 1.050 0 0 1-1.5-1.5l5.2-5.2" stroke="currentColor" strokeWidth="1.3" strokeLinecap="round" strokeLinejoin="round" /></svg>
      </IconButton>
      <input ref={input} type="file" hidden multiple data-testid="file-input"
        onChange={(e) => { onFiles([...(e.target.files ?? [])]); e.target.value = ""; }} />
    </>
  );
}

export function FileIcon() {
  return <svg className="size-4 shrink-0 text-ink-soft" viewBox="0 0 16 16" fill="none" aria-hidden><path d="M4.500 1.750h4.750l3.250 3.250v8a1.250 1.250 0 0 1-1.250 1.250h-6.750a1.250 1.250 0 0 1-1.250-1.250v-10a1.250 1.250 0 0 1 1.250-1.250ZM9 2v3.250h3.250" stroke="currentColor" strokeWidth="1.3" strokeLinejoin="round" /></svg>;
}

export function Attachments({ list, onRemove }: { list: Attachment[]; onRemove: (at: number) => void }) {
  if (!list.length) return null;
  return (
    <ul className="flex w-full flex-wrap items-end gap-2 px-2 pt-1 pb-2" aria-label="Attached files">
      {list.map((a, at) => isFile(a) ? (
        <li key={at} className="flex h-7 max-w-full min-w-0 items-center gap-1.5 rounded-control bg-fill pl-2 phone:h-11" title={a.name}>
          <FileIcon />
          <span className="truncate text-label">{a.name}</span>
          <span className="shrink-0 text-caption text-ink-soft">{sizeText(bytes(a))}</span>
          <button type="button" aria-label={`Remove ${a.name}`} onClick={() => onRemove(at)} className={removeCls}><CloseIcon /></button>
        </li>
      ) : (
        <li key={at} className="relative">
          <img src={`data:${a.mime_type};base64,${a.data}`} alt={`Image ${at + 1}`} className="size-14 rounded-code object-cover" />
          <span className="pointer-events-none absolute inset-0 rounded-code shadow-hairline" />
          <button type="button" aria-label={`Remove image ${at + 1}`} onClick={() => onRemove(at)}
            className="absolute -top-1.5 -right-1.5 grid size-5 place-items-center rounded-pill bg-ink text-on-ink"><CloseIcon /></button>
        </li>
      ))}
    </ul>
  );
}
