import { execFile } from "node:child_process";

/** Addresses and names of the local test system. They match deploy/local/. */
export const system = {
  mailAddress: "172.30.25.10",
  mailName: "mx.f2.test",
  adminAddress: "172.30.43.10",
  podNetwork: "10.42.0.0/16",
  serviceNetwork: "10.43.0.0/16",
  adminHost: "admin.f2.test",
  apiHost: "api.f2.test",
  loginHost: "login.f2.test",
  /** The tests connect from this address, so the logs show it as the source. */
  runnerAddress: "172.30.43.40",
} as const;

export type TestClient = "client-1" | "client-2";

/** Containers of deploy/local/compose.yaml. */
export type Container = TestClient | "node" | "next-hop-1" | "next-hop-2" | "next-hop-plain" | "outside-mail";

/** Parts of F2 that a test can stop, freeze or restart. */
export type Part =
  | "admin-ui"
  | "config-read"
  | "config-write"
  | "config-worker"
  | "content-filter"
  | "keycloak"
  | "mta-in"
  | "postgresql"
  | "smtp-access";

/** The proxies in front of F2. They are outside the mesh and in the namespace of Envoy Gateway. */
export type Proxy = "mail-proxy" | "admin-proxy";

/** Mail does not depend on these parts. */
export const controlPlane = ["admin-ui", "config-read", "config-worker", "config-write", "keycloak", "postgresql"] as const satisfies readonly Part[];

interface RunOptions {
  readonly input?: string;
  /** Milliseconds. */
  readonly timeout?: number;
}

/** Runs a program of the test runner and gives its output. It throws if the program fails. */
export async function run(program: string, args: readonly string[], options: RunOptions = {}): Promise<string> {
  const { promise, resolve, reject } = Promise.withResolvers<string>();
  const child = execFile(
    program,
    [...args],
    { maxBuffer: 64 * 1024 * 1024, timeout: options.timeout ?? 60_000 },
    (error, stdout, stderr) => {
      if (error === null) {
        resolve(stdout);
      } else {
        reject(new Error(`${program} ${args.join(" ")}\n${stdout}${stderr}`, { cause: error }));
      }
    },
  );
  // A short program can end before this call. Without an input, that is no fault: the exit code decides.
  void child.stdin?.on("error", (error) => {
    if (options.input !== undefined) {
      reject(error);
    }
  });
  void child.stdin?.end(options.input ?? "");
  return await promise;
}

/** Runs a program in a container of the local system. */
export async function runIn(
  container: Container,
  command: readonly string[],
  options: RunOptions = {},
): Promise<string> {
  return await run("docker", ["exec", "--interactive", `f2-${container}-1`, ...command], options);
}

export async function kubectl(args: readonly string[], options: RunOptions = {}): Promise<string> {
  return await run("kubectl", ["--namespace", "f2", ...args], options);
}

function workload(part: Part): string {
  const statefulParts: ReadonlySet<Part> = new Set<Part>(["mta-in", "smtp-access", "postgresql"]);
  return `${statefulParts.has(part) ? "statefulset" : "deployment"}/${part}`;
}

/** Copies of the logs of F2 on the node. The part `logs` reads them. */
export const keptLogs = "/var/log/f2-kept";

/**
 * Kubernetes deletes the logs of a pod with the pod. A second link keeps each file, also what the pod writes after this.
 * The name of the link has the file number, so that a file has only one link after a change of its name.
 */
async function keepLogs(): Promise<void> {
  const script = `
    mkdir -p ${keptLogs}
    for file in /var/log/pods/f2_*/*/*; do
      number=$(stat -c %i "$file" 2>/dev/null) || continue
      folder=\${file%/*}
      pod=\${folder%/*}
      link="${keptLogs}/\${pod##*/}.\${folder##*/}.$number"
      # The file is already there, or Kubernetes changed its name in this moment. Else it is a fault.
      ln "$file" "$link" 2>/dev/null || [ -e "$link" ] || [ ! -e "$file" ] || exit 1
    done`;
  void await runIn("node", ["sh", "-c", script]);
}

/** Stops a part and waits until its pod is gone. */
export async function stopPart(part: Part): Promise<void> {
  await keepLogs();
  void await kubectl(["scale", workload(part), "--replicas=0"]);
  void await kubectl(["wait", "--for=delete", "pod", "--selector", `app=${part}`, "--timeout=60s"], { timeout: 70_000 });
}

/** Starts a part and waits until it is ready. */
export async function startPart(part: Part): Promise<void> {
  void await kubectl(["scale", workload(part), "--replicas=1"]);
  await waitForPart(part);
}

/** Replaces the pod of a part and waits until the new one is ready. */
export async function restartPart(part: Part): Promise<void> {
  await keepLogs();
  void await kubectl(["rollout", "restart", workload(part)]);
  await waitForPart(part);
}

export async function waitForPart(part: Part): Promise<void> {
  void await kubectl(["rollout", "status", workload(part), "--timeout=120s"], { timeout: 130_000 });
}

/** Stops all parts of the control plane. */
export async function stopControlPlane(): Promise<void> {
  void await Promise.all(controlPlane.map(async (part) => {
    await stopPart(part);
  }));
}

/** Starts the control plane. The other parts need the database. It does nothing for a part that runs. */
export async function startControlPlane(): Promise<void> {
  await startPart("postgresql");
  void await Promise.all(controlPlane.map(async (part) => {
    await startPart(part);
  }));
}

/** Options of kubectl for the pods of a part or a proxy. */
function podsOf(owner: Part | Proxy): string[] {
  if (owner === "mail-proxy" || owner === "admin-proxy") {
    const gateway = owner.replace("-proxy", "");
    return ["--namespace", "envoy-gateway-system", "--selector", `gateway.envoyproxy.io/owning-gateway-name=${gateway}`];
  }
  return ["--selector", `app=${owner}`];
}

/** Process IDs of a part or a proxy on the node. */
async function processesOf(owner: Part | Proxy): Promise<string[]> {
  const ids = await kubectl([
    "get",
    "pods",
    ...podsOf(owner),
    "--output",
    "jsonpath={.items[*].metadata.uid}",
  ]);
  const patterns = ids
    .split(" ")
    .filter((id) => id !== "")
    .map((id) => id.replaceAll("-", "[-_]"));
  if (patterns.length === 0) {
    throw new Error(`${owner} has no pod`);
  }
  const script = `grep -lE '${patterns.join("|")}' /proc/[0-9]*/cgroup 2>/dev/null | cut -d/ -f3`;
  const output = await runIn("node", ["sh", "-c", script]);
  return output.split("\n").filter((id) => id !== "");
}

/** Runs a program of the node in the network of a part or a proxy. For the mesh and the NetworkPolicies, the part itself calls. */
export async function runInNetworkOf(owner: Part | Proxy, command: readonly string[]): Promise<string> {
  const [process] = await processesOf(owner);
  if (process === undefined) {
    throw new Error(`${owner} has no process`);
  }
  return await runIn("node", ["nsenter", `--net=/proc/${process}/ns/net`, ...command]);
}

/** Freezes each process of a part: it keeps its connections, but answers nothing. */
export async function freezePart(part: Part): Promise<void> {
  void await runIn("node", ["kill", "-STOP", ...(await processesOf(part))]);
}

/** Ends the freeze. A process that Kubernetes replaced in the meantime is not frozen. */
export async function thawPart(part: Part): Promise<void> {
  void await runIn("node", ["kill", "-CONT", ...(await processesOf(part))]);
}

/** Stops a test server outside F2. */
export async function stopServer(server: Container): Promise<void> {
  void await run("docker", ["stop", `f2-${server}-1`]);
}

/** Starts a receiving server outside F2, and waits until it answers. It does nothing if the server runs. */
export async function startServer(server: Container): Promise<void> {
  void await run("docker", ["start", `f2-${server}-1`]);
  const script = `
    import { setTimeout } from "node:timers/promises";
    import { Backoff } from "/admin-ui/static/wait.js";
    const waits = new Backoff(100, 1000);
    while (!(await fetch(process.argv[1]).then((answer) => answer.ok, () => false))) await setTimeout(waits.next());`;
  const url = `http://${server}:8025/readyz`;
  void await runIn("client-1", ["node", "--input-type=module", "--eval", script, url], { timeout: 15_000 });
}

/** Start time of each container of F2, to show that nothing restarted. */
export async function startTimes(part?: Part): Promise<string> {
  return await kubectl([
    "get",
    "pods",
    ...(part === undefined ? [] : ["--selector", `app=${part}`]),
    "--output",
    'jsonpath={range .items[*]}{.metadata.name}{" "}{.status.containerStatuses[*].state.running.startedAt}{"\\n"}{end}',
  ]);
}

/** Waits until Kubernetes has replaced the containers of a part. The times come from `startTimes`. */
export async function waitForNewStart(part: Part, before: string): Promise<void> {
  const end = Date.now() + 60_000;
  let now = before;
  while (now === before || !/T\d\d:/u.test(now)) {
    if (Date.now() > end) {
      throw new Error(`${part} did not start again`);
    }
    // oxlint-disable-next-line no-await-in-loop -- each question comes after the answer before it.
    now = await startTimes(part);
  }
  await waitForPart(part);
}

/** Ends each process of a part at once, as a crash does. Kubernetes then starts its containers again. */
export async function crashPart(part: Part): Promise<void> {
  await keepLogs();
  const before = await startTimes(part);
  // Some processes end with their parent, before their turn.
  void await runIn("node", ["sh", "-c", 'kill -KILL "$@" 2>/dev/null || true', "sh", ...(await processesOf(part))]);
  await waitForNewStart(part, before);
}

/** Value of a Secret. A test never prints it. */
export async function readSecret(name: string, key: string): Promise<string> {
  const encoded = await kubectl(["get", "secret", name, "--output", `jsonpath={.data.${key}}`]);
  return Buffer.from(encoded, "base64").toString("utf8");
}
