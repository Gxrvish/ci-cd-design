# Next.js demo app

A one-page Next.js app that CloudForge M1 can build and run. It shows which container rendered the page, and when.

## How CloudForge runs it

1. The runner's buildkitd builds `Dockerfile`: `npm ci`, then `npm run build` (`next build`).
2. The deployer runs the image's `CMD`, `node server.js`, with `PORT=8080`. `npm run dev` never runs on CloudForge:
   it is the development server, for your own machine.
3. The deployer checks `GET /` every 2 s; 3 answers below 400 in a row make the app live, at
   `http://<project slug>.cloudforge.localhost:8080`.

## What it needs from the platform's M1 rules

- **A Dockerfile at the repository root:** M1 has no build detection (M5, ADR-0008).
- **Listen on `$PORT`:** `server.js` reads it.
- **Run as a numeric user:** `USER 1000`. A named user runs as 10001:10001 (ADR-0012).
- **Write nothing outside `/tmp`:** the root filesystem is read-only (ADR-0012). The page renders on each request,
  so the server writes no cache.

## Deploy it by hand

The repository must be the contents of this folder, so copy it into a new Git repository first.

1. Push it to Gitea, for example as `e2e/nextjs`.
2. `POST /api/orgs/default/repositories` with `{"provider": "gitea", "external_id": "<Gitea repo id>", "full_name": "e2e/nextjs"}`.
3. `POST /api/orgs/default/projects` with `{"slug": "nextjs-demo", "name": "Next.js demo", "repository_id": <id>}`.
4. `POST /api/projects/nextjs-demo/builds` with `{"commit_sha": "<the commit>"}`.
5. Open `http://nextjs-demo.cloudforge.localhost:8080` once the build has succeeded and the app is healthy.
