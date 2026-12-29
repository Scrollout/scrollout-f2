#!/usr/bin/env bash
# Prints a summary in Markdown from the output of "make check": tools/check-summary.sh <log file>
# Each step prints a line "== <part>: <step>". A part ends at its first step that fails, and make then names its target.
set -euo pipefail

sed 's/\x1b\[[0-9;]*m//g' "$1" | awk '
  function part_of(target) {
    if (target == "check-shell") return "ShellCheck"
    if (target == "check-docker") return "hadolint"
    if (target == "check-lua") return "Luacheck"
    if (target == "check-helm") return "helm lint"
    if (target == "check-parts") return "acceptance parts"
    sub(/^check-(go-)?/, "", target)
    return target
  }
  function add(name) {
    if (!(name in steps)) { order[++parts] = name; steps[name] = 0 }
  }

  /^== / {
    line = substr($0, 4)
    colon = index(line, ": ")
    part = colon ? substr(line, 1, colon - 1) : line
    step = colon ? substr(line, colon + 2) : line
    # The numbers of a fuzz test are only in the log.
    sub(/: elapsed: .*/, "", step)
    add(part)
    if (step != last[part]) {
      steps[part]++
      list[part] = list[part] (list[part] == "" ? "" : "<br>") step
      last[part] = step
      output[part] = ""
    }
    next
  }
  /^make(\[[0-9]+\])?: \*\*\* \[.*: check-[a-z-]+\] Error/ {
    target = $0
    sub(/\] Error.*/, "", target)
    sub(/.*: /, "", target)
    if (target != "check") {
      name = part_of(target)
      add(name)
      # The preparation of the Go tools prints no step.
      if (!steps[name]) output[name] = output[""]
      failed[name] = 1
      failures++
    }
    # The next lines belong to another part.
    part = ""
    next
  }
  /^All checks passed\.$/ { complete = 1 }
  { output[part] = output[part] $0 "\n" }

  END {
    print complete ? "## ✅ All checks passed" : "## ❌ The checks failed"
    print ""
    print "| Part | Result | Steps |"
    print "|---|---|---|"
    for (i = 1; i <= parts; i++) {
      name = order[i]
      single = (steps[name] < 2)
      if (name in failed) result = "❌ failed" (single ? "" : " at: " last[name])
      else if (!complete && !failures && i == parts) result = "❔ not finished"
      else result = "✅ " (single ? "passed" : steps[name] " passed")
      print "| **" name "** | " result " | " (last[name] == name ? "" : list[name]) " |"
    }
    if (!complete && !failures) print "\nThe run stopped before its end. See the log of the job."
    for (i = 1; i <= parts; i++) {
      name = order[i]
      if (!(name in failed)) continue
      count = split(output[name], lines, "\n")
      print "\n### " name (steps[name] < 2 ? "" : ": " last[name]) "\n\n``````text"
      for (j = (count > 60 ? count - 60 : 1); j <= count; j++) if (lines[j] != "") print lines[j]
      print "``````"
    }
    print "\nThe acceptance tests need the complete system, so they run in their own workflow. The local command is `make acceptance`."
  }'
