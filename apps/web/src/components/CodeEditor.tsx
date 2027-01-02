import { indentWithTab } from "@codemirror/commands";
import { HighlightStyle, LanguageDescription, syntaxHighlighting } from "@codemirror/language";
import { languages } from "@codemirror/language-data";
import { Annotation, Compartment, EditorState, Prec, Transaction } from "@codemirror/state";
import { EditorView, keymap } from "@codemirror/view";
import { tags as t } from "@lezer/highlight";
import { basicSetup } from "codemirror";
import { useEffect, useRef } from "react";
import { ansi } from "../lib/theme";
import type { PickEnd } from "./Quotes";

// Loaded on demand: it is larger than the rest of the app.

const colors = HighlightStyle.define([
  { tag: t.comment, color: "var(--color-machine-ink-soft)" },
  { tag: [t.keyword, t.operatorKeyword, t.modifier], color: ansi.magenta },
  { tag: [t.string, t.special(t.string), t.regexp], color: "var(--color-diff-add)" },
  { tag: [t.number, t.bool, t.null, t.atom, t.typeName, t.className], color: ansi.yellow },
  { tag: [t.function(t.variableName), t.function(t.propertyName), t.tagName], color: ansi.blue },
  { tag: [t.propertyName, t.attributeName, t.definition(t.propertyName)], color: ansi.cyan },
  { tag: [t.heading, t.strong], fontWeight: "700" },
  { tag: t.emphasis, fontStyle: "italic" },
  { tag: [t.link, t.url], textDecoration: "underline" },
  { tag: t.invalid, color: "var(--color-diff-del)" },
]);

const theme = EditorView.theme({
  "&": { height: "100%", backgroundColor: "transparent", color: "var(--color-machine-ink)", fontSize: "var(--text-code)" },
  "&.cm-focused": { outline: "none" },
  ".cm-scroller": { fontFamily: "var(--font-mono)", lineHeight: "var(--text-code--line-height)" },
  ".cm-content": { caretColor: "var(--color-machine-ink)", padding: "8px 0" },
  ".cm-cursor": { borderLeftColor: "var(--color-machine-ink)" },
  ".cm-gutters": { backgroundColor: "var(--color-machine)", color: "var(--color-machine-ink-soft)", border: "none" },
  ".cm-activeLine, .cm-activeLineGutter": { backgroundColor: "var(--color-machine-raised)" },
  ".cm-activeLineGutter": { color: "var(--color-machine-ink)" },
  // Lies above the active line, or that would hide it.
  ".cm-selectionLayer": { zIndex: "-1" },
  "&.cm-focused > .cm-scroller > .cm-selectionLayer .cm-selectionBackground, .cm-selectionBackground": { backgroundColor: "#60a5fa59" },
  ".cm-activeLine": { backgroundColor: "var(--color-fill)" },
  ".cm-selectionMatch, .cm-searchMatch": { backgroundColor: "#f59e0b40" },
  ".cm-searchMatch-selected": { backgroundColor: "#f59e0b80" },
  "&.cm-focused .cm-matchingBracket": { backgroundColor: "var(--color-machine-line)", outline: "1px solid var(--color-machine-ink-soft)" },
  ".cm-foldPlaceholder": { backgroundColor: "var(--color-machine-raised)", border: "none", color: "var(--color-machine-ink-soft)", padding: "0 6px" },
  ".cm-panels, .cm-tooltip": { backgroundColor: "var(--color-machine-raised)", color: "var(--color-machine-ink)", border: "none" },
  ".cm-panels": { borderTop: "1px solid var(--color-machine-line)" },
  ".cm-tooltip": { borderRadius: "var(--radius-code)", boxShadow: "var(--shadow-machine)" },
  ".cm-tooltip-autocomplete ul li[aria-selected]": { backgroundColor: "var(--color-machine-line)", color: "var(--color-machine-ink)" },
  ".cm-panel.cm-search": { fontFamily: "var(--font-sans)", padding: "8px 28px 8px 10px" },
  ".cm-panel.cm-search label": { fontSize: "var(--text-caption)" },
  ".cm-textfield": { backgroundColor: "var(--color-machine)", border: "1px solid var(--color-machine-line)", borderRadius: "var(--radius-code)", color: "inherit", fontSize: "var(--text-label)", padding: "3px 8px" },
  ".cm-button": { backgroundColor: "var(--color-machine)", backgroundImage: "none", border: "1px solid var(--color-machine-line)", borderRadius: "var(--radius-code)", color: "inherit", fontSize: "var(--text-caption)", padding: "3px 10px" },
  ".cm-panel.cm-search [name=close]": { color: "inherit", fontSize: "18px", right: "8px", top: "4px" },
});

const fromOutside = Annotation.define<boolean>();

// Files keep their line endings: the editor only splits lines at what the whole
// file uses, so that mixed ones come out as they went in.
export const lineEnd = (text: string) => (text.includes("\n") && !/(^|[^\r])\n/.test(text) ? "\r\n" : "\n");

// phone: long lines wrap, the text is large enough that Safari does not zoom in,
// and the keyboard waits for a tap.
// goto: the line to show, each time it is another object.
// onPick gets what is selected, if anything: whole lines, or part of one.
export type Picked = { text: string; from: number; to: number; at?: PickEnd };

// Where the selection ends. The start of the next line counts as the end of
// the last one.
function endOf(v: EditorView): PickEnd | undefined {
  const { from, to } = v.state.selection.main;
  const line = v.state.doc.lineAt(to);
  const c = v.coordsAtPos(line.from === to && line.from > from ? to - 1 : to);
  return c ? { x: c.left, top: c.top, bottom: c.bottom } : undefined;
}

function picked(state: EditorState): Picked | null {
  const { from, to, empty } = state.selection.main;
  if (empty) return null;
  const first = state.doc.lineAt(from);
  let last = state.doc.lineAt(to);
  if (last.from === to && last.number > first.number) last = state.doc.line(last.number - 1); // up to the start of the next one
  const text = first.number === last.number && to <= last.to ? state.sliceDoc(from, to) : state.doc.sliceString(first.from, last.to);
  return text.trim() ? { text, from: first.number, to: last.number } : null;
}

export default function CodeEditor({ path, text, phone, readOnly, goto, onChange, onSave, onPick }: { path: string; text: string; goto?: { line: number } | null; phone?: boolean; readOnly?: boolean; onChange: (text: string) => void; onSave: () => void; onPick?: (p: Picked | null) => void }) {
  const el = useRef<HTMLDivElement>(null);
  const view = useRef<EditorView>(null);
  const on = useRef({ onChange, onSave, onPick });
  on.current = { onChange, onSave, onPick };
  const first = useRef(text);
  const end = lineEnd(text);
  first.current = text;

  useEffect(() => {
    const language = new Compartment();
    // Positions can be read only after the editor has drawn.
    const report = (v: EditorView) => {
      const p = picked(v.state);
      if (!p) return on.current.onPick?.(null);
      v.requestMeasure({ key: report, read: endOf, write: (at) => on.current.onPick?.({ ...p, at }) });
    };
    const v = new EditorView({
      parent: el.current!,
      state: EditorState.create({
        doc: first.current,
        extensions: [
          Prec.highest(keymap.of([{ key: "Mod-s", preventDefault: true, run: () => { on.current.onSave(); return true; } }])),
          EditorState.lineSeparator.of(end),
          basicSetup, keymap.of([indentWithTab]), language.of([]), phone ? EditorView.lineWrapping : [], readOnly ? EditorState.readOnly.of(true) : [], theme, syntaxHighlighting(colors),
          EditorView.contentAttributes.of({ "aria-label": `Contents of ${path}` }),
          EditorView.updateListener.of((u) => {
            if (u.docChanged && !u.transactions.some((tr) => tr.annotation(fromOutside))) on.current.onChange(u.state.sliceDoc());
            if (u.docChanged || u.selectionSet) report(u.view);
            else if (u.geometryChanged && !u.state.selection.main.empty) report(u.view);
          }),
          EditorView.domEventHandlers({ scroll: (_, v) => { if (!v.state.selection.main.empty) report(v); } }),
        ],
      }),
    });
    view.current = v;
    if (!phone) v.focus();
    let gone = false;
    LanguageDescription.matchFilename(languages, path.slice(path.lastIndexOf("/") + 1))?.load().then(
      (l) => gone || v.dispatch({ effects: language.reconfigure(l) }),
      () => {}, // plain text then
    );
    return () => { gone = true; v.destroy(); view.current = null; };
  }, [path, end, phone, readOnly]);

  useEffect(() => {
    const v = view.current;
    if (!v || !goto) return;
    const { from } = v.state.doc.line(Math.min(Math.max(1, goto.line), v.state.doc.lines));
    v.dispatch({ selection: { anchor: from }, effects: EditorView.scrollIntoView(from, { y: "center" }) });
  }, [goto]);

  // The file changed elsewhere, or the edits were discarded.
  useEffect(() => {
    const v = view.current;
    if (!v || v.state.sliceDoc() === text) return;
    const pos = Math.min(v.state.selection.main.head, v.state.toText(text).length);
    v.dispatch({
      changes: { from: 0, to: v.state.doc.length, insert: v.state.toText(text) }, selection: { anchor: pos },
      annotations: [fromOutside.of(true), Transaction.addToHistory.of(false)],
    });
  }, [text]);

  return <div ref={el} className={phone ? "h-full [--text-code--line-height:1.5rem] [--text-code:1rem]" : "h-full"} data-testid="editor" />;
}
