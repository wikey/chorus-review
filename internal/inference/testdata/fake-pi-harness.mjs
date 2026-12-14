// The original modes preserve Pi's non-fatal extension loader and hard exits.
// The explicit finite load-only mode exercises a returning host body and
// awaited finalizers; it is not installed Pi or cleanup-proof authority.
import { ChildProcess } from "node:child_process";
import path from "node:path";
import { pathToFileURL } from "node:url";
import process from "node:process";

const extensionPath = process.argv[2];
const selectedMode = process.argv[3];
const handshakeFailure = selectedMode === "--finite-handshake-failure";
const finiteHost = selectedMode === "--finite-load-only" || selectedMode === "--finite-load-only-exit" || handshakeFailure;
const mode = finiteHost ? "--load-only" : selectedMode;
const registered = [];
const shutdownHandlers = [];
if (handshakeFailure) {
  const spawn = ChildProcess.prototype.spawn;
  ChildProcess.prototype.spawn = function(...args) {
    const result = spawn.apply(this, args);
    const child = this;
    const spawnOptions = args[0];
    const childArgs = spawnOptions?.args ?? [];
    if (Array.isArray(childArgs) && childArgs.includes("mcp-submit") && child.stdin) {
      const stdin = child.stdin;
      const write = stdin.write;
      let failed = false;
      stdin.write = function(...writeArgs) {
        if (failed) return write.apply(this, writeArgs);
        failed = true;
        // Kill this exact managed server before submitting initialize bytes.
        // After its real close, attempt the original stream write so Node
        // reports the closed-pipe error through the shim's normal transport.
        child.kill("SIGKILL");
        child.once("close", () => write.apply(this, writeArgs));
        return false;
      };
    }
    return result;
  };
}
const lifecycleProbe = mode.startsWith("--shutdown-") || mode === "--registration-failure";
let ownedChild;
let spawned = 0;
let closed = 0;
if (lifecycleProbe) {
  // Observe the real events of this harness's sole native child. Do not ref,
  // kill, synthesize events, discover descendants, or alter transport replies.
  const emit = ChildProcess.prototype.emit;
  ChildProcess.prototype.emit = function(event, ...args) {
    if (event === "spawn") { ownedChild = this; spawned++; }
    if (event === "close" && this === ownedChild) closed++;
    return emit.call(this, event, ...args);
  };
}
const joinedChild = () => spawned === 1 && closed === 1 &&
  (ownedChild.exitCode !== null || ownedChild.signalCode !== null) &&
  ownedChild.stdin.destroyed && ownedChild.stdout.destroyed;
if (mode === "--registration-failure") {
  process.on("exit", () => {
    if (!joinedChild()) {
      console.error("fatal exit preceded owned child close");
      process.exitCode = 8;
    }
  });
}
const fakePi = {
  registerTool: (tool) => {
    if (mode === "--registration-failure") throw new Error("controlled registration refusal");
    registered.push(tool);
  },
  on: (event, handler) => {
    if (event !== "session_shutdown") throw new Error("unexpected lifecycle event");
    shutdownHandlers.push(handler);
    return () => { const i = shutdownHandlers.indexOf(handler); if (i >= 0) shutdownHandlers.splice(i, 1); };
  },
};
const shutdown = async (ctx) => {
  for (const handler of [...shutdownHandlers]) await handler({ type: "session_shutdown", reason: "quit" }, ctx);
};


let requestedExit;
async function runHarness() {
  const module = await import(pathToFileURL(extensionPath));
  try {
    await module.default(fakePi);
  } catch (error) {
    // Pi's loader catches factory rejection. The original mode still proves
    // that the shipped shim terminates rather than relying on that rejection.
    console.error(`load error treated as non-fatal: ${error?.message ?? error}`);
    process.exit(7);
  }
  if (finiteHost && requestedExit !== undefined) return requestedExit;
  if (registered.length !== 1 || registered[0].name !== "submit_chorus_result") {
    console.error("tool surface not restricted");
    process.exit(1);
    if (finiteHost) return 1;
  }
  if (typeof registered[0].parameters !== "object") {
    console.error("schema not registered");
    process.exit(1);
    if (finiteHost) return 1;
  }
  if (mode === "--load-only") {
    process.stdout.write("loaded");
  } else if (mode.startsWith("--shutdown-")) {
    if (shutdownHandlers.length !== 1) throw new Error("awaited shutdown handler missing");
    if (mode === "--shutdown-closed") await new Promise((resolve) => setTimeout(resolve, 100));
    let aborted = 0;
    const ctx = { abort: () => {
      aborted++;
      if (mode === "--shutdown-abort-error") throw new Error("controlled abort refusal");
    } };
    let pending;
    if (mode === "--shutdown-pending") {
      pending = registered[0].execute("held-call", { answer: "held" }).then(
        () => { throw new Error("held call unexpectedly succeeded"); },
        (error) => {
          if (aborted === 0) throw new Error("waiter rejected before shutdown abort");
          return error.message;
        },
      );
      await new Promise((resolve) => setImmediate(resolve));
    }
    const results = await Promise.allSettled([shutdown(ctx), shutdown(ctx)]);
    const refused = await registered[0].execute("after-close", { answer: "late" }).then(() => false, () => true);
    if (!refused || !joinedChild() || aborted !== 2) throw new Error("shutdown returned with unjoined child or accepted request");
    if (pending && !(await pending).includes("closing")) throw new Error("pending waiter lost close error");
    if (mode === "--shutdown-abort-error") {
      if (results.some((r) => r.status !== "rejected" || r.reason.message !== "controlled abort refusal")) throw new Error("abort error changed or swallowed");
    } else if (results.some((r) => r.status !== "fulfilled")) throw new Error("shutdown failed");
    process.stdout.write("shutdown_joined");
  } else if (mode === "--two-calls") {
    const args = JSON.parse(process.argv[4]);
    const [first, second] = await Promise.all([
      registered[0].execute("call-1", args),
      registered[0].execute("call-2", args),
    ]);
    process.stdout.write(`${first.content[0].text}|${second.content[0].text}`);
  } else if (mode.startsWith("--call-after=")) {
    const delay = Number(mode.slice("--call-after=".length));
    await new Promise((resolve) => setTimeout(resolve, delay));
    try {
      await registered[0].execute("call-1", JSON.parse(process.argv[4]));
      console.error("tool call succeeded against a dead server");
      process.exit(1);
    } catch (error) {
      console.error(`post-commit call failed: ${error?.message ?? error}`);
      process.exit(3);
    }
  } else {
    const args = JSON.parse(mode);
    const result = await registered[0].execute("call-1", args);
    if (result.terminate !== true) {
      console.error("terminate flag missing");
      process.exit(1);
    }
    process.stdout.write(result.content[0].text);
  }
  if (!mode.startsWith("--shutdown-") && !finiteHost) await shutdown({ abort() {} });
  return 0;
}

if (!finiteHost) {
  await runHarness();
} else {
  const realExit = process.exit;
  // This test-owned mode handles a termination request by actually returning
  // through its finalizers. Original modes and installed Pi keep hard exit.
  process.exit = (code = 0) => { requestedExit ??= Number(code); };
  let code;
  try {
    try { code = await runHarness(); }
    finally {
      await shutdown({ abort() {} });
      await Promise.all([process.stdout, process.stderr].map((stream) =>
        new Promise((resolve, reject) => stream.write("", (error) => error ? reject(error) : resolve()))));
    }
    if (selectedMode === "--finite-load-only-exit") realExit.call(process, 3);
  } finally {
    process.exit = realExit;
  }
  process.exitCode = code ?? requestedExit ?? 0;
}
