const { invoke } = window.__TAURI_INTERNALS__;
const form = document.querySelector("form");
const input = document.querySelector("#server");
const submit = form.querySelector("button");
const error = document.querySelector("#error");
const saved = document.querySelector("#saved");
const here = document.querySelector("#here");
const mac = here.querySelector("button");

function fail(e) {
  error.textContent = String(e);
  error.hidden = false;
}

// Runs a command that leaves this page if it works.
async function go(button, busy, command, args) {
  const text = button.textContent;
  error.hidden = true;
  submit.disabled = mac.disabled = true;
  button.textContent = busy;
  try {
    await invoke(command, args);
  } catch (e) {
    fail(e);
    submit.disabled = mac.disabled = false;
    button.textContent = text;
  }
}

function connect(server) {
  input.value = server.replace(/\/$/, "");
  return go(submit, "Connecting…", "connect", { server });
}

const local = () => go(mac, "Starting…", "connect_local");

function button(text, label, run) {
  const b = document.createElement("button");
  b.type = "button";
  b.textContent = text;
  if (label) b.ariaLabel = label;
  b.onclick = run;
  return b;
}

function list(servers) {
  saved.hidden = servers.length === 0;
  saved.querySelector("ul").replaceChildren(...servers.map((s) => {
    const li = document.createElement("li");
    const name = s.replace(/\/$/, "");
    li.append(button(name, "", () => connect(s)), button("Remove", `Remove ${name}`, async () => list((await invoke("forget", { server: s })).servers)));
    return li;
  }));
}

mac.onclick = local;
form.onsubmit = (e) => { e.preventDefault(); connect(input.value); };

// This Mac's Cot also shows the sessions of a server, so there is nothing to
// choose: only if it does not start, or the app has none, a server's own page
// will do.
const main = document.querySelector("main");
const failed = new URLSearchParams(location.hash.slice(1)).get("error");
if (failed) fail(failed);
invoke("servers").then((c) => {
  list(c.servers);
  here.hidden = !c.here;
  if (c.here && !location.hash) {
    local().then(() => main.classList.toggle("starting", error.hidden));
    return;
  }
  main.classList.remove("starting");
  if (c.servers[0] && !location.hash) connect(c.servers[0]);
});
