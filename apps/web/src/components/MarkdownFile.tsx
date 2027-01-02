import { memo, useMemo, useRef, type ReactNode } from "react";
import Markdown from "react-markdown";
import rehypeRaw from "rehype-raw";
import rehypeSanitize from "rehype-sanitize";
import remarkGfm from "remark-gfm";
import { keepFileLinks, resolveInDocument } from "../lib/fileLinks";
import { CodeBlock, sessionMarkdown } from "./Messages";

// Loaded on demand: the HTML parser is large. Messages show HTML as text, but
// documents such as READMEs use it for layout.

// Settings at the top of a file, which Markdown would take for a heading.
const FRONT = /^\uFEFF?---[ \t]*\r?\n([\w-]+[ \t]*:[\s\S]*?)\r?\n---[ \t]*(?:\r?\n|$)/;

// The names that GitHub gives to headings, which tables of contents use.
const slug = (text: string) => text.trim().toLowerCase().replace(/[^\p{L}\p{N}\p{M}\s_-]/gu, "").replace(/\s/g, "-");

function findTarget(doc: HTMLElement, name: string) {
  const byId = doc.querySelector(`#${CSS.escape(`user-content-${name}`)}, [name="${CSS.escape(`user-content-${name}`)}"]`);
  if (byId) return byId;
  const seen = new Map<string, number>();
  for (const h of doc.querySelectorAll("h1, h2, h3, h4, h5, h6")) {
    const s = slug(h.textContent ?? ""), n = seen.get(s) ?? 0;
    seen.set(s, n + 1);
    if ((n ? `${s}-${n}` : s) === name) return h;
  }
  return null;
}

export default memo(function MarkdownFile({ session, cwd, path, text }: { session: string; cwd: string; path: string; text: string }) {
  const doc = useRef<HTMLDivElement>(null);
  const front = text.match(FRONT);
  const parts = useMemo(() => {
    const own = sessionMarkdown(session, (p) => resolveInDocument(path, cwd, p));
    return {
      ...own,
      a: (props: { href?: string; id?: string; children?: ReactNode }) => {
        const { href = "", id, children } = props;
        if (!href.startsWith("#")) return own.a(props);
        return (
          <a id={id} href={href} onClick={(e) => {
            e.preventDefault(); // the address belongs to Cot
            let name = href.slice(1);
            try { name = decodeURIComponent(name); } catch { /* a plain "%" */ }
            const to = doc.current && findTarget(doc.current, name), view = doc.current?.parentElement;
            // scrollIntoView would move the whole page too.
            if (to && view) view.scrollTop += to.getBoundingClientRect().top - view.getBoundingClientRect().top - 12;
          }}>{children}</a>
        );
      },
    };
  }, [session, cwd, path]);
  return (
    <div ref={doc} className="markdown markdown-file mx-auto max-w-[72ch] text-prose" data-testid="markdown-file">
      {front && <CodeBlock><code>{front[1]}</code></CodeBlock>}
      <Markdown remarkPlugins={[remarkGfm]} rehypePlugins={[rehypeRaw, rehypeSanitize]} urlTransform={keepFileLinks} components={parts}>
        {front ? text.slice(front[0].length) : text}
      </Markdown>
    </div>
  );
});
