#!/usr/bin/env bash
# Prints a summary in Markdown from the output of "make check": tools/check-summary.sh <log file>
# Each step prints a line "== <part>: <step>". A part ends at its first step that fails, and make then names its target.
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
  function result_of(name, is_last) {
    if (name in unknown) return "❌ failed at an unknown step, see the last output"
    if (name in failed) return "❌ failed" (steps[name] < 2 ? "" : " at: " last[name])
    if (!complete && !ended && is_last) return "❔ not finished"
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
  # A line "== <module>: coverage: <share> of the <unit>" is a row of this table, not a step.
  function print_coverage(    i) {
    if (!modules) return
    print "\n### Coverage of the fast tests\n\n| Module | Share | Of |\n|---|---:|---|"
    for (i = 1; i <= modules; i++) print coverage[i]
  }
  # At most the last 60 lines.
  function print_output(name,    count, lines, j) {
    count = split(output[name], lines, "\n")
    print "\n### " name (steps[name] < 2 || name in unknown ? "" : ": " last[name]) "\n\n``````text"
    for (j = (count > 60 ? count - 60 : 1); j <= count; j++) if (lines[j] != "") print lines[j]
    print "``````"
  }

  /^== [^:]+: coverage: / {
    share = $0
    sub(/^.*: coverage: /, "", share)
    name = substr($0, 4)
    sub(/: coverage: .*/, "", name)
    of = share
    sub(/ .*/, "", share)
    sub(/^[^ ]* of the /, "", of)
    coverage[++modules] = "| **" name "** | " share " | " of " |"
    next
  }
  /^== / { begin(substr($0, 4)); next }
  # The next lines belong to another part.
  /^make(\[[0-9]+\])?: \*\*\* \[.*: check-[a-z-]+\] Error/ { fail($0); part = ""; next }
  /^make(\[[0-9]+\])?: \*\*\* \[.*: check\] Error/ { ended = 1 }
  /^All checks passed\.$/ { complete = 1 }
  { output[part] = output[part] $0 "\n" }

  END {
    print (complete ? "## ✅ All checks passed" : "## ❌ The checks failed") "\n"
    print_table()
    print_coverage()
    if (!complete && !ended) print "\nThe run stopped before its end. See the log of the job."
    for (i = 1; i <= parts; i++) if (order[i] in failed) print_output(order[i])
    print "\nThe acceptance tests need the complete system, so they run in their own workflow. The local command is `make acceptance`."
  }'
