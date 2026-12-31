-- Runs in the image of Rspamd: rspamadm lua faulty.lua, with the folder of rspamd.lua in F2_RULES.
-- It gives faults to the two checks of rspamd.lua. A fault must reject the message: without a check, it would pass.

local rspamd_task = require 'rspamd_task'

local rules_of_test = dofile(assert(os.getenv('F2_RULES'), 'set F2_RULES') .. '/../tests/rules.lua')

-- True if one of the two rules rejects the message.
local function is_rejected(changes)
  local message = table.concat({
    'From: a@outside.example', 'MIME-Version: 1.0', 'Content-Type: multipart/mixed; boundary="b"', '',
    '--b', 'Content-Type: text/plain; charset=utf-7', '', 'Hello +AGEAYgBj- world', '--b--', '',
  }, '\r\n')
  local is_read, task = rspamd_task.load_from_string(message, rspamd_config)
  local is_processed = is_read and task:process_message()
  local _ = assert(is_processed, 'Rspamd does not read the message of the test')
  local rules, is_loaded, fault = rules_of_test.load(1)
  _ = assert(is_loaded, fault)
  local results = {}
  changes.insert_result = function(_, name) results[name] = true end
  local changed = rules_of_test.with(task, changes)
  -- Rspamd catches a fault too, but then the rule finds nothing.
  _ = pcall(rules.F2_OTHER_READINGS.callback, changed)
  local has_run, is_found = pcall(rules.F2_PART_NOT_READ.callback, changed)
  return results.F2_PART_NOT_READ == true or has_run and is_found == true
end

local failed = false
local function expect(name, got, want)
  if got ~= want then
    failed = true
    local _ = io.stderr:write(string.format('%s: got %s, want %s\n', name, tostring(got), tostring(want)))
  end
end

local calls = 0
local function count_calls()
  calls = calls + 1
  return true
end

local function give_fault() error('fault of the test') end
local function reject() return false end

expect('no fault', is_rejected({ inject_part = count_calls }), false)
expect('the message has another reading', calls > 0, true)
expect('Rspamd does not take a reading', is_rejected({ inject_part = reject }), true)
expect('a fault in the check of the readings', is_rejected({ inject_part = give_fault }), true)
expect('a fault in the check of the parts', is_rejected({ inject_part = count_calls, get_content = give_fault }), true)

local _, is_loaded, _ = rules_of_test.load(1)
expect('correct rules load', is_loaded, true)
_, is_loaded, _ = rules_of_test.load(-1)
expect('a rule that Rspamd refuses stops the start', is_loaded, false)

-- An error ends the program with the exit code 1.
if failed then
  error('a fault lets a message pass')
end
