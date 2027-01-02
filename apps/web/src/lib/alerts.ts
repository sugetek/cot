import { useEffect, useRef, useState } from "react";
import { useNavigate } from "react-router";
import { useQuery } from "@tanstack/react-query";
import { get, post, put, type AuthStatus, type Session } from "./api";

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

// What this browser is told about: nothing, sessions that finish or need the
// user, or only those that need them.
export type NotifyChoice = "off" | "all" | "needs";

export const notifications = {
  // iPhones and iPads have them only for apps on the Home Screen.
  get needsInstall() { return !supported && /iPhone|iPad|Macintosh/.test(navigator.userAgent) && navigator.maxTouchPoints > 1; },
  get blocked() { return !supported || Notification.permission === "denied"; },
  get choice(): NotifyChoice {
    const c = localStorage.getItem(KEY);
    return !supported || Notification.permission !== "granted" || !c ? "off" : c === "needs" ? "needs" : "all";
  },
  // Asks the browser the first time. Returns what is on now.
  async set(c: NotifyChoice) {
    if (c !== "off" && supported && (await Notification.requestPermission()) === "granted") localStorage.setItem(KEY, c === "all" ? "on" : c);
    else localStorage.removeItem(KEY);
    return notifications.choice;
  },
};

// The worker starts when the page does, so the first time it may take a moment.
const worker = () => Promise.race([
  navigator.serviceWorker?.ready,
  new Promise<undefined>((r) => setTimeout(r, 5000)),
]);

const bytes = (s: string) => Uint8Array.from(atob(s.replace(/-/g, "+").replace(/_/g, "/")), (c) => c.charCodeAt(0));
const same = (a: ArrayBuffer | null | undefined, b: Uint8Array) => !!a && a.byteLength === b.length && new Uint8Array(a).every((x, i) => x === b[i]);

// Has the server send the alerts too, so that they come while Cot is closed.
// Runs at every start, as browsers change their address now and then. Returns
// whether it works here; where it does not, the open page still tells.
export async function syncPush(): Promise<boolean> {
  const choice = notifications.choice;
  try {
    if (!("PushManager" in window)) return false;
    const push = (await worker())?.pushManager;
    if (!push) return false;
    let sub = await push.getSubscription();
    if (choice === "off") {
      if (sub) await stop(sub);
      return false;
    }
    const { key } = await get<{ key: string }>("/push");
    if (!key) return false;
    const mine = bytes(key);
    if (sub && !same(sub.options.applicationServerKey, mine)) {
      await sub.unsubscribe();
      sub = null;
    }
    sub ??= await push.subscribe({ userVisibleOnly: true, applicationServerKey: mine });
    const { endpoint, keys } = sub.toJSON();
    await put("/push", { endpoint, p256dh: keys?.p256dh, auth: keys?.auth, needs_only: choice === "needs" });
    return true;
  } catch (e) {
    console.warn("No alerts while Cot is closed:", e);
    return false;
  }
}

async function stop(sub: PushSubscription) {
  await sub.unsubscribe(); // first: this one works without the server
  await post("/push/off", { endpoint: sub.endpoint });
}

// Before signing out: the alerts are the user's, not the browser's.
export async function stopPush() {
  try {
    const sub = await (await navigator.serviceWorker?.getRegistration())?.pushManager?.getSubscription();
    if (sub) await stop(sub);
  } catch { /* the sign-out goes on */ }
}

// Through the service worker where there is one: phones only show those, and
// the same alert from the server then takes this one's place (see sw.js).
async function notify(title: string, body: string, tag: string, open: () => void, path: string) {
  const options = { body, tag };
  try {
    const r = await navigator.serviceWorker?.getRegistration();
    if (r?.active) return await r.showNotification(title, { ...options, icon: "/icon-192.png", data: { path } });
  } catch { /* the usual way, then */ }
  try {
    const note = new Notification(title, { ...options, icon: "/favicon.svg" });
    note.onclick = () => { window.focus(); open(); note.close(); };
  } catch { /* no way to show it */ }
}

// Opens what a tapped notification of the service worker is about, and tells
// the worker whether the user looks at a session right now.
export function useNotificationTaps() {
  const nav = useNavigate();
  useEffect(() => {
    const f = (e: MessageEvent) => {
      if (typeof e.data?.open === "string") nav(e.data.open);
      if (typeof e.data?.looking === "string") e.ports[0]?.postMessage(!document.hidden && `${location.pathname}/`.startsWith(`${e.data.looking}/`));
    };
    navigator.serviceWorker?.addEventListener("message", f);
    return () => navigator.serviceWorker?.removeEventListener("message", f);
  }, [nav]);
}

// A project's conversation tells when its threads are finished.
const needs = (s: Session) => (s.status === "waiting_permission" ? "Needs approval" : s.needs ? "Asks you" : !s.unread ? "" : s.failure ? "Failed" : s.project_role === "thread" ? "" : "Finished");

// active is the open session, and beside the other one on the screen.
export function useAlerts(sessions: Session[] | undefined, active?: string, beside?: string) {
  const nav = useNavigate();
  const visible = useVisible();
  const last = useRef<Map<string, string> | null>(null);
  const looking = (s: Session) => visible && (s.id === active || s.id === beside);

  // The list does not show an automation's finished runs, so they do not count.
  const n = sessions?.filter((s) => needs(s) && !(s.automation_id && s.status !== "waiting_permission") && !looking(s)).length ?? 0;
  const title = active && (sessions?.find((s) => s.id === active)?.title || "New session");
  useEffect(() => { document.title = `${n ? `(${n}) ` : ""}${title ? `${title} – Cot` : "Cot"}`; }, [n, title]);

  useEffect(() => {
    if (!sessions) return;
    const now = new Map(sessions.map((s) => [s.id, needs(s)]));
    const before = last.current;
    last.current = now;
    const choice = notifications.choice;
    if (!before || choice === "off") return;
    for (const s of sessions) {
      const what = now.get(s.id);
      if (choice === "needs" && s.status !== "waiting_permission" && !s.needs) continue;
      // One that is new here, such as all of a server that just answered, is no news.
      if (!what || !before.has(s.id) || what === before.get(s.id) || looking(s)) continue;
      const path = s.project_role === "coordinator" ? `/projects/${s.project_id}` : `/sessions/${s.id}`;
      const more = s.status === "waiting_permission" ? s.step : s.needs;
      notify(s.title || "New session", more ? `${what}: ${more}` : what, s.id, () => nav(path), path);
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
    if (!before || notifications.choice === "off") return;
    for (const a of q.data) {
      if (!now.has(a.id) || before.has(a.id)) continue;
      const body = a.connection?.status === "expired" ? (a.login_cmd ? "The login expired. Sign in again." : "The key expired. Replace it.") : "It was rejected. Replace it in Settings → Credentials.";
      notify(`${a.display_name} stopped working`, body, `auth-${a.id}`, () => nav("/settings/credentials"), "/settings/credentials");
    }
  }, [q.data]); // eslint-disable-line
}
