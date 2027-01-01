import { Component, type ReactNode } from "react";
import { Button } from "./ui";

// An error while drawing takes the whole page down with it. Say so, and offer
// a way on, instead of leaving a blank window.
export class Recover extends Component<{ children: ReactNode }, { error?: Error }> {
  state: { error?: Error } = {};

  static getDerivedStateFromError(error: unknown) {
    return { error: error instanceof Error ? error : new Error(String(error)) };
  }

  render() {
    const { error } = this.state;
    if (!error) return this.props.children;
    return (
      <div role="alert" className="flex h-full flex-col items-center justify-center gap-4 p-6 text-center">
        <p className="max-w-md">This page stopped working. <span className="text-ink-soft">Your sessions keep running. Reload to go on.</span></p>
        <p className="max-w-md font-mono text-code-small text-ink-soft [overflow-wrap:anywhere]">{error.message}</p>
        <div className="flex gap-2">
          <Button onClick={() => location.assign("/")}>Go to the start page</Button>
          <Button variant="primary" onClick={() => location.reload()}>Reload</Button>
        </div>
      </div>
    );
  }
}
