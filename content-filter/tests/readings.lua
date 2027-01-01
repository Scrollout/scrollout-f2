-- Runs in the image of Rspamd: rspamadm lua readings.lua, with the folder of rspamd.lua in F2_RULES.
-- Each message has one form that mail programs read in different ways, or a correct form that is similar. The rules
-- must get the other reading, reject the message, or let it pass.

local rspamd_task = require 'rspamd_task'
local rules_of_test = dofile(assert(os.getenv('F2_RULES'), 'set F2_RULES') .. '/../tests/rules.lua')
local rules, is_loaded, fault = rules_of_test.load(1)
local _ = assert(is_loaded, fault)

-- Gives the reason if a rule rejects the message, and all readings that the rules get. If "is_full" is true, Rspamd
-- takes no reading.
local function check(text, is_full)
  local is_read, task = rspamd_task.load_from_string((text:gsub('\n', '\r\n')), rspamd_config)
  local is_processed = is_read and task:process_message()
  _ = assert(is_processed, 'Rspamd does not read the message of the test')
  local rejected, readings = nil, {}
  local seen = rules_of_test.with(task, {
    inject_part = function(_, kind, reading)
      readings[#readings + 1] = kind .. ':' .. tostring(reading)
      return not is_full
    end,
    insert_result = function(_, _, _, reason) rejected = reason end,
  })
  _ = rules.F2_OTHER_READINGS.callback(seen)
  local is_found, _, reason = rules.F2_PART_NOT_READ.callback(seen)
  return rejected or is_found and reason or nil, table.concat(readings, '\n')
end

local function one_part(content_type, body)
  return 'From: a@outside.example\nMIME-Version: 1.0\nContent-Type: ' .. content_type .. '\n\n' .. body .. '\n'
end

-- A multipart with one part. Its boundary is "b+c" for a mail program that reads the parameters correctly.
local function multipart(parameters)
  return one_part('multipart/mixed; ' .. parameters, '--b+c\nContent-Type: text/plain\n\nHello\n--b+c--')
end

-- "reading" is a text that the rules must get. "reason" is there only if the message must be rejected.
local tests = {
  ['a link over two lines, and the mail program joins them'] = {
    text = one_part('text/plain; format=flowed; delsp=yes', 'https://bad \nlink.example/'),
    reading = 'text:https://badlink.example/',
  },
  ['joined lines, and a line that Postfix breaks'] = {
    text = one_part('text/plain; format=flowed; delsp=yes', ('a'):rep(999)), reason = 'text/plain',
  },
  ['joined lines, and a line of the largest length'] = {
    text = one_part('text/plain; format=flowed; delsp=yes', ('a'):rep(998)),
  },
  ['a boundary with a code for a character'] = { text = multipart("boundary*=us-ascii'en'b%2Bc") },
  ['a boundary with a code, and in quotes'] = {
    text = multipart("boundary*=\"us-ascii'en'b%2Bc\""), reason = 'multipart/mixed',
  },
  ['a boundary in a character set that Rspamd does not know'] = {
    text = multipart("boundary*=x-other''b%2Bc"), reason = 'multipart/mixed',
  },
  ['a boundary with a code, and without a character set'] = {
    text = multipart('boundary*=b%2Bc'), reason = 'multipart/mixed',
  },
  ['a boundary in two pieces'] = { text = multipart('boundary*0="b+"; boundary*1=c') },
  ['a boundary in two pieces, with a code in the first one'] = {
    text = multipart("boundary*0*=us-ascii''b%2B; boundary*1=c"),
  },
  ['a boundary without its second piece'] = {
    text = multipart('boundary*0="b+"; boundary*2=c'), reason = 'multipart/mixed',
  },
  ['a parameter with two stars'] = { text = multipart('boundary="b+c"; boundary**=x'), reason = 'multipart/mixed' },
  ['a parameter with a star and no number'] = {
    text = multipart('boundary="b+c"; boundary*x=x'), reason = 'multipart/mixed',
  },
  ['a header line that Postfix breaks'] = {
    text = multipart('boundary="b+c"; x=' .. ('a'):rep(999)), reason = 'multipart/mixed',
  },
  ['an encoding with a short comment'] = {
    text = one_part('text/plain\nContent-Transfer-Encoding: 7bit (' .. ('a'):rep(100) .. ')', 'Hello'),
  },
  ['an encoding with a comment that takes too much time'] = {
    text = one_part('text/plain\nContent-Transfer-Encoding: 7bit (' .. ('a'):rep(200) .. ')', 'Hello'),
    reason = 'text/plain',
  },
  ['HTML with another character set in its text'] = {
    text = one_part(
      'text/html; charset=us-ascii', '<html><head><meta charset="utf-7"></head><body>+AGEAYgBj- x</body></html>'
    ),
    reading = '<body>abc x</body>',
  },
  ['a calendar with a link over two lines'] = {
    text = one_part('text/calendar', 'BEGIN:VCALENDAR\nDESCRIPTION:https://bad\n link.example/\\nend\nEND:VCALENDAR'),
    reading = 'DESCRIPTION:https://badlink.example/\nend',
  },
  ['a calendar that Rspamd does not recognize'] = {
    text = one_part('text/calendar', '\n\nbegin:vcalendar\nDESCRIPTION:https://bad\n link.example/\nend:vcalendar'),
    reading = 'DESCRIPTION:https://badlink.example/',
  },
  ['a calendar in another character set'] = {
    text = one_part('text/calendar; charset=utf-7', '+AEIARQBHAEkATg-:VCALENDAR\nDESCRIPTION:a\nEND:VCALENDAR'),
    reading = 'BEGIN:VCALENDAR\r\nDESCRIPTION:a',
  },
  ['a text that Rspamd takes for a picture'] = {
    text = one_part('text/plain', 'GIF89a\1\0\1\0\0\0\0; https://badlink.example/'), reason = 'text/plain',
  },
  ['a mail in the mail that starts with a blank line'] = {
    text = one_part('message/rfc822', '\nhttps://badlink.example/: x\n\nHello'), reading = 'https://badlink.example/',
  },
  ['the same, and Rspamd does not take the reading'] = {
    text = one_part('message/rfc822', '\nhttps://badlink.example/: x\n\nHello'),
    is_full = true, reason = 'header not read',
  },
}

local failures = {}
for name, test in pairs(tests) do
  local reason, readings = check(test.text, test.is_full)
  if reason ~= test.reason or not readings:find(test.reading or '', 1, true) then
    local form = '%s: rejected for %s, want %s. Readings: %q'
    failures[#failures + 1] = form:format(name, tostring(reason), tostring(test.reason), readings)
  end
end
_ = table.sort(failures)
if #failures > 0 then
  error(table.concat(failures, '\n'))
end
