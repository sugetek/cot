import { useQuery } from "@tanstack/react-query";
import { get, type MachineStorage, type StorageWarning } from "./api";
import { useLocal, useShared } from "./cloud";

export function useStorage() {
  const shared = useShared();
  return useQuery({ queryKey: shared.key("storage"), queryFn: () => shared.get<MachineStorage[]>("/storage"), refetchInterval: 30_000 });
}

// The machine that runs out of storage, if the user should know.
export function useStorageWarning() {
  const local = useLocal();
  const q = useQuery({ queryKey: ["storage-warning"], queryFn: () => get<StorageWarning>("/storage/warning"), refetchInterval: 60_000, enabled: !local });
  return q.data && q.data.state !== "ok" ? q.data : undefined;
}

// As in df -h: 1 GB is 1024 MB.
export function bytes(n: number) {
  const gb = n / 2 ** 30;
  return gb >= 9.95 ? `${Math.round(gb)} GB` : gb >= 0.995 ? `${gb.toFixed(1)} GB` : `${Math.max(1, Math.round(n / 2 ** 20))} MB`;
}
