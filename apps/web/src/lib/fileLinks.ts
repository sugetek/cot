import { defaultUrlTransform } from "react-markdown";

// A link to a file of the session, as agents and documents write them: a path,
// relative or not, maybe with a line (":12", ":12:3", "#L12-L20"). null for a
// web address. Markdown percent-encodes some characters of a link.
export function fileRef(href: string): { path: string; line?: number } | null {
  // "notes.md:12" looks like it starts with a scheme, as "tel:12" does.
  const named = /^[^:/?#]*\.[^:/?#]*:\d/.test(href);
  const local = href.replace(/^file:\/\/(?=\/)/i, "");
  if (!local || /^(#|\?|\/\/)/.test(local) || (!named && /^[a-z][a-z0-9+.-]*:/i.test(local))) return null;
  const [, before, hash = ""] = local.match(/^([^?#]*)(?:\?[^#]*)?(#.*)?$/s) ?? [, local];
  const [, name, at] = before!.match(/^(.+?)(?::(\d+)(?:[:-]\d+)*)?$/s) ?? [, before];
  const line = Number(at ?? hash.match(/^#L(\d+)/)?.[1]) || undefined;
  let path = name!;
  try {
    path = decodeURIComponent(path);
  } catch { /* a plain "%" */ }
  return { path: path.replace(/(?<=.)\/+$/, ""), line };
}

// react-markdown drops addresses whose scheme it does not know, and takes the
// name in "notes.md:12" for one.
export const keepFileLinks = (url: string) => (fileRef(url) ? url : defaultUrlTransform(url));

// Joins a path to a folder; an absolute path stays.
export function resolvePath(dir: string, path: string) {
  const out: string[] = [];
  for (const p of (path.startsWith("/") ? path : `${dir}/${path}`).split("/")) {
    if (p === "..") out.pop();
    else if (p && p !== ".") out.push(p);
  }
  return `/${out.join("/")}`;
}

// Where a link in a document leads. As on GitHub, a path that starts with "/"
// starts at the repository, unless it names a place on the machine.
export function resolveInDocument(file: string, cwd: string, path: string) {
  const root = file.startsWith(`${cwd}/`) ? cwd : file.match(/^\/home\/dev\/[^/]+(?=\/)/)?.[0];
  if (path.startsWith("/") && root && !path.startsWith(`${root}/`) && !path.startsWith("/home/dev/")) return resolvePath(root, path.slice(1));
  return resolvePath(file.slice(0, file.lastIndexOf("/")), path);
}

export const fileAddress = (session: string, path: string, line?: number) => `/sessions/${session}/files?file=${encodeURIComponent(path)}${line ? `&line=${line}` : ""}`;

export const isMarkdown = (path: string) => /\.(md|markdown)$/i.test(path);
export const isImage = (path: string) => /\.(png|jpe?g|gif|webp)$/i.test(path);
