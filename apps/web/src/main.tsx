import { StrictMode } from "react";
import { createRoot } from "react-dom/client";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { BrowserRouter } from "react-router";
import { ApiError } from "./lib/api";
import { App } from "./App";
import { Recover } from "./components/Recover";
import { ToastProvider } from "./components/ui";
import "./index.css";

// Why the server gave no answer is news at once; those that poll ask again anyway.
const again = (n: number, e: Error) => n < 1 && !(e instanceof ApiError && e.code?.startsWith("cloud_"));

const qc = new QueryClient({
  defaultOptions: { queries: { retry: again, refetchOnWindowFocus: true, staleTime: 2000 } },
});

createRoot(document.getElementById("root")!).render(
  <StrictMode>
    <QueryClientProvider client={qc}>
      <BrowserRouter>
        <ToastProvider>
          <Recover>
            <App />
          </Recover>
        </ToastProvider>
      </BrowserRouter>
    </QueryClientProvider>
  </StrictMode>,
);

// The service worker makes Cot installable on a phone and says what to check
// when it cannot be reached. Browsers allow it on HTTPS and localhost only.
if ("serviceWorker" in navigator && window.isSecureContext) {
  navigator.serviceWorker.register("/sw.js").catch(() => {});
}
