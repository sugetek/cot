# Cot

Cot runs AI coding agents in isolated Linux sandboxes on your own machine, or across a pool of machines. You drive them from a web UI, a macOS desktop app or the CLI.

Each session gets its own container, cloned in seconds from a cached environment. Sessions are isolated from each other and from the host, pause when idle, and resume on your next message. Credentials stay private to each user.

## Documentation

- [Install and deploy](docs/install.md)
- [Features](docs/features.md)
- [Architecture](docs/architecture.md)
- [End-to-end tests](e2e/README.md)

## Development

Sandboxes need Linux. On macOS, run Cot in a Lima VM:

```bash
brew install lima              # plus Node 22+ for UI builds
scripts/dev-vm/dev-vm.sh up    # the first run takes about 10 minutes
open http://localhost:7780
```

After a code change, run `scripts/dev-vm/dev-vm.sh sync` to rebuild and restart.

```bash
make vet && make test && make test-dev
cd apps/web && npm run typecheck
```
