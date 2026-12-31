import type { ComponentProps } from "react";
import { Link } from "react-router";
import { useShared } from "../lib/cloud";

// A link to a page that a cloud session shares with others there, such as its
// environment. This computer's Cot does not have that page: it opens on the
// server, in the browser.
export function SharedLink({ to, ...rest }: Omit<ComponentProps<typeof Link>, "to"> & { to: string }) {
  const { page } = useShared();
  const url = page(to);
  return url ? <a href={url} target="_blank" rel="noreferrer" {...rest} /> : <Link to={to} {...rest} />;
}
