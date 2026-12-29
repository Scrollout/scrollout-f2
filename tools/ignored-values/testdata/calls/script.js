// The types of a JavaScript file come from its comments.

/** @returns {number} */
function one() {
  return 1;
}

/** @returns {void} */
function none() {}

one(); // reported
none();
void one();
