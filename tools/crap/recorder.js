// Records the path of each call in a changed copy of TypeScript and JavaScript code: node --import <this file> <program>.
// The changed code finds it in "globalThis.crapRecorder". chromium.js starts the same text in each page, so this file has no import.
//
// A row has the number of the module, the constant 1, and the count of each outcome. Each process has a file of its own in the
// folder CRAP_PATHS. A row goes to the file only if it adds to the rank of the earlier rows of this process.

/**
 * Where the rows and the faults go.
 * @typedef {object} Output
 * @property {(module: number, counts: readonly number[]) => void} write
 * @property {(fault: string) => void} stop
 */

/** The modulus of the elimination. A product of two smaller numbers is below 2^53, so it is exact. */
const prime = 67_108_859;

/**
 * The independent rows of each module, at the index of their first column that is not 0. This column has the value 1.
 * @type {Map<number, (readonly number[] | undefined)[]>}
 */
const reduced = new Map();

/**
 * The columns that "early" counted, for the next frame of each module.
 * @type {Map<number, number[]>}
 */
const waiting = new Map();

/**
 * chromium.js gives these functions to each page. The page sends each row to Node.js at once, because the page can end at any time.
 * @type {typeof globalThis & { readonly crapTake?: Output["write"], readonly crapStop?: Output["stop"] }}
 */
const { crapTake, crapStop } = globalThis;
const output = crapTake === undefined || crapStop === undefined ? outputOfNode() : { write: crapTake, stop: crapStop };

/**
 * It keeps the folder and all functions from the start of the program, because the measured code can replace them.
 * @returns {Output}
 */
function outputOfNode() {
  const { randomUUID } = process.getBuiltinModule("node:crypto");
  const { appendFileSync, writeSync } = process.getBuiltinModule("node:fs");
  const { join } = process.getBuiltinModule("node:path");
  const exit = process.exit.bind(process);
  const folder = process.env["CRAP_PATHS"] ?? "";

  /**
   * Ends the program, because a missing row would give a wrong score. The measured code could catch an error.
   * @param {string} fault
   * @returns {void}
   */
  function stop(fault) {
    void writeSync(2, `crap recorder: ${fault}\n`);
    exit(1);
  }

  if (folder === "") {
    stop("the environment variable CRAP_PATHS is missing");
  }
  const file = join(folder, `${randomUUID()}.tsv`);
  return {
    stop,
    // The row is in the file before the call returns, because the program can stop at any time.
    write(module, counts) {
      try {
        appendFileSync(file, `${[module, ...counts].join("\t")}\n`);
      } catch (error) {
        stop(String(error));
      }
    },
  };
}

/**
 * Only wrong inserted code can cause this fault.
 * @param {string} name
 * @param {boolean} isValid
 * @param {string} rule
 * @returns {void}
 */
function parameter(name, isValid, rule) {
  if (!isValid) {
    output.stop(`parameter ${name}: ${rule}`);
  }
}

/**
 * Gives the number whose product with the value is 1 modulo the prime. It is the power with the exponent prime - 2.
 * @param {number} value
 * @returns {number}
 */
function inverse(value) {
  let result = 1;
  let power = value;
  for (let exponent = prime - 2; exponent > 0; exponent = Math.floor(exponent / 2)) {
    if (exponent % 2 === 1) {
      result = (result * power) % prime;
    }
    power = (power * power) % prime;
  }
  return result;
}

/**
 * Subtracts another row multiplied by a factor from a row.
 * @param {readonly number[]} row
 * @param {readonly number[]} other
 * @param {number} factor
 * @returns {number[]}
 */
function difference(row, other, factor) {
  return row.map((value, column) => (value + (prime - factor) * (other[column] ?? 0)) % prime);
}

/**
 * @param {number} module
 * @returns {(readonly number[] | undefined)[]} The changeable list of this module.
 */
function knownRowsOf(module) {
  const known = reduced.get(module) ?? [];
  void reduced.set(module, known);
  return known;
}

/**
 * Subtracts the known rows of the module from the row of a call. If a rest stays, the rest becomes a known row.
 * @param {number} module
 * @param {readonly number[]} counts
 * @returns {boolean} True if a rest stays.
 */
function isIndependent(module, counts) {
  const known = knownRowsOf(module);
  let rest = counts.map((count) => count % prime);
  for (let column = 0; column < rest.length; column += 1) {
    const factor = rest[column] ?? 0;
    if (factor === 0) {
      continue;
    }
    const other = known[column];
    if (other === undefined) {
      const inverted = inverse(factor);
      known[column] = rest.map((value) => (value * inverted) % prime);
      return true;
    }
    rest = difference(rest, other, factor);
  }
  return false;
}

/**
 * Writes the row of a call if it adds to the rank.
 * @param {number} module
 * @param {readonly number[]} counts
 * @returns {void}
 */
function take(module, counts) {
  if (isIndependent(module, counts)) {
    output.write(module, counts);
  }
}

/** The counts of one call. Only this call uses it. */
class Frame {
  #module;
  /** @type {number[]} */
  #counts;
  #isDone = false;

  /**
   * @param {number} module
   * @param {number} columns - The constant 1 and the outcomes of the module.
   */
  constructor(module, columns) {
    parameter("module", module > 0, "must be 1 or higher");
    parameter("columns", columns > 0, "must be 1 or higher");
    this.#module = module;
    this.#counts = Array.from({ length: columns }, (_, column) => (column === 0 ? 1 : 0));
    for (const column of waiting.get(module) ?? []) {
      this.hit(column);
    }
    void waiting.delete(module);
  }

  /**
   * Counts the outcome of a condition, and gives back its value. The next column belongs to the false outcome.
   * @template Value - The type of the value.
   * @param {number} column
   * @param {Value} value
   * @returns {Value}
   */
  decide(column, value) {
    const isTrue = Boolean(value);
    this.hit(isTrue ? column : column + 1);
    return value;
  }

  /**
   * Counts one outcome.
   * @param {number} column
   * @returns {void}
   */
  hit(column) {
    parameter("column", column > 0 && column < this.#counts.length, "must be the one of an outcome");
    this.#counts[column] = (this.#counts[column] ?? 0) + 1;
  }

  /**
   * Keeps the counts at the start of a "try" block.
   * @returns {readonly number[]}
   */
  mark() {
    return [...this.#counts];
  }

  /**
   * Takes back all counts after the mark, at the start of the handler.
   * @param {readonly number[]} mark
   * @returns {void}
   */
  reset(mark) {
    this.#counts = [...mark];
  }

  /**
   * Completes the path of the call, and gives back its result or its fault. A second "done" does nothing.
   * @template Value - The type of the value.
   * @param {Value} [value]
   * @returns {Value | undefined}
   */
  done(value) {
    if (!this.#isDone) {
      this.#isDone = true;
      take(this.#module, this.#counts);
    }
    return value;
  }
}

/**
 * Starts the frame of one call.
 * @param {number} module
 * @param {number} columns
 * @returns {Frame}
 */
function enter(module, columns) {
  return new Frame(module, columns);
}

/**
 * Counts the use of a default value of a parameter, before the frame exists. The next "enter" of the same module takes the count.
 * @template Value - The type of the value.
 * @param {number} module
 * @param {number} column
 * @param {Value} [value]
 * @returns {Value | undefined}
 */
function early(module, column, value) {
  void waiting.set(module, [...(waiting.get(module) ?? []), column]);
  return value;
}

// chromium.js removes the word "export" for a page: a module would start after the first scripts of the page.
export const recorder = { enter, early, take, stop: output.stop };
void Object.assign(globalThis, { crapRecorder: recorder });
