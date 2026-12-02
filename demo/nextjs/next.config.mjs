// `standalone` makes `next build` write .next/standalone: a server.js, and only the node_modules files it needs.
// The runtime image then needs neither npm nor the full node_modules (Dockerfile, stage 2).
export default { output: "standalone" };
