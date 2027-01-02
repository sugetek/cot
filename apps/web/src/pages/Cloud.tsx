import { useMutation, useQueryClient } from "@tanstack/react-query";
import { useEffect, useState, type FormEvent, type ReactNode } from "react";
import { api, del, post } from "../lib/api";
import { hostOf, useCloud, type CloudStatus } from "../lib/cloud";
import { Button, Card, cx, ErrorText, Field, inputCls, Page, Spinner, textLinkCls } from "../components/ui";

// Settings of a local Cot: the server that its sessions can continue on.
export function CloudPage({ up }: { up?: ReactNode }) {
  const qc = useQueryClient();
  const q = useCloud();
  const [url, setURL] = useState("");
  const [waiting, setWaiting] = useState<CloudStatus | null>(null); // for the browser
  const [failed, setFailed] = useState<unknown>(null);
  const done = (st: CloudStatus) => {
    setWaiting(null);
    qc.setQueryData(["cloud"], st);
    qc.invalidateQueries({ queryKey: ["cloud"] });
    qc.invalidateQueries({ queryKey: ["sessions"] });
  };
  const connect = useMutation({
    mutationFn: (url: string) => api<CloudStatus>("PUT", "/local/cloud", { url }),
    onMutate: () => setFailed(null),
    onSuccess: (st) => {
      if (st.state !== "signin") return done(st);
      setWaiting(st);
      window.open(st.sign_in_url, "_blank", "noopener"); // the app opens it in the browser
    },
  });
  const disconnect = useMutation({ mutationFn: () => del("/local/cloud"), onSuccess: () => { setURL(""); qc.removeQueries({ queryKey: ["sessions", "cloud"] }); qc.removeQueries({ queryKey: ["cloud"], predicate: (q) => q.queryKey.length > 1 }); qc.invalidateQueries({ queryKey: ["cloud"] }); } });

  useEffect(() => {
    if (!waiting) return;
    let live = true;
    (async () => {
      while (live) {
        await new Promise((r) => setTimeout(r, 2000));
        if (!live) return;
        try {
          const st = await post<CloudStatus>("/local/cloud/poll");
          if (live && st.state !== "signin") return done(st);
        } catch (e) {
          if (live) { setFailed(e); setWaiting(null); }
          return;
        }
      }
    })();
    return () => { live = false; };
  }, [waiting]); // eslint-disable-line react-hooks/exhaustive-deps

  const st = q.data;
  const linked = !!st?.url && !waiting;
  const submit = (e: FormEvent) => { e.preventDefault(); connect.mutate(url || st?.known[0] || ""); };
  return (
    <Page title="Cloud" up={up} subtitle="Use your Cot server's sessions here, and move sessions between the two.">
      <div className="space-y-4">
        <ErrorText error={q.error ?? failed ?? connect.error ?? disconnect.error} />
        {q.isLoading ? <Spinner /> : waiting ? (
          <Card className="space-y-4 p-4">
            <p>Finish signing in to {hostOf(waiting.url!)} in your browser. Check that it shows this code:</p>
            <div className="font-mono text-display tracking-wider">{waiting.code}</div>
            <p className="text-ink-soft">The browser did not open? <a className={textLinkCls} href={waiting.sign_in_url} target="_blank" rel="noreferrer">Open the sign-in page</a>.</p>
            <Button size="sm" onClick={() => setWaiting(null)}>Cancel</Button>
          </Card>
        ) : linked ? (
          <Card className="flex flex-wrap items-center gap-3 px-4 py-3.5">
            <div className="min-w-0 flex-1 basis-60">
              <div className="text-label break-all">{hostOf(st!.url!)}</div>
              <p className="mt-0.5 text-caption text-ink-soft">
                {st!.state === "ready" ? `Connected as ${st!.user}` : st!.state === "signin" ? "Your sign-in has ended." : st!.error}
              </p>
              {st!.outdated && <p className="mt-1 text-caption text-warning-text">{st!.outdated === "server" ? "The server runs an older Cot. Update it, or some things may not work." : "This computer runs an older Cot. Update the app, or some things may not work."}</p>}
            </div>
            {st!.state !== "ready" && <Button size="sm" variant="primary" busy={connect.isPending} onClick={() => connect.mutate(st!.url!)}>{st!.state === "signin" ? "Sign in" : "Try again"}</Button>}
            <a href={st!.url} target="_blank" rel="noreferrer" className={cx(textLinkCls, "text-label")}>Open in browser</a>
            <Button size="sm" busy={disconnect.isPending} onClick={() => disconnect.mutate()}>Disconnect</Button>
          </Card>
        ) : (
          <Card className="p-4">
            <form className="space-y-4" onSubmit={submit}>
              <Field label="Address of your Cot server" hint="The address you open in a browser.">
                <input className={inputCls} list="cot-servers" value={url} placeholder={st?.known[0] ?? "https://cot.example.com"} spellCheck={false} autoCapitalize="off" autoCorrect="off" onChange={(e) => setURL(e.target.value)} />
              </Field>
              <datalist id="cot-servers">{st?.known.map((k) => <option key={k} value={k} />)}</datalist>
              <Button type="submit" variant="primary" busy={connect.isPending} disabled={!url.trim() && !st?.known.length}>Connect</Button>
            </form>
          </Card>
        )}
      </div>
    </Page>
  );
}
