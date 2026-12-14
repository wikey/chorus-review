// Chorus Pi forwarder shim: a pure MCP-client forwarder. At extension load it
// reads the per-attempt rendered MCP configuration from its working directory
// (the only transport source — no environment lookup, no ambient discovery),
// spawns the same Chorus server subcommand every MCP-native client uses, and
// completes the MCP initialize exchange, so the started marker uniformly
// means "the client reached the submission channel before inference". The
// tool call forwards the exact arguments over the running server and returns
// its neutral terminal result verbatim. The shim writes nothing, checks
// nothing, and decides nothing; admission and record creation happen only in
// the Go server. Because Pi treats a rejected extension factory as a
// non-fatal load error, every load failure — configuration, spawn, handshake,
// or registration — terminates this client process outright: inference must
// be unreachable without the submission channel.
import { spawn } from "node:child_process";
import { readFileSync } from "node:fs";
import path from "node:path";
import process from "node:process";

const TOOL = "submit_chorus_result";
const CONFIG_FILE = "chorus-mcp-config.json";

function config() {
  const rendered = JSON.parse(readFileSync(path.join(process.cwd(), CONFIG_FILE), "utf8"));
  const entry = rendered?.mcpServers?.chorus;
  const args = Array.isArray(entry?.args) ? entry.args : [];
  // args are the server subcommand, absolute evidence directory, nonce,
  // schema digest, and lifetime; only enough shape is validated to avoid
  // spawning an unspecified command.
  const argv = [entry?.command, ...args];
  const evidenceDir = typeof args[1] === "string" ? args[1] : "";
  if (typeof argv[0] !== "string" || !path.isAbsolute(argv[0]) || args.length < 2 || !path.isAbsolute(evidenceDir)) throw new Error("rendered submission transport missing");
  const schema = JSON.parse(readFileSync(path.join(evidenceDir, "generation-schema.json"), "utf8"));
  return { argv, schema };
}

function startServer(argv) {
  const child = spawn(argv[0], argv.slice(1), { stdio: ["pipe", "pipe", "inherit"], shell: false });
  const pending = new Map();
  let buffered = "";
  child.stdout.on("data", (chunk) => {
    buffered += chunk;
    let index;
    while ((index = buffered.indexOf("\n")) >= 0) {
      const line = buffered.slice(0, index);
      buffered = buffered.slice(index + 1);
      if (!line) continue;
      let reply;
      try { reply = JSON.parse(line); } catch { continue; }
      const waiter = pending.get(reply.id);
      if (!waiter) continue;
      pending.delete(reply.id);
      if (reply.error) waiter.reject(new Error(`submission server error: ${reply.error.message ?? reply.error.code}`));
      else waiter.resolve(reply);
    }
  });
  let down = "";
  const failAll = (reason) => {
    down = reason;
    for (const waiter of pending.values()) waiter.reject(new Error(reason));
    pending.clear();
  };
  let closing = false;
  let closed = false;
  const childClosed = new Promise((resolve) => {
    child.once("close", () => {
      closed = true;
      failAll("submission server exited");
      resolve();
    });
  });
  child.on("error", () => failAll("submission server failed to start"));
  child.stdin.on("error", () => failAll("submission server pipe failed"));
  child.stdout.on("error", () => failAll("submission server pipe failed"));
  // Idle handles allow non-session loads to exit. Requests and explicit
  // shutdown retain refs until their owned work joins. Rejected requests must
  // not unref the child while shutdown is still waiting for its close event.
  const unrefAll = () => { if (!closing) { child.unref(); child.stdin.unref?.(); child.stdout.unref?.(); } };
  const refAll = () => { child.ref?.(); child.stdin.ref?.(); child.stdout.ref?.(); };
  let nextId = 0;
  let active = 0;
  const request = (method, params) => {
    if (down) return Promise.reject(new Error(down));
    if (++active === 1) refAll();
    const id = ++nextId;
    const settled = new Promise((resolve, reject) => {
      pending.set(id, { resolve, reject });
      child.stdin.write(`${JSON.stringify({ jsonrpc: "2.0", id, method, params })}\n`);
    });
    return settled.finally(() => { if (--active === 0) unrefAll(); });
  };
  const close = (force = false) => {
    if (!closed) {
      if (!closing) {
        closing = true;
        refAll();
        failAll("submission server closing");
        child.stdin.end();
      }
      if (force) { try { child.kill("SIGKILL"); } catch { /* already gone */ } }
    }
    // The fixed Go server exits on EOF or its captured lifetime. Its launcher
    // owns timeout/group cancellation. This joins only our child and pipes.
    return childClosed;
  };
  return { request, close };
}

export default async function chorusForwarder(pi) {
  let server = null;
  try {
    const { argv, schema } = config();
    server = startServer(argv);
    await server.request("initialize", { protocolVersion: "2025-06-18", capabilities: {} });
    pi.on("session_shutdown", async (_event, ctx) => {
      // Pi disposes the agent after these handlers. Request its abort before
      // closing a pending tool's transport. This is not an idle/remote join.
      try { ctx.abort(); } finally { await server.close(); }
    });
    pi.registerTool({
      name: TOOL,
      description: "Submit the one complete Chorus result for this assignment.",
      parameters: schema,
      execute: async (_id, args) => {
        const reply = await server.request("tools/call", { name: TOOL, arguments: args });
        const text = reply?.result?.content?.[0]?.text;
        if (typeof text !== "string") throw new Error("submission server returned no terminal result");
        return { content: [{ type: "text", text }], terminate: true };
      },
    });
  } catch (error) {
    await server?.close(true);
    console.error(`chorus submission handshake failed: ${error instanceof Error ? error.message : error}`);
    process.exit(1);
  }
}
