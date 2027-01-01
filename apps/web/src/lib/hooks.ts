import { useQuery } from "@tanstack/react-query";
import { ApiError, get, type User } from "./api";

export function useMe() {
  return useQuery<User, ApiError>({ queryKey: ["whoami"], queryFn: () => get<User>("/whoami"), retry: false, staleTime: 30000,
    // Until it answers the first time.
    refetchInterval: (q) => (q.state.error && !q.state.data && ![401, 403].includes(q.state.error.status) ? 3000 : false) });
}

export function useUIConfig() {
  return useQuery<{ dev: boolean; local?: boolean }>({
    queryKey: ["ui-config"],
    queryFn: async () => (await fetch("/ui-config.json")).json(),
    staleTime: Infinity,
  });
}
