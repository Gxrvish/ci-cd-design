# A Next.js app as CloudForge M1 runs it: the runner's buildkitd builds this file, and the deployer runs the image's
# CMD with PORT=8080 set. `npm run dev` never runs here: it is for your own machine.

# Stage 1: install the exact versions in package-lock.json, then compile the app.
FROM node:22.23.5-alpine AS build
WORKDIR /app
ENV NEXT_TELEMETRY_DISABLED=1
COPY package.json package-lock.json ./
RUN npm ci
COPY . .
RUN npm run build

# Stage 2: only what the server needs. npm, node_modules and the sources stay in stage 1.
FROM node:22.23.5-alpine
WORKDIR /app
# server.js listens on $HOSTNAME, which Docker sets to the container's id; 0.0.0.0 means every address.
ENV NODE_ENV=production NEXT_TELEMETRY_DISABLED=1 HOSTNAME=0.0.0.0
COPY --from=build /app/.next/standalone ./
COPY --from=build /app/.next/static ./.next/static
# A numeric user, the image's `node`: CloudForge would run a user given by name as 10001:10001 (ADR-0012).
USER 1000
CMD ["node", "server.js"]
