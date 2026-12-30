-- Runs in the image of Rspamd: rspamadm lua random.lua, with the folder of rspamd.lua in F2_RULES.
-- It makes random messages, and checks three properties of the rules in rspamd.lua:
-- 1. A correct message passes.
-- 2. A message that mail programs read in different ways is rejected.
-- 3. No check has a fault.
-- F2_SEED repeats a run. F2_COUNT is the number of messages of each kind.

local rspamd_task = require 'rspamd_task'
local rspamd_util = require 'rspamd_util'
local rules_of_test = dofile(assert(os.getenv('F2_RULES'), 'set F2_RULES') .. '/../tests/rules.lua')

local seed = math.floor(tonumber(os.getenv('F2_SEED')) or os.time())
local count = tonumber(os.getenv('F2_COUNT')) or 1000
local _ = math.randomseed(seed)

local function one_of(list) return list[math.random(#list)] end

local function text_of(characters, length)
  local text = {}
  for index = 1, length do
    local place = math.random(#characters)
    text[index] = characters:sub(place, place)
  end
  return table.concat(text)
end

local function any_case(text)
  return (text:gsub('%a', function(letter) return math.random(2) == 1 and letter:upper() or letter:lower() end))
end

local letters = 'abcdefghijklmnopqrstuvwxyz'
local token_characters = letters .. letters:upper() .. '0123456789_-.+'

local function words()
  local lines = {}
  for index = 1, math.random(4) do
    lines[index] = text_of(letters, math.random(12)) .. ' ' .. text_of(letters, math.random(12))
  end
  return table.concat(lines, '\r\n')
end

-- RFC 2046, section 5.1.1: 1 to 70 characters, and no space at the end.
-- The last one is no "-". With "--" at its end, the start of a part looks like the end of the message.
-- The rules also reject a boundary that is only "-", see the fixed message below.
-- Some mail programs decode "=?" and "?=".
local function new_boundary()
  local characters = one_of({ token_characters, token_characters .. "'()/:=?, " })
  return (text_of(characters, math.random(0, 69)):gsub('=%?', '==')) .. text_of(letters, 1)
end

local function parameter(name, value)
  local needs_quotes = value:find("[^%w_.+-]") ~= nil
  local text = (needs_quotes or math.random(2) == 1) and '"' .. value .. '"' or value
  return any_case(name) .. '=' .. text
end

-- A line break in a header stands before a space or a tab.
local function header(name, first, parameters)
  local text = any_case(name) .. ': ' .. first
  for _, one in ipairs(parameters or {}) do
    text = text .. ';' .. one_of({ ' ', '\r\n ', '\r\n\t', '' }) .. one
  end
  return text
end

local encodings = {
  ['7bit'] = function(text) return text end,
  ['8bit'] = function(text) return text end,
  ['quoted-printable'] = function(text) return text end,
  base64 = function(text) return tostring(rspamd_util.encode_base64(text, 76)) end,
}

-- A correct message as a table. A change of one field makes it unclear.
local function new_message()
  local message = { boundary = new_boundary(), headers = {}, parts = {}, extra = {} }
  message.parameters = { parameter('boundary', message.boundary) }
  if math.random(2) == 1 then
    local other = parameter('x-' .. text_of(letters, 5), text_of(token_characters, 8))
    local _ = table.insert(message.parameters, math.random(2), other)
  end
  for index = 1, math.random(3) do
    local encoding = one_of({ '7bit', '8bit', 'quoted-printable', 'base64' })
    local character_set = one_of({ 'utf-8', 'us-ascii', 'iso-8859-1' })
    message.parts[index] = {
      headers = {
        header('Content-Type', any_case('text/plain'), { parameter('charset', character_set) }),
        header('Content-Transfer-Encoding', any_case(encoding)),
      },
      body = encodings[encoding](words()),
    }
  end
  return message
end

local function text_of_message(message)
  local lines = {
    'From: a@outside.example', 'MIME-Version: 1.0',
    header('Content-Type', any_case('multipart/mixed'), message.parameters),
  }
  for _, line in ipairs(message.headers) do
    lines[#lines + 1] = line
  end
  lines[#lines + 1] = ''
  for _, part in ipairs(message.parts) do
    lines[#lines + 1] = '--' .. message.boundary
    for _, line in ipairs(part.headers) do
      lines[#lines + 1] = line
    end
    lines[#lines + 1] = ''
    lines[#lines + 1] = part.body
  end
  lines[#lines + 1] = '--' .. message.boundary .. '--'
  lines[#lines + 1] = ''
  return table.concat(lines, '\r\n')
end

-- Each function makes a correct message unclear.
local changes = {
  ['two boundaries'] = function(message)
    local place = math.random(#message.parameters + 1)
    local _ = table.insert(message.parameters, place, parameter('boundary', new_boundary() .. 'x'))
  end,
  ['a boundary only as a later piece'] = function(message)
    message.parameters = { any_case('boundary') .. '*' .. math.random(9) .. '=' .. text_of(letters, 5) }
  end,
  ['a boundary with "--" at its end'] = function(message)
    message.boundary = message.boundary:sub(1, 68) .. '--'
    message.parameters = { parameter('boundary', message.boundary) }
  end,
  ['a boundary with an encoded word'] = function(message)
    message.boundary = '=?utf-8?q?' .. text_of(letters, math.random(50)) .. '?='
    message.parameters = { parameter('boundary', message.boundary) }
  end,
  ['a boundary in a comment'] = function(message)
    local _ = table.insert(message.parameters, 1, '(' .. parameter('boundary', text_of(letters, 9)) .. ')')
  end,
  ['two types'] = function(message)
    message.headers[1] = header('Content-Type', 'multipart/mixed', { parameter('boundary', new_boundary() .. 'x') })
  end,
  ['a line that is no header'] = function(message)
    local _ = table.insert(one_of(message.parts).headers, 1, text_of(letters, 8) .. ' ' .. text_of(letters, 8))
  end,
  ['a character set with a wrong character'] = function(message)
    local character_set = any_case('charset') .. '="utf' .. one_of({ ' ', '/', '(', '%' }) .. '8"'
    one_of(message.parts).headers[1] = header('Content-Type', 'text/plain', { character_set })
  end,
  ['an unknown encoding'] = function(message)
    one_of(message.parts).headers[2] = header('Content-Transfer-Encoding', 'x' .. text_of(letters, 6))
  end,
  ['two encodings'] = function(message)
    local part = one_of(message.parts)
    part.headers[2] = header('Content-Transfer-Encoding', 'base64')
    part.headers[3] = header('Content-Transfer-Encoding', '7bit')
    part.body = encodings.base64(words())
  end,
  ['more data after the end of Base64'] = function(message)
    local part = one_of(message.parts)
    part.headers[2] = header('Content-Transfer-Encoding', 'base64')
    part.body = 'YQ==\r\n' .. encodings.base64(words())
  end,
  ['text after a boundary'] = function(message)
    local part = one_of(message.parts)
    part.headers[2] = header('Content-Transfer-Encoding', '7bit')
    part.body = words() .. '\r\n--' .. message.boundary .. ' ' .. text_of(letters, 4) .. '\r\n' .. words()
  end,
}

local rules, is_loaded, fault = rules_of_test.load(1)
local _ = assert(is_loaded, fault)

-- Gives true if a rule rejects the message, and the reasons.
local function is_rejected(text)
  local is_read, task = rspamd_task.load_from_string(text, rspamd_config)
  local is_processed = is_read and task:process_message()
  _ = assert(is_processed, string.format('Rspamd does not read the message. F2_SEED=%d\n%q', seed, text))
  local is_found, reasons = false, {}
  local seen = rules_of_test.with(task, {
    inject_part = function() return true end,
    insert_result = function(_, _, _, reason)
      is_found = true
      reasons[#reasons + 1] = reason
    end,
  })
  _ = rules.F2_OTHER_READINGS.callback(seen)
  local is_other, _, reason = rules.F2_PART_NOT_READ.callback(seen)
  if is_other then
    is_found = true
    reasons[#reasons + 1] = reason
  end
  return is_found, table.concat(reasons, ', ')
end

local failures = 0
local function expect(name, text, want)
  local got, reasons = is_rejected(text)
  if reasons:find('fault', 1, true) or (want ~= nil and got ~= want) then
    failures = failures + 1
    if failures <= 3 then
      local form = '%s: rejected %s (%s), want %s. F2_SEED=%d\n%q\n'
      _ = io.stderr:write(form:format(name, tostring(got), reasons, tostring(want), seed, text))
    end
  end
end

-- Any character at any place. Only a fault is wrong here.
local function damaged(text)
  for _ = 1, math.random(5) do
    local place = math.random(#text)
    local other = one_of({ '', string.char(math.random(0, 255)), '"', ';', '*', '\r\n', '=', '%' })
    text = text:sub(1, place - 1) .. other .. text:sub(place + math.random(0, 1))
  end
  return text
end

-- A random run found this message: the rules reject it, although it is correct.
local dash = new_message()
dash.boundary = '-'
dash.parameters = { parameter('boundary', dash.boundary) }
expect('the boundary "-"', text_of_message(dash), true)

local names = {}
for name in pairs(changes) do
  names[#names + 1] = name
end
local _ = table.sort(names)
for index = 1, count do
  expect('a correct message', text_of_message(new_message()), false)
  local name = names[index % #names + 1]
  local message = new_message()
  local _ = changes[name](message)
  expect(name, text_of_message(message), true)
  expect('a damaged message', damaged(text_of_message(new_message())), nil)
end

if failures > 0 then
  error(string.format('%d of %d random messages have a wrong result', failures, 3 * count))
end
_ = io.stdout:write(string.format('%d random messages, F2_SEED=%d\n', 3 * count, seed))
