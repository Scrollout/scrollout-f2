#!/usr/bin/env bash
# Prints a summary in Markdown from the output of "make check": tools/check-summary.sh <log file>
# Each step prints a line "== <part>: <step>". A part ends at its first step that fails, and make then names its target.
# The CRAP scores have one line for each module above the limit and for each deviation. The page always shows all of them.
set -euo pipefail

sed 's/\x1b\[[0-9;]*m//g' "$1" | awk '
  function add(name) {
    if (!(name in steps)) { order[++parts] = name; steps[name] = 0 }
  }

  function begin(line,    colon) {
    colon = index(line, ": ")
    part = colon ? substr(line, 1, colon - 1) : line
    step = colon ? substr(line, colon + 2) : line
    # The numbers of a fuzz test are only in the log.
    sub(/: elapsed: .*/, "", step)
    add(part)
    if (step == last[part]) return
    steps[part]++
    list[part] = list[part] (list[part] == "" ? "" : "<br>") step
    last[part] = step
    # Some checks go on after a fault, so the text of the fault can belong to an earlier step.
    output[part] = output[part] "== " line "\n"
  }
  function fail(target) {
    sub(/\] Error.*/, "", target)
    sub(/.*: check-(go-)?/, "", target)
    add(target)
    # The target failed before its first step, or its step has the name of another part. The text is then in the last output.
    if (part != target) {
      unknown[target] = 1
      output[target] = output[part]
    }
    failed[target] = 1
  }

  # Without the last line of make, something stopped the run.
  function is_stopped() { return !complete && !ended }
  function place_of_fault(name) {
    if (name in unknown) return " at an unknown step, see the last output"
    return steps[name] < 2 ? "" : " at: " last[name]
  }
  function result_of(name, is_last) {
    if (name in failed) return "❌ failed" place_of_fault(name)
    if (is_stopped() && is_last) return "❔ not finished"
    return "✅ " (steps[name] < 2 ? "passed" : steps[name] " passed")
  }
  function print_table(    i, name) {
    print "| Part | Result | Steps |"
    print "|---|---|---|"
    for (i = 1; i <= parts; i++) {
      name = order[i]
      print "| **" name "** | " result_of(name, i == parts) " | " (last[name] == name ? "" : list[name]) " |"
    }
  }

  # The last lines of a text, or all of them if there are not more than the limit.
  function print_text(title, text, limit,    count, lines, j) {
    count = split(text, lines, "\n")
    print "\n### " title "\n\n``````text"
    for (j = (count > limit ? count - limit : 1); j <= count; j++) if (lines[j] != "") print lines[j]
    print "``````"
  }
  function print_output(name) {
    # print_scores has the reason if the scores are the last step.
    if (last[name] == "scores") return
    print_text(name (steps[name] < 2 || name in unknown ? "" : ": " last[name]), output[name], 60)
  }
  function print_outputs(    i) {
    for (i = 1; i <= parts; i++) if (order[i] in failed) print_output(order[i])
  }

  function add_line(line) {
    output[part] = output[part] line "\n"
    if (part == "crap") crap[last[part]] = crap[last[part]] line "\n"
  }
  # The tests of a group can fail before the scores name the group. The step of these tests then has the reason.
  function note_failed_group(line) {
    sub(/^test group /, "", line)
    sub(/: it failed or did not end$/, "", line)
    failed_groups[++groups] = "tests of the group " line
  }
  function read_line(line) {
    if (line == "All checks passed.") { complete = 1; return }
    if (line ~ /^make(\[[0-9]+\])?: \*\*\* \[.*: check\] Error/) ended = 1
    if (line ~ /^test group .*: it failed or did not end$/) note_failed_group(line)
    add_line(line)
  }

  function print_scores(    i) {
    for (i = 1; i <= groups; i++) print_text("crap: " failed_groups[i], crap[failed_groups[i]], 60)
    if ("scores" in crap) print_text("crap: scores", crap["scores"], 1000000)
  }

  /^== / { begin(substr($0, 4)); next }
  # The next lines belong to another part.
  /^make(\[[0-9]+\])?: \*\*\* \[.*: check-[a-z-]+\] Error/ { fail($0); part = ""; next }
  { read_line($0) }

  END {
    print (complete ? "## ✅ All checks passed" : "## ❌ The checks failed") "\n"
    print_table()
    if (is_stopped()) print "\nThe run stopped before its end. See the log of the job."
    print_outputs()
    print_scores()
    print "\nThe acceptance tests need the complete system, so they run in their own workflow. The local command is `make acceptance`."
  }'
