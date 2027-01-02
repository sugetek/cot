import { useState } from "react";
import { get, imageURL, type FileData, type ImageData, type SentFile } from "./api";

// Files attached to a message that is being written. Images go to the model;
// of others the agent gets the path.
export type Attachment = ImageData | FileData;

const types = ["image/png", "image/jpeg", "image/gif", "image/webp"];
const maxBytes = 3.5 * 1024 * 1024; // models take about 5 MB in base64
const maxEdge = 2000;

function encode(b: Blob): Promise<ImageData> {
  return new Promise((ok, fail) => {
    const r = new FileReader();
    r.onload = () => ok({ mime_type: b.type, data: String(r.result).split(",")[1] });
    r.onerror = () => fail(new Error("The file could not be read."));
    r.readAsDataURL(b);
  });
}

// Large screenshots are scaled down: the model would do the same.
async function shrink(f: Blob): Promise<Blob> {
  const img = await createImageBitmap(f).catch(() => null);
  if (!img) throw new Error("This file is not a readable image.");
  const scale = Math.min(1, maxEdge / Math.max(img.width, img.height));
  if (scale === 1 && f.size <= maxBytes) return f;
  const c = document.createElement("canvas");
  c.width = Math.round(img.width * scale);
  c.height = Math.round(img.height * scale);
  c.getContext("2d")!.drawImage(img, 0, 0, c.width, c.height);
  const to = (type: string) => new Promise<Blob | null>((ok) => c.toBlob(ok, type, 0.9));
  const png = f.type === "image/png" ? await to("image/png") : null;
  return (png && png.size <= maxBytes ? png : await to("image/jpeg")) ?? f;
}

// The same as in internal/service/attachments.go.
const documents = /\.(pdf|docx?|xlsx?|pptx?|od[tsp]|epub)$/i;
const maxFile = 10 * 1024 * 1024;
const maxCount = 8;
const maxTotal = 20 * 1024 * 1024;

// For a phone's picker, which also offers the photos then. What counts as text
// differs by phone, so common kinds are named too.
export const phoneAccept = [...types, "text/*", ".md", ".txt", ".csv", ".json", ".yaml", ".yml", ".toml", ".xml", ".log", ".sql", ".pdf",
  ".doc", ".docx", ".xls", ".xlsx", ".ppt", ".pptx", ".odt", ".ods", ".odp", ".epub"].join(",");

// Text has no zero bytes, except UTF-16, which says so.
async function isText(f: File) {
  const b = new Uint8Array(await f.slice(0, 8000).arrayBuffer());
  return (b[0] === 0xff && b[1] === 0xfe) || (b[0] === 0xfe && b[1] === 0xff) || !b.includes(0);
}

async function read(f: File): Promise<Attachment> {
  if (types.includes(f.type)) return encode(await shrink(f));
  if (f.size > maxFile) throw new Error(`${f.name} is larger than 10 MB.`);
  // A folder that was dropped cannot be read.
  const text = await isText(f).catch(() => { throw new Error(`${f.name} could not be read.`); });
  if (!f.size) throw new Error(`${f.name} is empty.`);
  if (!text && !documents.test(f.name)) throw new Error(`${f.name} cannot be attached: only images, text and documents can.`);
  return { name: f.name, data: (await encode(f)).data };
}

// A file with its name, whatever it is: images are not scaled.
export async function readFile(f: File): Promise<FileData> {
  if (f.size > maxFile) throw new Error(`${f.name} is larger than 10 MB.`);
  return { name: f.name, data: (await encode(f)).data };
}

export const isFile = (a: Attachment): a is FileData => "name" in a;
export const bytes = (a: Attachment) => Math.floor((a.data.length * 3) / 4);
export const sizeText = (n: number) => (n < 1024 ? `${n} B` : n < 1 << 20 ? `${Math.round(n / 1024)} KB` : `${(n / (1 << 20)).toFixed(1)} MB`);

// As the API takes them.
export const attached = (l: Attachment[]) => ({
  images: l.filter((a): a is ImageData => !isFile(a)),
  files: l.filter(isFile),
});

// What a waiting message carries, in a few words.
export function attachedText({ images = [], files = [] }: { images?: string[]; files?: SentFile[] }) {
  return [images.length && (images.length === 1 ? "1 image" : `${images.length} images`), files.length && (files.length === 1 ? files[0].name : `${files.length} files`)].filter(Boolean).join(", ");
}

export function useAttachments() {
  const [list, setList] = useState<Attachment[]>([]);
  const [error, setError] = useState("");
  const add = async (files: Iterable<File>) => {
    setError("");
    for (const f of files) {
      try {
        const a = await read(f);
        setList((l) => {
          if (l.length >= maxCount) setError(`At most ${maxCount} files fit in one message.`);
          else if ([...l, a].reduce((n, x) => n + bytes(x), 0) > maxTotal) setError("The files are larger than 20 MB together.");
          else return [...l, a];
          return l;
        });
      } catch (e) {
        setError((e as Error).message);
      }
    }
  };
  return {
    list, setList, error, add,
    remove: (at: number) => setList((l) => l.filter((_, i) => i !== at)),
    // For the element that holds the composer.
    drop: {
      onPaste: (e: React.ClipboardEvent) => {
        const files = [...e.clipboardData.files];
        if (files.length) { e.preventDefault(); add(files); }
      },
      onDragOver: (e: React.DragEvent) => { if (e.dataTransfer.types.includes("Files")) e.preventDefault(); },
      onDrop: (e: React.DragEvent) => {
        if (!e.dataTransfer.files.length) return;
        e.preventDefault();
        add([...e.dataTransfer.files]);
      },
    },
  };
}

// What a stored message carries, to edit it or send it again.
export async function loadAttached(session: string, { images = [], files = [] }: { images?: string[]; files?: SentFile[] }): Promise<Attachment[]> {
  return Promise.all([
    ...images.map(async (id) => encode(await (await fetch(imageURL(session, id))).blob())),
    ...files.map((f) => get<FileData>(`/sessions/${session}/attachments/${f.id}`)),
  ]);
}
