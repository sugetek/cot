import { useQuery } from "@tanstack/react-query";
import { createContext, useContext } from "react";
import { del, get, post, put, type ApiError, type Session, type User } from "./api";
import { useMe, useUIConfig } from "./hooks";

// The server that sessions on this computer can continue on (cotd --local).

export type CloudStatus = {
  url?: string;
  state: "none" | "ready" | "signin" | "error";
  user?: string;
  error?: string;
  code?: string; // of a sign-in under way
  sign_in_url?: string;
  outdated?: "server" | "here"; // which side runs an older Cot
  known: string[]; // the desktop app's servers
};

export type Outgoing = {
  repo: string;
  branch?: string;
  commits: number;
  changed: string[];
  untracked: string[];
  ignored: string[];
  nested: string[];
};

// Where a session of the server would go on here: a checkout for each of its
// repositories, and what is in the way.
export type Landing = {
  ready: boolean;
  back: boolean; // it was sent from here
  left: string[]; // repositories that stay on the server
  repos: { path: string; name: string; ignored: string[]; folder?: string; branch?: string; changed: string[]; sent: boolean; problem?: string }[];
};

export const useLocal = () => !!useUIConfig().data?.local;

export function useCloud() {
  const local = useLocal();
  return useQuery({ queryKey: ["cloud"], queryFn: () => get<CloudStatus>("/local/cloud"), enabled: local, staleTime: 60000 });
}

// Under "sessions", so that what refreshes the list refreshes this part too.
export function useCloudSessions() {
  const cloud = useCloud().data;
  return useQuery<Session[], ApiError>({
    queryKey: ["sessions", "cloud"], queryFn: () => get<Session[]>("/cloud/sessions"),
    enabled: !!cloud?.url && cloud.state !== "none", refetchInterval: 5000, refetchIntervalInBackground: true, retry: false,
  });
}

// Why the server's sessions are not here, in a line; "" when they are.
export function useCloudTrouble() {
  const cloud = useCloud().data;
  const { error, data } = useCloudSessions();
  if (!cloud?.url) return "";
  const host = hostOf(cloud.url);
  if (cloud.state === "signin" || error?.code === "cloud_signin") return `Sign in to ${host} again to see its sessions.`;
  if (error?.code === "cloud_offline") return `${host} does not answer. ${data ? "Its sessions may be out of date." : "Its sessions are missing here."}`;
  return error?.message ?? "";
}

// Where the part of the page works: a session of the server uses the agents,
// logins and environments there.
export type Side = "here" | "cloud";
export const SideContext = createContext<Side>("here");

export function useShared(of?: Side) {
  const context = useContext(SideContext);
  const cloud = (of ?? context) === "cloud";
  const url = useCloud().data?.url;
  const on = (path: string) => (cloud ? `/cloud${path}` : path);
  return {
    cloud,
    get: <T,>(path: string) => get<T>(on(path)),
    post: <T,>(path: string, body?: unknown) => post<T>(on(path), body),
    put: <T,>(path: string, body?: unknown) => put<T>(on(path), body),
    del: <T,>(path: string) => del<T>(on(path)),
    key: (...k: unknown[]) => (cloud ? ["cloud", ...k] : k),
    // The address of a page that only the server has; undefined for one of this Cot.
    page: (path: string) => (cloud && url ? url + path : undefined),
  };
}

// Whether a server is connected, also while it does not answer.
export function useLinked() {
  const cloud = useCloud().data;
  return !!cloud?.url && cloud.state !== "none";
}

// Who the user is where this part of the page works.
export function useUser(of?: Side) {
  const at = useShared(of);
  const linked = useLinked();
  const here = useMe();
  const there = useQuery<User, ApiError>({ queryKey: ["cloud", "whoami"], queryFn: () => get<User>("/cloud/whoami"), enabled: at.cloud && linked, staleTime: 30000 });
  return at.cloud ? there : here;
}

export const thisComputer = /^Mac/.test(navigator.platform) ? "This Mac" : "This computer";

export const hostOf = (url: string) => url.replace(/^https?:\/\//, "").replace(/\/.*$/, "");

// --- the desktop app, which lets only the page of this computer do these

type Tauri = { invoke: <T>(cmd: string, args?: Record<string, unknown>) => Promise<T> };
const app = () => (window as unknown as { __TAURI_INTERNALS__?: Tauri }).__TAURI_INTERNALS__;

export const canPickFolder = () => !!app();
export const pickFolder = () => app()!.invoke<string | null>("pick_folder");
