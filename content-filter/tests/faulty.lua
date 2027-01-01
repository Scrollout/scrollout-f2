-- Runs in the image of Rspamd: rspamadm lua faulty.lua, with the folder of rspamd.lua in F2_RULES.
-- It gives faults to the two checks of rspamd.lua. A fault must reject the message: without a check, it would pass.
-- It also gives them forms of a parameter and of a calendar or a contact file that no random message has.

local rspamd_task = require 'rspamd_task'

local rules_of_test = dofile(assert(os.getenv('F2_RULES'), 'set F2_RULES') .. '/../tests/rules.lua')

-- A message with this part. The part has its own header.
local function message_with(part)
  return table.concat({
    'From: a@outside.example', 'MIME-Version: 1.0', 'Content-Type: multipart/mixed; boundary="b"', '',
    '--b', part, '--b--', '',
  }, '\r\n')
end

-- The reason if one of the two rules rejects the message, or nil.
local function refusal_of(changes, message)
  local is_read, task = rspamd_task.load_from_string(message, rspamd_config)
  local is_processed = is_read and task:process_message()
  local _ = assert(is_processed, 'Rspamd does not read the message of the test')
  local rules, is_loaded, fault = rules_of_test.load(1)
  _ = assert(is_loaded, fault)
  local results = {}
  changes.insert_result = function(_, name, _, reason) results[name] = reason end
  local changed = rules_of_test.with(task, changes)
  -- Rspamd catches a fault too, but then the rule finds nothing.
  _ = pcall(rules.F2_OTHER_READINGS.callback, changed)
  local has_run, is_found, _, reason = pcall(rules.F2_PART_NOT_READ.callback, changed)
  return results.F2_PART_NOT_READ or (has_run and is_found == true and reason) or nil
end

-- True if one of the two rules rejects a message with a second reading of its text.
local function is_rejected(changes)
  local text = 'Content-Type: text/plain; charset=utf-7\r\n\r\nHello +AGEAYgBj- world'
  return refusal_of(changes, message_with(text)) ~= nil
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

-- Rspamd takes each reading, so only the form of the part decides.
local function expect_refusal(name, part, want)
  expect(name, refusal_of({ inject_part = count_calls }, message_with(part)), want)
end

-- The form with "*" at the end of the name (RFC 2231). Each mail program reads an accepted one in the same way.
local parameters = {
  { "boundary*=us-ascii''c%32", nil },
  { "boundary*=''c%32", nil },
  { "boundary*1=2; boundary*0*=us-ascii''%63", nil },
  { "boundary*0=c; boundary*1*=%32", nil },
  { 'boundary*=c2', 'multipart/mixed' },
  { "boundary*=us-ascii'c2", 'multipart/mixed' },
  { "boundary*=utf-7''c+ADI-", 'multipart/mixed' },
  { "boundary*=x-unknown''c2", 'multipart/mixed' },
  { "boundary*=us-ascii''", 'multipart/mixed' },
}
for _, case in ipairs(parameters) do
  local header = 'Content-Type: multipart/mixed; ' .. case[1]
  expect_refusal(case[1], header .. '\r\n\r\n--c2\r\nContent-Type: text/plain\r\n\r\nHello\r\n--c2--', case[2])
end
-- "%2F" is a slash. No name of a character set has one.
local with_slash = "Content-Type: text/plain; charset*=us-ascii''utf%2F8\r\n\r\nHello"
expect_refusal('a character set with a slash', with_slash, 'text/plain')

-- Rspamd does not read these parts as text. The filter reads only a known format, e.g. a calendar or a contact file.
local files = {
  { 'text/calendar', 'BEGIN:VCALENDAR\r\nVERSION:2.0\r\nEND:VCALENDAR', nil },
  { 'text/calendar', 'begin:vcalendar\r\nversion:2.0\r\nend:vcalendar', nil },
  { 'text/vcard', '\239\187\191begin:vcard\r\nversion:3.0\r\nend:vcard', nil },
  { 'text/calendar; charset=utf-7', '+AGI-egin:vcalendar\r\nversion:2.0\r\nend:vcalendar', nil },
  { 'text/calendar', 'NOTE:hello', 'text/calendar' },
  { 'text/calendar', 'BEGIN:VEVENT\r\nSUMMARY:hello\r\nEND:VEVENT', 'text/calendar' },
  { 'text/vcard', 'begin:vcards\r\nnote:hello', 'text/vcard' },
  { 'text/calendar', '', nil },
}
for _, case in ipairs(files) do
  local part = 'Content-Type: ' .. case[1] .. '\r\n\r\n' .. case[2]
  expect_refusal(string.format('%q', part), part, case[3])
end

local _, is_loaded, _ = rules_of_test.load(1)
expect('correct rules load', is_loaded, true)
_, is_loaded, _ = rules_of_test.load(-1)
expect('a rule that Rspamd refuses stops the start', is_loaded, false)

-- An error ends the program with the exit code 1.
if failed then
  error('a message has a wrong result')
end
