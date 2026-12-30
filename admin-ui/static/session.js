// Warns the person before the session ends, and extends it (WCAG 2.2.1). The entered values and the focus stay.
// Its questions do not extend the session: only an action of the person does.

import { Backoff } from "./wait.js";

const second = 1000;
/** Another tab can extend the session, so an open warning asks again. */
const askAgain = 10 * second;
/** The longest wait is short, so a fault that ends in time does not hide the warning. */
const failures = new Backoff(second, askAgain);

/**
 * @typedef {object} Time
 * @property {number} secondsLeft
 * @property {boolean} canExtend
 */

/**
 * @param {string} id
 * @returns {HTMLDialogElement}
 */
function dialogOf(id) {
  const found = document.querySelector(`#${id}`);
  if (!(found instanceof HTMLDialogElement)) {
    throw new TypeError(`the page has no ${id}`);
  }
  return found;
}

const warning = dialogOf("session-warning");
const lastWarning = dialogOf("session-last-warning");
const ended = dialogOf("session-ended");

/** @type {HTMLDialogElement | null} */
let current = null;
/** An answer counts only if no later question is on its way. */
let turn = 0;
/** @type {ReturnType<typeof setTimeout> | undefined} */
let timer;

/**
 * Opens each dialog only once. So it stays closed after the person has closed it.
 * @param {HTMLDialogElement | null} next
 * @returns {void}
 */
function show(next) {
  if (next === current) {
    return;
  }
  current?.close();
  current = next;
  // The browser moves the focus into the dialog, and back after the end of it.
  next?.showModal();
}

/**
 * @param {boolean} isWrong
 * @returns {void}
 */
function showFault(isWrong) {
  const fault = warning.querySelector("[role=alert]");
  if (fault instanceof HTMLElement) {
    fault.hidden = !isWrong;
  }
}

/**
 * @param {Time} time
 * @returns {void}
 */
function useTime({ secondsLeft, canExtend }) {
  /** The warning comes 5 minutes before the end. WCAG asks for 20 seconds. */
  const warnAt = 300;
  failures.reset();
  if (secondsLeft > warnAt) {
    show(null);
    askLater((secondsLeft - warnAt) * second);
    return;
  }
  if (secondsLeft === 0) {
    show(ended);
    return;
  }
  show(canExtend ? warning : lastWarning);
  askLater(askAgain);
}

/**
 * There is no answer about the time.
 * @param {"GET" | "POST"} method
 * @param {number | undefined} status
 * @returns {void}
 */
function useNoTime(method, status) {
  if (status === 403) {
    show(ended);
    return;
  }
  if (method === "POST") {
    show(warning);
  }
  askLater(failures.next());
}

/**
 * @param {"GET" | "POST"} method - POST extends the session.
 * @returns {Promise<void>}
 */
async function ask(method) {
  const answerTime = 10 * second;
  clearTimeout(timer);
  turn += 1;
  const own = turn;
  const answer = await fetch("/session", { method, signal: AbortSignal.timeout(answerTime) }).catch(() => null);
  const body =
    /** @type {Promise<Time> | null} */
    (answer?.ok === true ? answer.json() : null);
  const time = (await body?.catch(() => null)) ?? null;
  if (own !== turn) {
    return;
  }
  showFault(method === "POST" && time === null);
  if (time === null) {
    useNoTime(method, answer?.status);
  } else {
    useTime(time);
  }
}

/**
 * @param {number} wait
 * @returns {void}
 */
function askLater(wait) {
  timer = setTimeout(() => {
    void ask("GET");
  }, wait);
}

warning.querySelector("button")?.addEventListener("click", () => {
  void ask("POST");
});
// The key Escape closes the dialog. The person is there, so this extends the session too.
warning.addEventListener("cancel", () => {
  current = null;
  void ask("POST");
});
// Another script of the page found that the session has ended, so this does not wait for its next question.
document.addEventListener("session-ended", () => {
  void ask("GET");
});
// A computer that slept, or a tab in the background, can be late.
document.addEventListener("visibilitychange", () => {
  if (document.visibilityState === "visible") {
    void ask("GET");
  }
});
void ask("GET");
