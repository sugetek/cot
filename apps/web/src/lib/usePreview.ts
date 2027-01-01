import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useEffect, useRef, useState, type FormEvent } from "react";
import { get, post, type Session } from "./api";
import { parsePlace, placeOf, placeText, savedPlace, savePlace, type Place } from "./preview";

// The web app of a session that is shown, and moving around in it. Layouts
// only draw it. The app has an origin of its own, a port next to Cot's, so its
// code cannot reach Cot (see internal/preview).
export function usePreview(s: Session) {
  const qc = useQueryClient();
  const frame = useRef<HTMLIFrameElement>(null);
  const [shown, setShown] = useState<{ origin: string; at: Place; port: number; gen: number } | null>(null);
  const [now, setNow] = useState<Place | null>(() => savedPlace(s.id)); // where the page went since
  const [back, setBack] = useState(false);
  const [text, setText] = useState(now ? placeText(now) : "");
  const [bad, setBad] = useState(false);

  // Asks for the port each time: Cot may have lent it to another app, and a
  // paused session has to resume.
  const open = useMutation({
    mutationFn: (at: Place) => post<{ port: number }>(`/sessions/${s.id}/preview`, { port: at.port }),
    onSuccess: ({ port }, at) => {
      qc.invalidateQueries({ queryKey: ["sessions"] });
      setBack(false);
      setShown((v) => ({ origin: `${location.protocol}//${location.hostname}:${port}`, at, port: at.port, gen: (v?.gen ?? 0) + 1 }));
    },
  });
  const go = (at: Place) => { setBad(false); setNow(at); setText(placeText(at)); savePlace(s.id, at); open.mutate(at); };
  const resume = useMutation({ mutationFn: () => post<Session>(`/sessions/${s.id}/resume`) });
  const start = () => (now ? go(now) : resume.mutate());
  useEffect(start, []); // eslint-disable-line react-hooks/exhaustive-deps

  const ports = useQuery({
    queryKey: ["ports", s.id], queryFn: () => get<number[]>(`/sessions/${s.id}/ports`),
    enabled: !now && resume.isSuccess, refetchInterval: 3000, retry: false, gcTime: 0,
  });

  // The page says where it is (preview.js).
  useEffect(() => {
    if (!shown) return;
    const on = (e: MessageEvent) => {
      if (e.source !== frame.current?.contentWindow || e.origin !== shown.origin || e.data?.cot !== "preview" || typeof e.data.path !== "string") return;
      const at = placeOf(e.data.path, shown.port);
      setNow(at);
      setBack(e.data.back === true);
      savePlace(s.id, at);
      if (document.activeElement?.getAttribute("aria-label") !== "Address") setText(placeText(at));
    };
    window.addEventListener("message", on);
    return () => window.removeEventListener("message", on);
  }, [shown, s.id]);

  const submit = (e: FormEvent) => {
    e.preventDefault();
    const at = parsePlace(text, now?.port);
    if (at) go(at);
    else setBad(true);
  };
  const close = () => { savePlace(s.id, null); setNow(null); setShown(null); setText(""); setBad(false); open.reset(); resume.mutate(); };
  // Outside the panel the same address works, for sign-ins that refuse frames.
  const outside = shown && now && shown.origin + (now.port === shown.port ? now.path : `/__cot/port/${now.port}${now.path}`);
  const error = open.error ?? (now ? null : resume.error ?? ports.error);
  return {
    s, frame, shown, now, back, text, bad, error, outside, ports, go, start, submit, close,
    loading: open.isPending,
    goBack: () => frame.current?.contentWindow?.postMessage({ cot: "back" }, shown!.origin),
    retry: () => { if (!now && resume.isSuccess) ports.refetch(); else start(); },
    edit: (t: string) => { setText(t); setBad(false); },
    openOutside: () => { if (outside) window.open(outside, "_blank", "noopener,noreferrer"); },
  };
}
