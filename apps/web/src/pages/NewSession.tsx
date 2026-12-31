import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useEffect, useState, type ReactNode } from "react";
import { Link, useLocation, useNavigate } from "react-router";
import { defaultEnvironment, installable, post, type AuthStatus, type Environment, type Harness, type HarnessOptions, type RepoPick, type Session } from "../lib/api";
import { canPickFolder, pickFolder, SideContext, thisComputer, useCloud, useCloudTrouble, useShared, type Side } from "../lib/cloud";
import { useDraft } from "../lib/draft";
import { useUIConfig } from "../lib/hooks";
import { useImages } from "../lib/images";
import { AttachButton, Attachments } from "../components/Attachments";
import { choosable, OptionSelects } from "../components/Options";
import { RepoPicker } from "../components/RepoPicker";
import { CloudIcon, LaptopIcon } from "../components/rows";
import { SharedLink } from "../components/SharedLink";
import { Button, cx, ErrorText, Inline, inputCls, pillSelectCls, quietPillCls, quietSelectCls, sendCls, SendIcon, Spinner } from "../components/ui";
import { tip } from "../lib/keys";
import { environmentLink } from "./Environments";
import { settingsLink } from "./Settings";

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

// The agent's own default comes first. It stays "" so that the agent decides,
// also when its settings change.
export function modeChoices(m: NonNullable<HarnessOptions[string]["modes"]>) {
  const usual = m.availableModes.find((x) => x.id === m.currentModeId);
  return [{ id: "", name: usual ? usual.name : "Default mode" }, ...m.availableModes.filter((x) => x !== usual)];
}

// Where a session of a local Cot starts.
function SidePicker({ side, onPick }: { side: Side; onPick: (s: Side) => void }) {
  const option = (v: Side, icon: ReactNode, label: string) => (
    <button type="button" role="radio" aria-checked={side === v} onClick={() => onPick(v)}
      className={cx("flex h-7 items-center gap-1.5 rounded-control px-2.5 text-label transition-colors duration-150", side === v ? "bg-selected text-ink" : "text-ink-soft hover:text-ink")}>
      {icon}{label}
    </button>
  );
  return (
    <div role="radiogroup" aria-label="Where to work" className="mx-1 flex w-fit gap-0.5 rounded-control p-0.5 shadow-hairline">
      {option("here", <LaptopIcon />, thisComputer)}
      {option("cloud", <CloudIcon />, "Cloud")}
    </div>
  );
}

// The home page: say what you want done; Cot prepares a private sandbox from
// the environment for it, and installs the agent there if needed.
export function NewSessionPage() {
  const qc = useQueryClient();
  const nav = useNavigate();
  const ui = useUIConfig();
  // A local Cot starts sessions here or, once connected, on the server.
  const both = !!ui.data?.local;
  const [side, setSide] = useState<Side>(remember.get("side") === "cloud" ? "cloud" : "here");
  const local = both && side === "here";
  const cloud = useCloud().data;
  const linked = !!cloud?.url;
  const unlinked = both && !local && !linked;
  const trouble = useCloudTrouble();
  const away = both && !local && !!trouble; // the server gives nothing to pick from
  const at = useShared(both ? side : "here");
  const asks = !ui.isLoading && !unlinked;
  const [folders] = useState(rememberedFolders);
  const [folder, setFolder] = useState(folders[0] ?? "");
  const [worktree, setWorktree] = useState(false);
  // "Open folder" of the desktop app comes here with one.
  const opened = (useLocation().state as { folder?: string } | null)?.folder;
  useEffect(() => { if (opened) { setSide("here"); setFolder(opened); } }, [opened]);
  const environments = useQuery({ queryKey: at.key("environments"), queryFn: () => at.get<Environment[]>("/environments"), enabled: asks });
  const harnesses = useQuery({ queryKey: at.key("harnesses"), queryFn: () => at.get<Harness[]>("/harnesses"), enabled: asks });
  const auth = useQuery({ queryKey: at.key("auth"), queryFn: () => at.get<AuthStatus[]>("/auth"), enabled: asks });
  const [prompt, setPrompt] = useDraft("new", "");
  const img = useImages();
  const [envPick, setEnv] = useState(remember.get("environment"));
  const [agentPick, setAgent] = useState(remember.get("agent"));

  const envs = (environments.data ?? []).map((t) => t.name);
  const env = envs.includes(envPick) ? envPick : envs.includes(defaultEnvironment) ? defaultEnvironment : envs[0];
  const agents = (harnesses.data ?? []).filter((h) => h.acp_command?.length);
  // On this computer, agents use the logins they already have.
  const connected = (h: Harness) => local || h.strategy !== "env_token" || h.optional || !!auth.data?.find((a) => a.id === h.id)?.connection;
  const agent = agents.find((h) => h.id === agentPick) ?? agents.find((h) => h.id === "claude") ?? agents.find(installable) ?? agents[0];

  const [repos, setRepos] = useState<RepoPick[]>([]);
  useEffect(() => { if (env) setRepos(rememberedRepos(env)); }, [env]);

  // The agent's options are known after its first session. Model and effort
  // start as last used; the permission mode does not.
  const known = useQuery({ queryKey: at.key("harness-options"), queryFn: () => at.get<HarnessOptions>("/harness-options"), staleTime: 0, enabled: asks });
  const options = agent && known.data?.[agent.id];
  const [config, setConfig] = useState<Record<string, string>>({});
  const [mode, setMode] = useState("");
  useEffect(() => { setConfig({}); setMode(""); }, [agent?.id, side]);

  const ready = asks && (local ? !!folder.trim() : !!env) && !!agent && connected(agent);

  const start = useMutation({
    mutationFn: () =>
      post<Session>(at.cloud ? "/cloud/sessions" : "/sessions", {
        ...(local ? { folder: folder.trim(), worktree } : { environment: env, repos }),
        harness: agent!.id,
        prompt: prompt.trim() || undefined,
        images: img.images,
        mode_id: mode || undefined,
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
      if (both) remember.set("side", side);
      qc.setQueryData(["session", s.id], s);
      qc.invalidateQueries({ queryKey: ["sessions"] });
      nav(`/sessions/${s.id}`);
    },
  });
  const submit = () => ready && !start.isPending && start.mutate();
  const agentOption = (h: Harness) => (
    <option key={h.id} value={h.id}>
      {h.display_name.replace(/ \(test agent, no AI\)$/, " (no AI)")}{connected(h) ? "" : " (not connected)"}
    </option>
  );

  if (ui.isLoading) return <div className="h-full p-7 text-ink-soft md:railless:pt-14"><Spinner /></div>;
  return (
    <SideContext.Provider value={at.cloud ? "cloud" : "here"}>
    <div className="h-full overflow-y-auto">
      <div data-tauri-drag-region className="mx-auto flex min-h-full max-w-2xl flex-col justify-center px-5 py-10 sm:px-7">
        <>
            <h1 className="mb-7 text-center text-display text-balance">What should the agent work on?</h1>
            <form
              className="space-y-3"
              onSubmit={(e) => {
                e.preventDefault();
                submit();
              }}
            >
              {both && <SidePicker side={side} onPick={setSide} />}
              {/* Of the side that is picked: the other one still works. */}
              {!unlinked && !away && <ErrorText error={environments.error ?? harnesses.error ?? auth.error} />}
              {/* Where it works: a folder, or the environment and the repositories. */}
              {local ? (
                <div className="space-y-1.5 px-1">
                  <label className="flex items-center gap-2 text-caption text-ink-soft">
                    Folder
                    <input className={inputCls} list="cot-folders" value={folder} onChange={(e) => setFolder(e.target.value)} placeholder="~/code/myapp" spellCheck={false} autoCapitalize="off" autoCorrect="off" />
                    {canPickFolder() && <Button type="button" size="sm" className="shrink-0" onClick={async () => { const f = await pickFolder(); if (f) setFolder(f); }}>Browse…</Button>}
                  </label>
                  <datalist id="cot-folders">{folders.map((f) => <option key={f} value={f} />)}</datalist>
                  <label className="flex items-center gap-2 text-caption">
                    <input type="checkbox" checked={worktree} onChange={(e) => setWorktree(e.target.checked)} />
                    <span>Work in a separate copy <span className="text-ink-soft">(a Git worktree from the last commit, on a new branch)</span></span>
                  </label>
                  <p className="text-caption text-ink-soft">The agent works on this computer without isolation: it can read your files and use your network.</p>
                </div>
              ) : unlinked ? (
                <p className="px-1 text-ink-soft">Sessions in the cloud run on your Cot server, also while this computer is off. <Link className="link" to={settingsLink("cloud")}>Connect your server</Link> first.</p>
              ) : away ? (
                <p className="px-1 text-warning-text">{trouble} <Link className="underline underline-offset-2" to={settingsLink("cloud")}>Open the cloud settings</Link></p>
              ) : <div className="relative flex flex-wrap items-center gap-x-3 gap-y-2 px-1">
                {envs.length > 1 && (
                  <label className="flex items-center gap-1.5 text-caption text-ink-soft">
                    Environment
                    <select className={cx(pillSelectCls, "text-label")} value={env ?? ""} onChange={(e) => setEnv(e.target.value)}>
                      {envs.map((t) => <option key={t}>{t}</option>)}
                    </select>
                  </label>
                )}
                {envs.length === 1 && env && <SharedLink to={environmentLink(env)} className="text-caption text-ink-soft hover:text-ink">Environment {env}</SharedLink>}
                <RepoPicker value={repos} onChange={setRepos} github={!!auth.data?.find((a) => a.id === "gh")?.connection} inRow />
              </div>}
              <div className="glass p-2 has-[textarea:focus-visible]:outline-1 has-[textarea:focus-visible]:-outline-offset-1 has-[textarea:focus-visible]:outline-ink-soft" {...img.drop}>
                <Attachments images={img.images} onRemove={img.remove} />
                <textarea
                  aria-label="First message"
                  className="min-h-24 w-full resize-none [field-sizing:content] max-h-[50vh] px-2 py-1.5 text-prose outline-none"
                  placeholder="Describe a task, or leave this empty to start with a blank session"
                  value={prompt}
                  autoFocus
                  disabled={start.isPending}
                  onChange={(e) => setPrompt(e.target.value)}
                  onKeyDown={(e) => {
                    if (e.key === "Enter" && !e.shiftKey && !e.nativeEvent.isComposing) {
                      e.preventDefault();
                      submit();
                    }
                  }}
                />
                <div className="flex items-end gap-2">
                  <div className="flex min-w-0 flex-1 flex-wrap items-center gap-1">
                    <AttachButton onFiles={img.add} />
                    {/* Who works and how: the agent, then its model and mode. */}
                    {agents.length > 0 && <select aria-label="Agent" className={quietSelectCls} value={agent?.id ?? ""} onChange={(e) => setAgent(e.target.value)}>
                      {agents.filter((h) => h.strategy !== "none").map(agentOption)}
                      {agents.some((h) => h.strategy === "none") && <optgroup label="For testing">{agents.filter((h) => h.strategy === "none").map(agentOption)}</optgroup>}
                    </select>}
                    {options && (
                      <OptionSelects
                        config={options.config}
                        values={config}
                        modes={options.modes && modeChoices(options.modes)}
                        mode={mode}
                        onConfig={(id, value) => setConfig((c) => ({ ...c, [id]: value }))}
                        onMode={setMode}
                      />
                    )}
                    {!options && known.isSuccess && agent && (
                      <span className={cx(quietPillCls, "text-ink-soft")}>Models load after you start the session.</span>
                    )}
                  </div>
                  <button type="submit" aria-label={start.isPending ? "Preparing…" : "Start session"} {...tip("Start session")} disabled={!ready || start.isPending}
                    className={sendCls}>{start.isPending ? <Spinner className="size-3.5" /> : <SendIcon />}</button>
                </div>
              </div>
              {agent && auth.isSuccess && !connected(agent) && (
                <p className="px-1 text-warning-text">
                  {agent.display_name} is not connected. <SharedLink className="underline underline-offset-2" to={settingsLink("credentials")}>Connect it</SharedLink> first.
                </p>
              )}
              {!local && agent?.strategy === "dir_mount_rw" && !auth.data?.find((a) => a.id === agent.id)?.connection && <p className="px-1 text-ink-soft">First time with {agent.display_name}? <Inline text={agent.login_hint ?? ""} /></p>}
              <ErrorText error={start.error ?? img.error} />
            </form>
        </>
      </div>
    </div>
    </SideContext.Provider>
  );
}
