# Progress

## Current position

- Milestone: M1 (walking skeleton). Plan approved, lab done, slices 1 and 2 done. Slice 3:
  - 3a (2026-11-06): the claim loop (SHOW ME, with a walkthrough);
  - 3b (2026-11-07): the build engine: check out one commit, build and push it with buildkitd; buildkitd and the registry run in Compose;
  - 2026-11-07, between 3b and 3c: a documentation pass (you asked): `docs/codebase-map.md`, `README.md`, docstrings everywhere;
  - 3c-1 (2026-11-08): the runner's API client and its log upload;
  - 2026-11-08, between 3c-1 and 3c-2: seed data moved out of the migrations (you asked);
  - 3c-2 (2026-11-14): the executor, the `cfnode` program and its container, `make register` and Gitea. A commit pushed to Gitea now builds end to end;
  - slice 4, the deployer and app routes, in three parts: 4a (2026-11-21) deployments in the API: a succeeded build creates one, a node reads it, its deployer's report makes it live; 4b, the deployer, in two commits (2026-11-21): 4b-1 its Docker client, 4b-2 the deployer loop; 4c (2026-11-25), Nginx routes and the deployer in Compose. Slice 4 is done: a push to Gitea answers at `http://<slug>.cloudforge.localhost:8080`;
  - 2026-12-02, after slice 4: a Next.js app in `demo/nextjs/` (you asked). It builds and runs on the M1 platform unchanged;
  - slice 5: next.
- M0: done 2026-11-06 (gates, lab, `docs/learning-log.md`). Its explain-back was skipped; the questions stay in the lab sheet.
- Gate A (research): approved 2026-11-05. Report: `docs/research/gate-a.md`.
- Gate B (architecture): approved 2026-11-06, all 3 parts. The part 3 amendments to earlier documents are applied.
  - Part 1: `docs/architecture/overview.md`, ADR-0001 to ADR-0005.
  - Part 2: `docs/architecture/data-model.md`, `state-machines.md`, `failures-and-targets.md`, ADR-0006, ADR-0007.
  - Part 3: ADR-0008 to ADR-0013, `docs/threat-model.md`, `docs/milestone-plan.md`.
- Gate C (technical design): approved 2026-11-06, all 3 parts.
  - **Part 1, schema:** approved 2026-11-06. Now `control-plane/migrations/0001_initial.sql`, checked by `docs/architecture/schema-check.sql`. Its refinements are applied to `data-model.md`.
  - **Part 2, API contracts**, delivered in pieces:
    - **2a, runner API:** approved 2026-11-06. `contracts/v1.yaml`.
    - **2b, deployer API:** approved 2026-11-06. Same file.
    - **2c, dashboard API and auth:** approved 2026-11-06. `docs/adr/0015-dashboard-auth.md`, `docs/api/dashboard.md`.
  - **Part 3, repo skeleton and local setup:** approved 2026-11-06. `docs/operations/local-setup.md`.
- ADR-0014 accepted 2026-11-06: no ORM. The control plane uses psycopg 3 and plain SQL migrations.
- M0 internals lab: `docs/labs/m0-container-by-hand.md`, short version (15 min, one terminal). Run by you 2026-11-06. The first sheet (45 min, two terminals) felt awkward, so it was replaced.
- Application code starts in M1, after the M1 design talk and your "go" (spec 21).
- Working rules added 2026-11-06:
  - aim for at most 500 added or changed lines per delivery, for every change; go over only when splitting hurts understanding, and say why;
  - clean code, SOLID, DRY, KISS and YAGNI, strictly.
- Working rule added 2026-11-08 (you): comparisons come from established engineering patterns and well-known open-source projects, not from Odoo.
- Working rule added 2026-11-07: the documentation and explanation standard in CLAUDE.md. Big picture first; what, why and how; docstrings in every language; `docs/codebase-map.md` kept current.

## Decisions made

- 2026-11-05: Stack profile A (Python/FastAPI control plane, Go runner, React dashboard, no Redis at first).
- 2026-11-05: Host = this machine for all labs: Ubuntu 22.04, kernel 6.8, cgroup v2, rootful Docker 29.9, 8 CPUs, 15.7 GB RAM, 32 GB swap, KVM usable.
  - `sudo` is allowed for labs.
  - Rootless Docker may be installed side by side later.
- 2026-11-05: GitHub integration via a GitHub App. Tunnel: smee.io. Confirmed by ADR-0011.
- 2026-11-05: M9 nodes = this host (node 1) + one local VM (node 2, 2-3 GB RAM). VM tool chosen at M9.
- 2026-11-05: Time budget 6 h/week.
- 2026-11-05: Gate B part 1 approved. ADR-0001 to ADR-0005 accepted.
- 2026-11-06: Gate B part 2 approved. Data model, state machines, failure scenarios and targets, ADR-0006 and ADR-0007 accepted.
- 2026-11-06: Gate B part 3 approved:
  - **Build:** one BuildKit solve per attempt, steps read from vertex names, tests as a stage forced in by a marker file, image tag `<sha12>-b<build>-a<attempt>` (ADR-0008).
  - **BuildKit:** one rootless buildkitd per runner, reached through a Unix socket. Runners belong to one organization and one pool. Registry: htpasswd in M1, job-scoped tokens in M8 (ADR-0009).
  - **Routing:** Nginx with a generated `map` plus reload, one Docker network per environment, mkcert in M8 (ADR-0010).
  - **GitHub:** a GitHub App registered through the manifest flow, preview URL in the commit status, smee with verification always on (ADR-0011).
  - **Isolation and branches:**
    - hardened app containers;
    - internet egress allowed, private ranges blocked in M8 (ADR-0012);
    - development branches build and test but don't deploy;
    - fork PRs run nothing before a per-SHA approval, which never unlocks secrets (ADR-0013).
  - **Plan:** 225 h over 42 weeks (`docs/milestone-plan.md`).
- 2026-11-06: Gate C part 1 approved:
  - the schema in SQL, with text + CHECK instead of enum types and no cascading deletes;
  - a migration role that owns the tables, and the app role `cloudforge_app`.
- 2026-11-06: Gate C parts 2a and 2b approved: the node API contract (`contracts/v1.yaml`).
  - Job calls go to `/v1/jobs/{id}/attempts/{n}/...` with the attempt's token. The claim carries lease timings, limits and the image name.
  - The deployer uses `/v1/nodes/me/...`. It reconciles on every poll and probes health every 2 s: healthy after 3 good answers, failed if not healthy within 120 s.
  - Observed reports carry `routed_deployment_ids` and `proxy_error`. Errors use FastAPI's default `{"detail"}` body.
- 2026-11-06: Gate C part 3 approved, which completes Gate C:
  - spec 18's layout, with `cfnode/` for the one Go binary;
  - everything in Compose except the host's Docker daemon;
  - networks cf-control, cf-edge, cf-build and cf-env-`<id>`;
  - the deployer on the host network; one registry with a push name and a pull name; Gitea from M1.
- 2026-11-06: Gate C part 2c approved (ADR-0015, `docs/api/dashboard.md`):
  - the dashboard is on its own site, `cloudforge-console.localhost`;
  - server-side sessions in a `SameSite=Strict` host-only cookie; writes need `Sec-Fetch-Site: same-origin` or a matching `Origin`;
  - passwords hashed with standard-library scrypt; API tokens as Bearer;
  - out-of-tenant rows answer 404; a Gitea webhook secret is optional until M3.
  - Amendments applied: ADR-0010 (dashboard host), ADR-0006 (log path by build id), threat model (threats 5, 6 and 31).
- 2026-11-06: ADR-0014 accepted:
  - no ORM: psycopg 3 and `psycopg_pool`, with plain SQL migration files and a small runner;
  - this replaces SQLAlchemy and Alembic from spec 4 (ADR-0001 amended);
  - the reason is cost, not capability: SQLAlchemy can do almost everything we need.

- 2026-11-06: M1 plan approved ("go" = your example `1a 2yes 3yes`):
  - the deployer drives Docker with stdlib HTTP over the socket; no SDK, no CLI;
  - the worker container starts in M2;
  - `git init` done. I commit each verified delivery; you review with `git show` ("commit always", 2026-11-06).
- 2026-11-06: M1 lab checks `[RAN]` (`docs/operations/local-setup.md`). buildkitd runs as uid 61000 from a derived image (ADR-0009 amended); new threat 32.

- 2026-11-06: M1 slice 1 (skeleton, PostgreSQL, migrations, `GET /healthz`):
  - the API is async (SSE in M4 keeps many idle connections); one image serves migrate and api;
  - port 8080 by default, because Apache holds 80 on this host (ADR-0015 amended);
  - the migration ledger lives in schema `migration`, out of the app role's reach (ADR-0014 amended);
  - secrets: folder 0700, files 0444; a third password for PostgreSQL's superuser.

- 2026-11-06: M1 slice 2a (dashboard API for M1: repositories, projects, builds):
  - the schema's constraints validate input; their errors become 422 (constraint name in `msg`) or 409;
  - rows are dataclasses that FastAPI also returns as responses (ADR-0014); requests are Pydantic models;
  - pooled connections are in autocommit mode; several writes go inside an explicit transaction.

- 2026-11-06: `postman/cloudforge.postman_collection.json` (you asked): the M1 dashboard calls plus expected errors.
  Any request works alone (a collection script creates the demo data it needs). Newman: each request alone and the full run pass. It changes with every endpoint.

- 2026-11-06: M1 slice 2b (runner tokens, register, claim):
  - `POST /api/orgs/{org}/runner-tokens` moved from M4 to M1: one runner, valid 1 hour;
  - tokens and credentials are 256 random bits, stored as SHA-256; the plaintext never reaches the database;
  - a claim honours organization, trust = pool, labels and capacity (ADR-0003 rule 2, ADR-0009).
- 2026-11-06: M1 slice 3, part 1 (YOU BUILD IT setup):
  - Go module `cloudforge/cfnode`. The interface is `Loop(ctx, Config, Claimer, Executor)`. The stub returns `errors.ErrUnsupported`, so the tests skip.
  - 6 acceptance tests on `testing/synctest` (fake clock). My private version passes; 5 broken versions each fail the test of the rule they break.
  - Go tests run on the host's Go 1.26 (`make test-go`), not in an image.
- 2026-11-06: no `Co-Authored-By` lines for Claude in commits (your rule). The first 8 commits had one until 2026-12-03, when you asked: a history rewrite removed them. Every commit id changed; files, authors and dates did not.
- 2026-11-06: the claim is one transaction, from the credential check to the commit, with the runner's row locked (`FOR NO KEY UPDATE`).
- 2026-11-06: claim loop, YOU BUILD IT: you chose SHOW ME plus a walkthrough (you are new to Go). It is in `loop.go`, and the walkthrough is in its task sheet. Your first Go to write is M6's deployer loop, taught step by step.
- 2026-11-07: M1 slice 3b (build engine, `cfnode/internal/build`):
  - the BuildKit Go client v0.34.2, the same version as buildkitd. It needs Go 1.26.8, which `go` fetched by itself;
  - the build session holds only our registry's account and no token authority, so buildkitd fetches registry tokens itself (threat 32, `[RAN]` both ways);
  - a `root_dir` that a symlink leads out of the checkout is refused: otherwise a hostile repository could build the runner's own files into its image;
  - build output is BuildKit's plain progress text; per-step logs come in M5;
  - `make test` also runs the BuildKit test, in a container with no network beside buildkitd.
- 2026-11-08: data kinds (you asked, ADR-0014 amended). Migrations hold the schema and reference data. Seeds (`control-plane/seeds/`, applied after the migrations on every start) hold what every installation needs. Demo data goes through the API, in development only. GitLab does the same (`db/fixtures/production` and `development`). `0002_default_organization.sql` became the first seed; deleting an applied migration was a one-time exception, safe because no production database exists.
- 2026-11-08: M1 slice 3c-1, split from 3c to stay under the 500-line cap:
  - `api.Client`: one POST helper. A refusal wraps `ErrUnauthorized` (401), `ErrFenced` (409) or `ErrRejected` (another 4xx); any other error is temporary;
  - empty labels, digests and reasons are left out of the JSON: the API refuses null labels and empty strings `[RAN]`;
  - `runner.Log` follows ADR-0006 rules 1, 2 and 4. It sends at least once per second, at most 64 KiB per chunk, cut after a newline. It replaces NUL and invalid UTF-8 with U+FFFD, and sends a failed chunk again unchanged (100 ms, doubling up to 2 s). It stops keeping output at the claim's limit, with one line saying so;
  - 8 planted bugs, each caught by a test.
- 2026-11-14: M1 slice 3c-2, which completes the runner:
  - `runner.Builder` is the executor. The build engine reaches it as two function fields, so its tests need neither Git nor buildkitd;
  - a failed attempt is completed with `step_failed:clone`, `step_failed:build` or `timeout`, and the reason is also written into the log;
  - a fenced attempt and a stopping runner complete nothing: the attempt is dropped (the job then stays `running` until M2, `docs/stubs.md`);
  - `cfnode` reads settings from environment variables and secrets from `/run/secrets`. The runner is named after its machine and runs one job at a time;
  - `make up` starts the api, registers the runner once (`make register`), then starts the rest. `cfnode register` runs on the host;
  - the runner calls the api at `http://api:8000`, not through Nginx;
  - pinned: `gitea/gitea:28.3.0-rootless` (SQLite; sign-up is off, so accounts come from its command line), and `alpine:3.23.8` for the runner's image;
  - fixed on the way: only migrate builds the control-plane image now. Before, each `make up` could recreate the api (`local-setup.md`);
  - `[RAN]` a real build in 3 s; the three failures; a cancelled build's process is gone at once; 9 planted bugs, each caught by a test.
- 2026-11-21: M1 slice 4a, deployments in the API (your "go" on the slice 4 plan, with its three defaults):
  - every app listens on `PORT=8080` and answers health checks at `/` in M1; a project setting later;
  - `POST /api/node-tokens` brought forward from M4, like runner tokens;
  - stop old, start new, as approved: D1 stops the live deployment at once (D4 and D5 with no grace period). The trigger still checks every transition;
  - D1 runs inside `complete_job`'s transaction. An environment goes to the node whose deployer polled last; its /27 comes from `CF_APP_NETWORKS` (10.42.0.0/16, clear of this host's networks `[RAN]`), numbered by its id;
  - D1 and deployer reports lock the node's row first, so they never interleave. The desired state is read in one snapshot (REPEATABLE READ), so its generation matches its contents;
  - each project gets its hostname `<slug>.cloudforge.localhost` (a `domain` row) when it is created;
  - `[RAN]` a real build deployed on a hand-registered node `demo-4a`; a hand report made it live, with its route; 14 planted bugs, each caught by a test.
- 2026-12-02: a Next.js demo app, `demo/nextjs/` (you asked: who runs `npm run dev`? Nobody: the Dockerfile's `CMD` runs):
  - Next.js 16.4.6 with `output: 'standalone'`, a page rendered on each request, `USER 1000`, `HOSTNAME=0.0.0.0`; no platform change;
  - `[RAN]` pushed to Gitea as `e2e/nextjs`, project `nextjs-demo`: build 40 took 42 s (`npm ci` 14.5 s, `next build` 9.9 s); the app answered 200 at `http://nextjs-demo.cloudforge.localhost:8080` at most 65 s after the request, as uid 1000:1000, read-only root, 40 MiB of its 512 MiB, 11 processes. Image: 233 MB;
  - not tried: Next.js image optimization and ISR, which write to `.next/cache`, a read-only path (ADR-0012);
  - Gitea's `e2e` password is still lost: a new access token, `demo-nextjs`, pushed the repository.
- 2026-12-02: your GitHub repository `Gxrvish/machine-coding-react` (Next.js 15.3.8, no Dockerfile, no lock file), copied into Gitea as `e2e/machine-coding-react` (GitHub untouched), project `machine-coding`. `[RAN]` 4 builds, 4 failures, each one a case for M5's build detection:
  - 41: no Dockerfile (M1's rule). The next builds used a Dockerfile added to the copy;
  - 42: npm 10.9.9 (Node 22) crashes while resolving the tree ("reading 'edgesOut'"); npm 11 (Node 24) resolves it;
  - 43: the unused `rehype-shiki` pulls `vscode-textmate` from a GitHub URL (needs git) and the native addon `oniguruma` 7.2.3 (needs Python and a compiler). Removed from the copy;
  - 44: `next build`'s type check: the `@ts-expect-error` at `src/app/accordion/Accordion.tsx:2` has nothing left to suppress with today's package versions;
  - with no lock file, every build resolves the `^` ranges again (42 and 44 `[INFERRED]`);
  - you chose a lock file: your GitHub commit `8457bdf` adds `package-lock.json` (your `.gitignore` had excluded it), drops `rehype-shiki` and the stale `@ts-expect-error` lines. Merged into the copy, with the Dockerfile switched to `npm ci`;
  - `[RAN]` build 45 succeeded in 251 s (`npm ci` 20 s; `next build`, `npm prune` and the cache removal 194 s, most of it the prune); the app answered 200 at `http://machine-coding.cloudforge.localhost:8080` 272 s after the request. Its pages answer 200 and an unknown one 404; it runs as 1000:1000 with a read-only root, 92 MiB of 512 MiB. Image: 783 MB, because it keeps the whole `node_modules` (no standalone output).
- 2026-12-02: the agent is now the deployer (you: "We are learning here so keep the names as understandable and easy as possible!"; "agent" now means AI agents). The rule is in CLAUDE.md, under Names:
  - renamed everywhere: `cfnode deployer`, `cfnode/internal/deployer`, the Compose service `deployer`, the secret files `deployer_credential` and `registry_deployer`, the registry account `deployer`, the contract's tag, the Postman folder, the docs, this file included;
  - kept: `docs/spec.md`, which says "deploy agent" (your contract, verbatim), and `0001_initial.sql` (applied, checksummed). Migration `0002_deployer_actor.sql` renames the actor kind instead;
  - `[RAN]` `make test` (Go, 32 Python tests, BuildKit), the schema check with both migrations, the contract check, Postman (22 requests, 0 failed). After `make up`, the deployer kept the three running apps (no restart) and all three URLs answered 200;
  - "node" has the same problem (Node.js): renaming it is bigger (a table, API paths, the binary's name). Open question below.
- 2026-11-25: M1 slice 4c, Nginx routes and the deployer in Compose:
  - the deployer writes only the map's lines (`<hostname> cf-d<id>:<port>;`) into a volume; the rest of the configuration is `infrastructure/nginx/apps.conf`, in the repository. A hostname with characters other than `a-z0-9.-` is left out, so it can't end a map line;
  - `nginx -t` runs inside Nginx through Docker's exec API, and a reload is a SIGHUP; a failed test puts the old file back. Nginx joins each `cf-env-<id>` network, and leaves it before the network goes;
  - you chose the `docker` group over uid 0 (same power over the machine, as discussed): the deployer stays uid 61000. `make init` writes the socket's group id into `.env` once, as `CF_DOCKER_GID`, because Compose reads `.env` for every command;
  - `make register` registers the deployer too (`cfnode register runner|deployer`, one pattern rule);
  - `[RAN]` with the stack: the deployer ran as `uid=61000 gid=61000 groups=139,61000`; a build of `hello-web-2` answered 200 at its URL 13.4 s after the request; an unknown host got 404; a redeploy left the app down for about 9 s (the stop old, start new shortcut); 10 planted bugs, each caught by a test;
  - the scratch folder was wiped between sessions: the credential of the hand-made node `demo-4a` and the Gitea test password are gone. Their data stays in the dev database until `make clean`.
- 2026-11-21: M1 slice 4b-2, the deployer loop (`cfnode deployer`, `cfnode/internal/deployer`):
  - a round every 2 s, in the contract's order: desired state, networks, containers, health checks, report. Nothing on disk: the containers' labels say what runs;
  - health: 3 good answers in a row, healthy; not healthy within 120 s, or 3 bad answers after it was, unhealthy. Probes follow no redirect: a hostile app could otherwise point the deployer, root on the host's network, anywhere;
  - a new registry account `deployer`, for pulls (`secrets/registry_deployer`, `make init`). The registry reads its password file at start: `make down`, then `make up`;
  - `[RAN]` the deployer in a container by hand (host network, the Docker socket, node `demo-4a`): a push to Gitea, then a build, went live 6 s after the build (3 health checks); a deployment with a made-up digest failed with the registry's "manifest unknown"; `docker stop` took 0.1 s, exit code 0, and the apps kept running; a container removed by hand came back;
  - the live run found that `USER 10001` runs in group 0, root's group. Fixed: a missing group becomes the uid, and group 0 is refused. `[RAN]` afterwards: `uid=10001 gid=10001`;
  - 12 planted bugs, each caught by a test.
- 2026-11-21: M1 slice 4b-1, the deployer's Docker client (`cfnode/internal/docker`):
  - the lab first `[RAN]`: Docker 29.9.3 answers plain HTTP on `/var/run/docker.sock` (API 1.56). A pull by digest needs the registry login in the `X-Registry-Auth` header. A container created with ADR-0012's flags ran as uid 10001, with a read-only root, a writable `/tmp` and no capabilities, and the host reached it at its IP;
  - API version pinned to 1.44 (Docker 25), so a daemon upgrade can't change the answers;
  - an image keeps its USER only when it is a number other than 0; anything else runs as 10001:10001, because a name could be uid 0 in the image's own `/etc/passwd` (stricter than ADR-0012's wording);
  - Docker restarts an app that stops (`unless-stopped`); logs are capped at 2 × 10 MB;
  - `[RAN]` against the real daemon and registry: network, pull (refused without the login), run, list by label, remove twice, network removed. 10 planted bugs, each caught by a test.
- 2026-11-07: documentation pass, no new features (you asked). Docstrings and comments in Python, Go and the config files, with no behavior change: Python syntax trees and Go token streams are identical to before. Migrations are untouched, because applied files are checksummed.

## Open questions (not blocking)

- **Fencing answers (M2).** Each claim replaces the job token, so an older attempt's job calls get 401, while ADR-0003 rule 3 asks for 409. Found while documenting `node_api._job`. Decide in M2 (state machine, lease and fencing).
- **`make contracts` (M1).** `local-setup.md` plans a target that validates `contracts/v1.yaml`; it isn't built. Today the check is a command in CLAUDE.md. Decide at the M1 review: build it, or drop it from the plan.
- **Staging hostnames.** ADR-0010 names production (`<slug>`) and previews (`pr-<n>-<slug>`), but not staging environments. The unique hostname column stops collisions in any case. The naming rule is decided in M7, with the branch type policies.
- **Connecting a GitHub repository (M3).** The API must check that the user can access the GitHub App installation before linking one of its repositories. The schema already lets only one organization own a repository.
- **Rename "node"?** It means a machine, but reads as Node.js (plain-names rule). Renaming touches the `node` table (a migration), the `/v1/nodes/...` paths, the contract and the binary `cfnode`. Your call; until then it stays.

## M1 plan (approved 2026-11-06)

- **Goal (spec M1):** `make demo` takes the fixture Dockerfile app from nothing to a working URL.
  - Happy path only: no auth, UI, webhooks, leases or retries yet.
- **Order:** the M1 lab first, then 5 slices of at most 500 lines each:
  1. git init, skeleton, PostgreSQL, migrations (ADR-0014), `GET /healthz`.
  2. Control-plane API for M1, in three deliveries: 2a dashboard (repositories, projects, builds), 2b runner tokens, register and claim, 2c logs, complete and reading a log.
  3. cfnode runner: the claim loop (YOU BUILD IT), then clone, BuildKit build and push.
  4. cfnode deployer and Nginx, with the M1 shortcut (ADR-0005): a succeeded build creates the deployment (D1), then stop old, start new. It moved here from slice 2 because a deployment needs a node, and nodes register with the deployer. The real reconciliation loop is M6's YOU BUILD IT.
  5. `make demo` with the fixture app in Gitea. Then break it (kill the runner mid-build), review, explain-back.
- **Decided:** the deployer uses stdlib HTTP on the Docker socket; the worker starts in M2; `git init` done.
- **Defaults unless you object:**
  - Clone with the git CLI (ADR-0008: depth 1, no submodules, no LFS).
  - Trigger builds with curl. No CLI.

## Next step

1. Slice 5, when you say `go`: `make demo` (an app in Gitea, from nothing to a working URL; which app is for the plan: a small fixture, or `demo/nextjs/`, which needs the internet and about 1 min), then break it (kill the runner mid-build), review, the 5 explain-back questions, the real-world note and the learning log. I explain the plan first.
