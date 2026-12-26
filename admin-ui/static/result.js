// Asks for the result of a change until it is final. Without this script, the page has a link for it.

const everySecond = 1000;
const everyFiveSeconds = 5000;
const slowAfter = 60_000;
const answerTime = 10_000;

const start = Date.now();
const box = document.querySelector("#result");

/**
 * The element stays, and only its content changes. So a screen reader announces the new word.
 * @param {Element} result
 * @returns {Promise<void>}
 */
async function update(result) {
  const answer = await fetch(`${location.pathname}/result`, { signal: AbortSignal.timeout(answerTime) });
  if (answer.status === 403) {
    // The session or the role is gone. The page itself then shows why.
    location.reload();
    return;
  }
  if (!answer.ok) {
    return;
  }
  const { body } = new DOMParser().parseFromString(await answer.text(), "text/html");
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
