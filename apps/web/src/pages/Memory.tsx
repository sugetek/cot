import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import type { MemoryState } from "../lib/api";
import { useShared } from "../lib/cloud";
import { MemoryEditor, MemorySwitch } from "../components/Memory";
import { Card, LoadError, Page, Spinner, useToast } from "../components/ui";

export function MemoryPage() {
  const shared = useShared();
  const qc = useQueryClient();
  const toast = useToast();
  const q = useQuery({ queryKey: shared.key("memory"), queryFn: () => shared.get<MemoryState>("/memory") });
  const turn = useMutation({
    mutationFn: async (to: { on?: boolean; learning?: boolean }) => {
      await shared.put("/memory", to);
      await qc.invalidateQueries({ queryKey: shared.key("memory") });
    },
    onError: (e) => toast((e as Error).message, "error"),
  });
  const to = turn.isPending ? turn.variables : {};
  const on = to.on ?? !!q.data?.on;
  const learning = to.learning ?? q.data?.learning === "on";
  return (
    <Page title="Memory" subtitle="What your agents know in every new session. Only you can see it.">
      <div className="space-y-2.5">
        {q.isLoading && <Spinner />}
        <LoadError what="Your memory" error={q.data ? undefined : q.error} retry={q.refetch} />
        {q.data && (
          <>
            <Card className="divide-y divide-line px-4">
              <MemorySwitch label="Use memory" on={on} disabled={turn.isPending} onChange={(on) => turn.mutate({ on })}
                hint="Say “remember that…” in a session to add to it." />
              {on && q.data.learning && (
                <MemorySwitch label="Learn from your sessions" on={learning} disabled={turn.isPending} onChange={(learning) => turn.mutate({ learning })}
                  hint="Agents save useful facts from your sessions. Uses some of your plan." />
              )}
            </Card>
            <Card className="p-4"><MemoryEditor memory={q.data} /></Card>
          </>
        )}
      </div>
    </Page>
  );
}
