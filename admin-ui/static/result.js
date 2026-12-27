// Asks for the result of a change until it is final. Without this script, the page has a link for it.

const everySecond = 1000;
const everyFiveSeconds = 5000;
const slowAfter = 60_000;
const answerTime = 10_000;

const start = Date.now();
const box = document.querySelector("#result");

/**
 * @param {string} part
 * @returns {Promise<Response>}
 */
async function ask(part) {
  return await fetch(`${location.pathname}/${part}`, { signal: AbortSignal.timeout(answerTime) });
}

/**
 * After a failed change, other values are in use. What the person entered in the meantime stays, and so does the focus.
 * @returns {Promise<boolean>} False if there is no new form yet.
 */
async function updateForm() {
  const answer = await ask("form");
  const old = document.querySelector("#form");
  const form = new DOMParser().parseFromString(await answer.text(), "text/html").querySelector("#form");
  if (!answer.ok || old === null || !(form instanceof HTMLFormElement)) {
    return false;
  }
  for (const input of old.querySelectorAll("input")) {
    const next = form.elements.namedItem(input.id);
    if (!(next instanceof HTMLInputElement)) {
      continue;
    }
    if (input.value !== input.defaultValue) {
      next.value = input.value;
    }
    // One radio button that is on turns the others off.
    if (input.checked && !input.defaultChecked) {
      next.checked = true;
    }
  }
  const focused = old.contains(document.activeElement) ? document.activeElement?.id : undefined;
  old.replaceWith(form);
  const control = form.elements.namedItem(focused ?? "");
  if (control instanceof HTMLElement) {
    control.focus();
  }
  return true;
}

/**
 * The element stays, and only its content changes. So a screen reader announces the new word.
 * @param {Element} result
 * @returns {Promise<void>}
 */
async function update(result) {
  const answer = await ask("result");
  if (answer.status === 403) {
    // The session or the role is gone. The page itself then shows why.
    location.reload();
    return;
  }
  if (!answer.ok) {
    return;
  }
  const { body } = new DOMParser().parseFromString(await answer.text(), "text/html");
  // The form comes first. Without it, the word stays, and the next question tries both again.
  if (body.querySelector("[data-previous]") !== null && !(await updateForm())) {
    return;
  }
  if (body.textContent.trim() !== result.textContent.trim()) {
    result.replaceChildren(...body.childNodes);
  }
}

/**
 * @param {Element} result
 * @returns {boolean}
 */
function isFinal(result) {
  return result.querySelector("[data-final]") !== null;
}

/**
 * @param {Element} result
 * @returns {void}
 */
function askLater(result) {
  if (isFinal(result)) {
    return;
  }
  const wait = Date.now() - start < slowAfter ? everySecond : everyFiveSeconds;
  setTimeout(() => {
    update(result)
      // No answer: the result stays as it is, and the next question comes.
      .catch(() => null)
      .finally(() => {
        askLater(result);
      });
  }, wait);
}

if (box !== null) {
  document.querySelector("#update-result")?.remove();
  askLater(box);
}
