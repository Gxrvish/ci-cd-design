# CloudForge

Learning-first, self-hosted CI/CD and deployment platform. The full contract is in `docs/spec.md`. Read it before doing anything.

## Resume in a fresh session

1. Read `docs/progress.md` (current milestone, open questions, next step).
2. Read the latest gate or milestone doc it points to, and `docs/codebase-map.md` for the code as built.
3. Continue from "Next step". Do not redo approved gates.

## Working rules (summary of docs/spec.md, section 0 and 21)

- Gates A, B and C are approved (2026-11-05 and 2026-11-06). From M1 on, follow the per-milestone loop (spec 21): explain the plan and wait for "go", then the lab, then build in small verified steps, then break it, review, and explain back.
- YOU BUILD IT pieces: give the interface, acceptance tests and hints only, until the user says SHOW ME.
- Modes: BUILD (default), HINT MODE (hints only, one at a time), REVIEW MODE (strict review, then the single most important fix).
- Label claims about real systems: [SOURCE] (repo + file:line), [DOCS] (link), [INFERRED], [OUR DECISION], [RAN] (command run in session).
- Never invent internals of Vercel or Render.
- Every milestone: internals lab, break it, 5 explain-back questions (answers hidden), real-world note, append to `docs/learning-log.md`.
- Labs: about 15 min, plain commands. Each step names the CloudForge decision it explains.
  - I run them and show the real output, with what each step means. The user doesn't type the commands.
  - Reasons (user, 2026-11-06): the first M0 sheet (45 min, two terminals) felt awkward, and later: "Not into copy pasting commands."
- List every stub or simplification in `docs/stubs.md`.
- Update `docs/progress.md` and this file after every step.
- Code: clean code, SOLID, DRY, KISS and YAGNI, strictly (user rule, 2026-11-06).
- SQL: psycopg 3 with bound parameters only, never values formatted into SQL text. No ORM (ADR-0014).
- Postman: when an endpoint changes, update `postman/` in the same delivery (user, 2026-11-06).
- Git: branch `main`, created 2026-11-06. Commit each delivery once it is verified. The user reviews afterwards with `git show` (user, 2026-11-06: "commit always"). Never push.
  - Never add a `Co-Authored-By` line for Claude to a commit (user, 2026-11-06).
- Every change: aim for at most 500 added or changed lines per delivery, code and docs together, and report the count.
  - Go over only when splitting would make it harder to understand, and say why.
  - Reason (user, 2026-11-06): big diffs are tiring to read and hard to follow.
- The user is a backend developer who knows Python, SQL and HTTP: skip those basics; explain Go, container internals, BuildKit, scheduling, proxies and TLS concisely.
  - Go: the user knows no Go yet (2026-11-06). Before any Go task, explain each new term in Python words, teach the basics first, and split the task into small steps.

## Documentation and explanation standard (user, 2026-11-07)

The user's goal: understand the architecture, know why each important piece exists, navigate the code with confidence, and build on it alone.

- **Explaining in chat:** big picture first, then the parts in the order execution meets them. For each piece: WHAT it does, WHY it exists (the problem it solves, and the alternative we didn't take), and HOW it works. Define every new term at first use. Compare with established engineering patterns and well-known open-source projects, labelled `[SOURCE]` or `[DOCS]`, or with Python for language features. Never with Odoo (user, 2026-11-08: "It should rather be from famous open source projects or best software engineering projects or best software engineering patterns"). One new concept per step where possible. Say what already exists, what is new, and where the new code plugs in.
- **`docs/codebase-map.md`:** the map of the code that exists: big picture, execution flows, file guide, data, concepts, debugging. Update it in the same delivery when a component, a flow or a file's role changes.
- **Python (PEP 257):** a docstring on every module, class and function, except obvious one-liners and tests whose names say it all. The first line says what it does; then why, and how when it isn't obvious. Name parameters, return values and errors when the names and types don't say it. Route docstrings become the API's descriptions in `/api/openapi.json`: write them for the caller (what it does, status codes), and put implementation notes in `#` comments.
- **Go (doc comments):** a package comment, and a comment on every exported name that starts with the name; unexported ones when they aren't obvious. Explain a new Go idea in Python terms where it first appears.
- **Config and SQL:** a comment on each setting that isn't obvious. Applied migrations are checksummed: comment a migration before it is applied, never after.
- **Comments say why, not what.** Documentation changes never change behavior. Prove it: Python syntax trees without docstrings, and Go token streams without comments, stay identical.
- **Names:** the domain words of `docs/architecture/data-model.md` (build, job, attempt, claim, lease, environment). Python snake_case; Go MixedCaps, capitalized when exported; SQL table names singular.
  - **Plain names first** (user, 2026-12-02: "We are learning here so keep the names as understandable and easy as possible!"): a program or component is named for what it does, in plain English: the runner builds, the deployer deploys. A word that collides with something better known is out, even when the industry uses it ("agent" now means AI agents). Industry terms stay for concepts (lease, claim, generation), each defined in one plain sentence where it first appears. Propose a new name before using it.

## Layout

- `docs/spec.md`: the contract (verbatim).
- `docs/progress.md`: state and decisions.
- `docs/codebase-map.md`: the code as built: flows, file guide, data, concepts, debugging. `README.md`: where a person starts.
- `docs/research/`: gate research with evidence.
- `docs/architecture/`: overview (diagrams, components, protocol), data model (ER), state machines, failure scenarios and targets.
  - `schema-check.sql`: checks that the rules of `control-plane/migrations/` (0001 is the full DDL) hold.
- `docs/adr/`: one file per decision, `NNNN-title.md` (Status, Context, Evidence, Options, Decision, Why, Consequences).
- `contracts/v1.yaml`: OpenAPI 3.1 for the node API `/v1` (runner and deployer).
- `docs/labs/`: one internals lab per milestone. I run it and show you the output.
- `docs/learning-log.md`: one entry per milestone: what the lab showed, the explain-back result, a real-world note.
- `docs/operations/local-setup.md`: repository layout, Compose services and networks, secrets, make targets.
- `cfnode/`: the Go binary for runner and deployer (`cmd/cfnode`: the program, `cfnode runner`, `cfnode deployer` and `cfnode register`; `internal/api`: the node API's types and HTTP client; `internal/runner`: the claim loop, the executor and the log upload; `internal/build`: checkout, BuildKit build and push; `internal/deployer`: the deployer's rounds and health checks; `internal/docker`: its Docker client). `Dockerfile`: the runner's image.
- `docs/you-build-it/`: one task sheet per YOU BUILD IT piece: the rules, the Go or SQL needed, how the tests work.
- `control-plane/`: the Python API (`cloudforge/`), SQL migrations (`migrations/`), seed data (`seeds/`) and tests (`tests/`).
- `infrastructure/`: PostgreSQL init SQL, Nginx config (`console.conf`, and `apps.conf` for the apps). `docker-compose.yml` and `Makefile`: the local stack.
- `docs/stubs.md`: every shortcut in the code and the milestone that replaces it.
- `postman/`: a Postman collection of the HTTP API. Any request works alone: a collection script first creates the demo data it needs.
- `demo/`: apps to deploy on CloudForge. `nextjs/`: a Next.js app; its README says how CloudForge runs it and how to deploy it.
- `docs/api/dashboard.md`: dashboard API plan (conventions, roles, endpoints per milestone). FastAPI generates the exact schema.
- `docs/threat-model.md`: STRIDE threats per trust boundary, residual risks, security tests by milestone.
- `docs/milestone-plan.md`: hours, weeks and dates per milestone at 6 h/week.

## Host facts

Ubuntu 22.04, kernel 6.8, cgroup v2, rootful Docker 29.9 (overlay2 on ext4), buildx default `docker` driver, Go 1.26 (cfnode needs 1.26.8, which `go` fetches by itself), Python 3.12, Node 20. `htpasswd` installed (apache2-utils). No nginx, mkcert or buildctl installed; run them as containers. Apache runs on port 80, so CloudForge uses 8080.

## Commands

- Local stack: `make up` (builds `cfnode`, starts the api, registers the runner and the deployer once, starts the rest; then `http://cloudforge-console.localhost:8080/healthz`, each deployed app at `http://<slug>.cloudforge.localhost:8080`, and Gitea at `http://127.0.0.1:3000`), `make test` (Python, Go, then the BuildKit test beside buildkitd with no network; buildkitd needs the internet for its first `busybox` pull), `make down`.
- Go only: `make test-go` (host Go 1.26: gofmt, vet, tests with `-race`), `make cfnode` (builds `cfnode/bin/cfnode`). Logs: `docker compose logs runner`, `docker compose logs deployer`.
- Postman collection against the running stack (it creates rows):
  `docker run --rm --network host -v "$PWD/postman:/etc/newman:ro" postman/newman:6.1.3-alpine run cloudforge.postman_collection.json --color off`
- Schema check (throwaway PostgreSQL 18, no network, removed afterwards), from `docs/architecture/`:

  ```sh
  docker run -d --rm --name cf-schema-check --network none -e POSTGRES_PASSWORD=unused postgres:18.6
  # wait until `docker logs cf-schema-check` shows "PostgreSQL init process complete" and pg_isready succeeds
  docker exec -i cf-schema-check psql -U postgres -v ON_ERROR_STOP=1 -q -c "CREATE ROLE cloudforge_app LOGIN"
  for f in ../../control-plane/migrations/*.sql; do docker exec -i cf-schema-check psql -U postgres -v ON_ERROR_STOP=1 -q -1 -f - < "$f" || break; done
  docker exec -i cf-schema-check psql -U cloudforge_app -d postgres -v ON_ERROR_STOP=1 -f - < schema-check.sql
  docker stop cf-schema-check
  ```

- Contract check: `python3 -m venv /tmp/oas && /tmp/oas/bin/pip install -q openapi-spec-validator && /tmp/oas/bin/openapi-spec-validator contracts/v1.yaml`
