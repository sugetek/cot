import { useEffect, useRef, useState } from "react";
import { useNavigate } from "react-router";
import { useQuery } from "@tanstack/react-query";
import { get, type AuthStatus, type Session } from "./api";

// Tells the user about sessions that finished or wait for them: a count in the
// tab's title and, if they want, system notifications.

export function useVisible() {
  const [visible, setVisible] = useState(!document.hidden);
  useEffect(() => {
    const f = () => setVisible(!document.hidden);
    document.addEventListener("visibilitychange", f);
    return () => document.removeEventListener("visibilitychange", f);
  }, []);
  return visible;
}

const KEY = "cot.notify";
const supported = "Notification" in window;

export const notifications = {
  get blocked() { return !supported || Notification.permission === "denied"; },
  get on() { return supported && Notification.permission === "granted" && localStorage.getItem(KEY) === "on"; },
  // Asks the browser the first time. Returns whether they are on.
  async set(on: boolean) {
    if (on && supported && (await Notification.requestPermission()) === "granted") localStorage.setItem(KEY, "on");
    else localStorage.removeItem(KEY);
    return notifications.on;
  },
};

// Phones only show a page's notifications through its service worker, and
// throw at the usual way. A tap then comes back as a message (see sw.js).
function notify(title: string, body: string, tag: string, open: () => void, path: string) {
  const options = { body, tag, icon: "/favicon.svg" };
  try {
    const note = new Notification(title, options);
    note.onclick = () => { window.focus(); open(); note.close(); };
  } catch {
    navigator.serviceWorker?.getRegistration()
      .then((r) => r?.showNotification(title, { ...options, icon: "/icon-192.png", data: { path } }))
      .catch(() => {});
  }
}

// Opens what a tapped notification of the service worker is about.
export function useNotificationTaps() {
  const nav = useNavigate();
  useEffect(() => {
    const f = (e: MessageEvent) => { if (typeof e.data?.open === "string") nav(e.data.open); };
    navigator.serviceWorker?.addEventListener("message", f);
    return () => navigator.serviceWorker?.removeEventListener("message", f);
  }, [nav]);
}

const needs = (s: Session) => (s.status === "waiting_permission" ? "Needs your approval" : s.unread ? "Finished" : "");

export function useAlerts(sessions: Session[] | undefined, active?: string) {
  const nav = useNavigate();
  const visible = useVisible();
  const last = useRef<Map<string, string> | null>(null);
  const looking = (s: Session) => visible && s.id === active;

  const n = sessions?.filter((s) => needs(s) && !looking(s)).length ?? 0;
  const title = active && (sessions?.find((s) => s.id === active)?.title || "New session");
  useEffect(() => { document.title = `${n ? `(${n}) ` : ""}${title ? `${title} – Cot` : "Cot"}`; }, [n, title]);

  useEffect(() => {
    if (!sessions) return;
    const now = new Map(sessions.map((s) => [s.id, needs(s)]));
    const before = last.current;
    last.current = now;
    if (!before || !notifications.on) return;
    for (const s of sessions) {
      const what = now.get(s.id);
      // One that is new here, such as all of a server that just answered, is no news.
      if (!what || !before.has(s.id) || what === before.get(s.id) || looking(s)) continue;
      const path = `/sessions/${s.id}`;
      notify(s.title || "New session", s.status === "waiting_permission" && s.step ? `${what}: ${s.step}` : what, s.id, () => nav(path), path);
    }
  }, [sessions]); // eslint-disable-line
}

// A credential that stopped working: an expired login or a rejected key. Its
// status changes after an agent's turn, so the list is fetched now and then.
const broken = (a: AuthStatus) => a.connection?.status === "expired" || a.connection?.status === "error";

export function useCredentialAlerts() {
  const nav = useNavigate();
  const q = useQuery({ queryKey: ["auth"], queryFn: () => get<AuthStatus[]>("/auth"), refetchInterval: 60_000 });
  const last = useRef<Set<string> | null>(null);
  useEffect(() => {
    if (!q.data) return;
    const now = new Set(q.data.filter(broken).map((a) => a.id));
    const before = last.current;
    last.current = now;
    if (!before || !notifications.on) return;
    for (const a of q.data) {
      if (!now.has(a.id) || before.has(a.id)) continue;
      const body = a.connection?.status === "expired" ? (a.login_cmd ? "The login expired. Sign in again." : "The key expired. Replace it.") : "It was rejected. Replace it in Settings → Credentials.";
      notify(`${a.display_name} stopped working`, body, `auth-${a.id}`, () => nav("/settings/credentials"), "/settings/credentials");
    }
  }, [q.data]); // eslint-disable-line
}
