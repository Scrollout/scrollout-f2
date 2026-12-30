// The waits after failed answers. They are random, so that not all open pages ask again at the same time.
// The programs have the same rule: the package "wait" of github.com/Scrollout/scrollout-f2-shared. The acceptance tests use this file too.

export class Backoff {
  #first;
  #longest;
  #limit = 0;

  /**
   * @param {number} first - The limit of the first wait, in milliseconds.
   * @param {number} longest - No later limit is longer.
   */
  constructor(first, longest) {
    if (!(first > 0)) {
      throw new RangeError("parameter first: set a time above 0");
    }
    if (!(Number.isFinite(longest) && longest >= first)) {
      throw new RangeError("parameter longest: set a time that is not lower than first");
    }
    this.#first = first;
    this.#longest = longest;
  }

  /**
   * The limit doubles after each wait.
   * @returns {number} A random wait between 0 and the limit.
   */
  next() {
    this.#limit = Math.min(Math.max(this.#first, 2 * this.#limit), this.#longest);
    return Math.random() * this.#limit;
  }

  /**
   * After a good answer, the next failed one starts with the first limit again.
   * @returns {void}
   */
  reset() {
    this.#limit = 0;
  }
}
