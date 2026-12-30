import { Backoff } from "../../../admin-ui/static/wait.js";

/** Waits between the tries of a request that can fail, for `intervals` of Playwright. In milliseconds. */
export function retryWaits(first = 250, longest = 2000): number[] {
  const waits = new Backoff(first, longest);
  return Array.from({ length: 400 }, () => waits.next());
}
