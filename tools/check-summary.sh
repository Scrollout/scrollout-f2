#!/usr/bin/env bash
# Prints a summary in Markdown from the output of "make check": tools/check-summary.sh <log file>
# Each step prints a line "== <part>: <step>". A part ends at its first step that fails, and make then names its target.
set -euo pipefail

sed 's/\x1b\[[0-9;]*m//g' "$1" | awk '
  BEGIN {
    names["check-shell"] = "ShellCheck"
    names["check-sql"] = "SQLFluff"
    names["check-docker"] = "hadolint"
    names["check-lua"] = "Luacheck"
    names["check-helm"] = "helm lint"
    names["check-parts"] = "acceptance parts"
  }
  function part_of(target) {
    if (target in names) return names[target]
    sub(/^check-(go-)?/, "", target)
    return target
  }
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
    output[part] = ""
  }
  function fail(target,    name) {
    sub(/\] Error.*/, "", target)
    sub(/.*: /, "", target)
    if (target == "check") return
    name = part_of(target)
    add(name)
    # The preparation of the Go tools prints no step.
    if (!steps[name]) output[name] = output[""]
    failed[name] = 1
    failures++
  }
  function result_of(name, is_last) {
    if (name in failed) return "❌ failed" (steps[name] < 2 ? "" : " at: " last[name])
    if (!complete && !failures && is_last) return "❔ not finished"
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
  # At most the last 60 lines.
  function print_output(name,    count, lines, j) {
    count = split(output[name], lines, "\n")
    print "\n### " name (steps[name] < 2 ? "" : ": " last[name]) "\n\n``````text"
    for (j = (count > 60 ? count - 60 : 1); j <= count; j++) if (lines[j] != "") print lines[j]
    print "``````"
  }

  /^== / { begin(substr($0, 4)); next }
  # The next lines belong to another part.
  /^make(\[[0-9]+\])?: \*\*\* \[.*: check-[a-z-]+\] Error/ { fail($0); part = ""; next }
  /^All checks passed\.$/ { complete = 1 }
  { output[part] = output[part] $0 "\n" }

  END {
    print (complete ? "## ✅ All checks passed" : "## ❌ The checks failed") "\n"
    print_table()
    if (!complete && !failures) print "\nThe run stopped before its end. See the log of the job."
    for (i = 1; i <= parts; i++) if (order[i] in failed) print_output(order[i])
    print "\nThe acceptance tests need the complete system, so they run in their own workflow. The local command is `make acceptance`."
  }'
