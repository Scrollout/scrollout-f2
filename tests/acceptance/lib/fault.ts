import { runIn } from "./system.ts";

/** The settings copy of `smtp-access` on the node. */
const folders = ["/var/lib/f2/settings-copy", "/var/lib/f2/settings-copy/revisions"];

/** A real disk fault: each write of `smtp-access` fails, so it refuses each new revision. */
export async function breakSettingsDisk(): Promise<void> {
  await runIn("node", ["chattr", "+i", ...folders]);
}

/** Ends the fault. It does nothing if there is none. */
export async function repairSettingsDisk(): Promise<void> {
  await runIn("node", ["chattr", "-i", ...folders]);
}
