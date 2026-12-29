import { useQuery } from "@tanstack/react-query";
import { get, type Session } from "./api";
import { useUIConfig } from "./hooks";

// The server that sessions on this computer can continue on (cotd --local).

export type CloudStatus = {
  url?: string;
  state: "none" | "ready" | "signin" | "error";
  user?: string;
  error?: string;
  code?: string; // of a sign-in under way
  sign_in_url?: string;
  known: string[]; // the desktop app's servers
};

export type CloudSession = Pick<Session, "id" | "title" | "status" | "repos" | "unread" | "active_at"> & { url: string };

export type Outgoing = {
  repo: string;
  branch?: string;
  commits: number;
  changed: string[];
  untracked: string[];
  ignored: string[];
  nested: string[];
};

export const useLocal = () => !!useUIConfig().data?.local;

export function useCloud() {
  const local = useLocal();
  return useQuery({ queryKey: ["cloud"], queryFn: () => get<CloudStatus>("/local/cloud"), enabled: local, staleTime: 60000 });
}

export function useCloudSessions() {
  const ready = useCloud().data?.state === "ready";
  return useQuery({ queryKey: ["cloud", "sessions"], queryFn: () => get<CloudSession[]>("/local/cloud/sessions"), enabled: ready, refetchInterval: 10000 });
}

export const hostOf = (url: string) => url.replace(/^https?:\/\//, "").replace(/\/.*$/, "");

// --- the desktop app, which lets only the page of this computer do these

type Tauri = { invoke: <T>(cmd: string, args?: Record<string, unknown>) => Promise<T> };
const app = () => (window as unknown as { __TAURI_INTERNALS__?: Tauri }).__TAURI_INTERNALS__;

export const canPickFolder = () => !!app();
export const pickFolder = () => app()!.invoke<string | null>("pick_folder");

// Shows a session of the server: in the app's window, or in this tab.
export async function openInCloud(url: string) {
  const a = app();
  if (a) await a.invoke("open_server", { url });
  else location.assign(url);
}
