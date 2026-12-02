import os from "node:os";

// Render on every request, in the container, not once at build time: the page then shows which container
// answered, and when.
export const dynamic = "force-dynamic";

export default function Home() {
  return (
    <main>
      <h1>hello from Next.js on CloudForge</h1>
      <p>
        Rendered by container {os.hostname()} at {new Date().toISOString()}.
      </p>
    </main>
  );
}
