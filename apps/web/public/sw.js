// Cot's service worker: it makes the app installable and shows a page that
// says what to check when Cot cannot be reached. Everything else goes to the
// network as usual, so the app is never stale. It also shows the alerts that
// come from the server while the app is closed.
const OFFLINE = "/offline.html";
const CACHE = "cot-offline-1";

self.addEventListener("install", (e) => {
  e.waitUntil(caches.open(CACHE).then((c) => c.add(OFFLINE)).then(() => self.skipWaiting()));
});

self.addEventListener("activate", (e) => {
  e.waitUntil(
    caches.keys()
      .then((keys) => Promise.all(keys.filter((k) => k !== CACHE).map((k) => caches.delete(k))))
      .then(() => self.clients.claim()),
  );
});

self.addEventListener("fetch", (e) => {
  if (e.request.mode !== "navigate") return;
  e.respondWith(fetch(e.request).catch(() => caches.match(OFFLINE)));
});

// Whether the user has this page in front of them.
const looking = async (path) => {
  const pages = await self.clients.matchAll({ type: "window" });
  const answers = await Promise.all(pages.filter((p) => p.visibilityState === "visible").map((p) => new Promise((done) => {
    const { port1, port2 } = new MessageChannel();
    port1.onmessage = (e) => done(e.data === true);
    setTimeout(done, 1000, false);
    p.postMessage({ looking: path }, [port2]);
  })));
  return answers.includes(true);
};

// An alert from the server (internal/service/push.go).
self.addEventListener("push", (e) => {
  const m = e.data?.json();
  if (!m?.title) return;
  e.waitUntil((async () => {
    if (!m.always && (await looking(m.path))) return;
    // The open app may have shown the same one already: then no second sound.
    const shown = await self.registration.getNotifications({ tag: m.tag });
    await self.registration.showNotification(m.title, {
      body: m.body, tag: m.tag, icon: "/icon-192.png", data: { path: m.path },
      renotify: !shown.some((n) => n.body === m.body),
    });
  })());
});

// A tap on a notification shows its page, in the open app if there is one.
self.addEventListener("notificationclick", (e) => {
  e.notification.close();
  const path = e.notification.data?.path ?? "/";
  e.waitUntil(
    self.clients.matchAll({ type: "window" }).then(async ([app]) => {
      if (!app) return self.clients.openWindow(path);
      await app.focus();
      app.postMessage({ open: path });
    }),
  );
});
