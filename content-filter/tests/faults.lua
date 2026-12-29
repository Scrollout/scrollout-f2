-- Runs in the image of Rspamd: rspamadm lua faults.lua, with the folder of rspamd.lua in F2_RULES.
-- It gives faults to the two checks of rspamd.lua. A fault must refuse the message: without a check, it would pass.

local rspamd_task = require 'rspamd_task'

local file = assert(os.getenv('F2_RULES'), 'set F2_RULES') .. '/rspamd.lua'
local message = table.concat({
  'From: a@outside.example', 'MIME-Version: 1.0', 'Content-Type: multipart/mixed; boundary="b"', '',
  '--b', 'Content-Type: text/plain; charset=utf-7', '', 'Hello +AGEAYgBj- world', '--b--', '',
}, '\r\n')

-- The object of Rspamd, but with other functions for some names.
local function with(object, changes)
  return setmetatable({}, {
    __index = function(_, name)
      return changes[name] or function(_, ...) return object[name](object, ...) end
    end,
  })
end

-- Loads rspamd.lua, and gives its rules by their names.
local function load_rules(id)
  local rules = {}
  local config = with(rspamd_config, {
    register_symbol = function(_, rule)
      rules[rule.name] = rule
      return id
    end,
  })
  local environment = setmetatable({ rspamd_config = config }, { __index = _G })
  local is_loaded, fault = pcall(setfenv(assert(loadfile(file)), environment))
  return rules, is_loaded, fault
end

-- True if one of the two rules refuses the message.
local function is_refused(changes)
  local is_read, task = rspamd_task.load_from_string(message, rspamd_config)
  local _ = assert(is_read and task:process_message(), 'Rspamd does not read the message of the test')
  local rules = load_rules(1)
  local results = {}
  changes.insert_result = function(_, name) results[name] = true end
  local changed = with(task, changes)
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
local function refuse() return false end

expect('no fault', is_refused({ inject_part = count_calls }), false)
expect('the message has another reading', calls > 0, true)
expect('Rspamd does not take a reading', is_refused({ inject_part = refuse }), true)
expect('a fault in both checks', is_refused({ get_parts = give_fault }), true)
expect('a fault in the check of the parts', is_refused({ inject_part = count_calls, get_content = give_fault }), true)

local _, is_loaded = load_rules(1)
expect('correct rules load', is_loaded, true)
_, is_loaded = load_rules(-1)
expect('a rule that Rspamd refuses stops the start', is_loaded, false)

-- An error ends the program with the exit code 1.
if failed then
  error('a fault lets a message pass')
end
