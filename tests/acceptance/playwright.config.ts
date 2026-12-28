import { defineConfig } from "@playwright/test";

/** Parts that do not stop or change a helper. They run in parallel. */
const parallelParts = ["login", "domains", "accessibility", "deliver", "networks"];

/** Parts that stop or change a helper, or that need the complete machine. They run one after the other, after the parallel parts. */
const serialParts = ["filter", "failed-apply", "helpers", "queue", "control-plane", "load"];

/** Reads the logs of all other parts, so it runs last. */
const lastPart = "logs";

/** A project is one part: the file `<part>.spec.ts`. It starts after the parts in `after`. */
function part(name: string, after: readonly string[]) {
  return { name, testMatch: `${name}.spec.ts`, dependencies: [...after] };
}

/** Each part waits for the parallel parts and for the part before it. */
function chain(names: readonly string[]) {
  return names.map((name, index) => part(name, [...parallelParts, ...names.slice(0, index)]));
}

export default defineConfig({
  testDir: ".",
  forbidOnly: true,
  // A test that passes only at the second try is a fault.
  retries: 0,
  reporter: [["list"], ["html", { open: "never" }]],
  use: {
    trace: "retain-on-failure",
  },
  projects: [
    ...parallelParts.map((name) => part(name, [])),
    ...chain(serialParts),
    part(lastPart, [...parallelParts, ...serialParts]),
  ],
});
