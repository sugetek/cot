import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useEffect, useState } from "react";
import { useLocation, useNavigate } from "react-router";
import { choosable } from "../components/Options";
import { defaultEnvironment, installable, isCloud, post, type AuthStatus, type Environment, type Harness, type HarnessOptions, type RepoPick, type Session } from "./api";
import { useCloud, useCloudTrouble, useShared, type Side } from "./cloud";
import { useDraft } from "./draft";
import { useUIConfig } from "./hooks";
import { askMode, lastMode, rememberMode, useModes } from "./modes";
import { attached, useAttachments } from "./attachments";

// Starting a session: what can be picked, what was picked last time, and the
// request itself. Layouts only draw it.

const remember = {
  get: (k: string) => localStorage.getItem(`cot.${k}`) ?? "",
  set: (k: string, v: string) => localStorage.setItem(`cot.${k}`, v),
};

function rememberedRepos(env: string): RepoPick[] {
  try {
    const v = JSON.parse(remember.get(`repos.${env}`) || "[]");
    return Array.isArray(v) ? v : [];
  } catch {
    return [];
  }
}

// The folders of earlier local sessions, the last one first.
function rememberedFolders(): string[] {
  try {
    const v = JSON.parse(remember.get("folders") || "[]");
    return Array.isArray(v) ? v.filter((x) => typeof x === "string") : [];
  } catch {
    return [];
  }
}

// Another session like one there is, to change before it starts.
export type Again = { side: Side; environment: string; repos: RepoPick[]; harness: string; config?: Record<string, string>; mode?: string; prompt?: string; folder?: string };
export const againOf = (s: Session, prompt?: string): Again => ({
  side: isCloud(s.id) ? "cloud" : "here", environment: s.environment, repos: (s.repos ?? []).map((repo) => ({ repo })), harness: s.harness,
  config: s.config && Object.fromEntries(choosable(s.config).map((o) => [o.id, o.currentValue])), mode: s.mode_id, prompt, folder: s.folder,
});

export type NewSession = ReturnType<typeof useNewSession>;

export function useNewSession() {
  const qc = useQueryClient();
  const nav = useNavigate();
  const ui = useUIConfig();
  const given = useLocation().state as { folder?: string; again?: Again } | null;
  const again = given?.again;
  // A local Cot starts sessions here or, once connected, on the server.
  const both = !!ui.data?.local;
  const [side, setSide] = useState<Side>(again?.side ?? (remember.get("side") === "cloud" ? "cloud" : "here"));
  const local = both && side === "here";
  const cloud = useCloud().data;
  const linked = !!cloud?.url;
  const unlinked = both && !local && !linked;
  const trouble = useCloudTrouble();
  const away = both && !local && !!trouble; // the server gives nothing to pick from
  const at = useShared(both ? side : "here");
  const asks = !ui.isLoading && !unlinked;
  const [folders] = useState(rememberedFolders);
  const [folder, setFolder] = useState(again?.folder ?? folders[0] ?? "");
  const [worktree, setWorktree] = useState(false);
  // "Open folder" of the desktop app comes here with one.
  const opened = given?.folder;
  useEffect(() => { if (opened) { setSide("here"); setFolder(opened); } }, [opened]);
  const environments = useQuery({ queryKey: at.key("environments"), queryFn: () => at.get<Environment[]>("/environments"), enabled: asks });
  const harnesses = useQuery({ queryKey: at.key("harnesses"), queryFn: () => at.get<Harness[]>("/harnesses"), enabled: asks });
  const auth = useQuery({ queryKey: at.key("auth"), queryFn: () => at.get<AuthStatus[]>("/auth"), enabled: asks });
  const [prompt, setPrompt] = useDraft("new", "");
  const att = useAttachments();
  const [envPick, setEnv] = useState(again?.environment ?? remember.get("environment"));
  const [agentPick, setAgent] = useState(again?.harness ?? remember.get("agent"));

  const envs = (environments.data ?? []).map((t) => t.name);
  const env = envs.includes(envPick) ? envPick : envs.includes(defaultEnvironment) ? defaultEnvironment : envs[0];
  const agents = (harnesses.data ?? []).filter((h) => h.acp_command?.length);
  // On this computer, agents use the logins they already have.
  const connected = (h: Harness) => local || h.strategy !== "env_token" || h.optional || !!auth.data?.find((a) => a.id === h.id)?.connection;
  const agent = agents.find((h) => h.id === agentPick) ?? agents.find((h) => h.id === "claude") ?? agents.find(installable) ?? agents[0];

  const [repos, setRepos] = useState<RepoPick[]>([]);
  useEffect(() => {
    if (env) setRepos(again && (env === again.environment || !envs.includes(again.environment)) ? again.repos : rememberedRepos(env));
  }, [env, again]); // eslint-disable-line react-hooks/exhaustive-deps
  useEffect(() => { if (again?.prompt) setPrompt(again.prompt); }, [again]); // eslint-disable-line react-hooks/exhaustive-deps

  // The agent's options are known after its first session. They and
  // the permission mode start as last used.
  const known = useQuery({ queryKey: at.key("harness-options"), queryFn: () => at.get<HarnessOptions>("/harness-options"), staleTime: 0, enabled: asks });
  const options = agent && known.data?.[agent.id];
  const [config, setConfig] = useState<Record<string, string>>({});
  const [modePick, setMode] = useState(askMode);
  const modes = useModes(agent?.id, options?.modes?.availableModes, at.cloud ? "cloud" : "here");
  useEffect(() => {
    const same = again && agent?.id === again.harness;
    setConfig(same ? again.config ?? {} : {});
  }, [agent?.id, side, again]);
  useEffect(() => setMode(again?.mode ?? lastMode(at.cloud ? "cloud" : "here")), [at.cloud, again]);
  // Not every agent has every mode; the pick stays for one that does.
  const mode = modes.some((m) => m.id === modePick && !m.off) ? modePick : askMode;

  const ready = asks && (local ? !!folder.trim() : !!env) && !!agent && connected(agent);

  const start = useMutation({
    mutationFn: () =>
      post<Session>(at.cloud ? "/cloud/sessions" : "/sessions", {
        ...(local ? { folder: folder.trim(), worktree } : { environment: env, repos }),
        harness: agent!.id,
        prompt: prompt.trim() || undefined,
        ...attached(att.list),
        mode_id: mode,
        config: Object.fromEntries(choosable(options?.config).map((o) => [o.id, config[o.id] ?? o.currentValue])),
      }),
    onSuccess: (s) => {
      setPrompt("");
      if (local) {
        const f = worktree ? folder.trim() : s.folder ?? folder.trim();
        remember.set("folders", JSON.stringify([f, ...folders.filter((x) => x !== f)].slice(0, 10)));
      } else {
        remember.set("environment", env!);
        remember.set(`repos.${env}`, JSON.stringify(repos));
      }
      remember.set("agent", agent!.id);
      rememberMode(modePick, at.cloud ? "cloud" : "here");
      if (both) remember.set("side", side);
      qc.setQueryData(["session", s.id], s);
      qc.invalidateQueries({ queryKey: ["sessions"] });
      nav(`/sessions/${s.id}`);
    },
  });
  // The start was refused for want of storage, perhaps: then the page says so.
  useEffect(() => { if (start.error) qc.invalidateQueries({ queryKey: ["storage-warning"] }); }, [start.error, qc]);
  const submit = () => ready && !start.isPending && start.mutate();

  return {
    loading: ui.isLoading, both, side, setSide, local, unlinked, away, trouble, at,
    folders, folder, setFolder, worktree, setWorktree,
    envs, env, setEnv, repos, setRepos,
    agents, agent, setAgent, connected, signedIn: auth.isSuccess, github: !!auth.data?.find((a) => a.id === "gh")?.connection, hasLogin: (id: string) => !!auth.data?.find((a) => a.id === id)?.connection,
    options, optionsKnown: known.isSuccess, config, setConfig, modes, mode, setMode,
    prompt, setPrompt, att, ready, start, submit,
    error: environments.error ?? harnesses.error ?? auth.error,
  };
}
