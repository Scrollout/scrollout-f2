-- Rspamd does not read each text that a mail program can show (RFC 2045, section 5.2). It reads each one in one way.
-- This file gives each other reading of a text to the rules of Rspamd, e.g. a calendar, or a text without the decoding
-- of its character set. It also finds what mail programs read in different ways, e.g. two boundaries.
-- force_actions.conf then rejects the message.

local rspamd_logger = require 'rspamd_logger'
local rspamd_text = require 'rspamd_text'
local rspamd_trie = require 'rspamd_trie'
local rspamd_util = require 'rspamd_util'

local function has_valid_type(part)
  -- A token of RFC 2045, section 5.1: ASCII without spaces, control characters and "tspecials".
  local token = '^[^%s%c\128-\255()<>@,;:\\"/%[%]?=]+$'
  local main, sub = part:get_type()
  return not part:is_broken() and tostring(main or ''):find(token) ~= nil and tostring(sub or ''):find(token) ~= nil
end

local function has_long_line(text)
  -- At the delivery, Postfix breaks each line after this number of bytes, and starts the next one with a space.
  local line_limit = 998
  local start = 1
  repeat
    local line_end = text:find('\n', start, true) or #text + 1
    if line_end - start > line_limit and text:sub(start, line_end - 1):gsub('\r$', ''):len() > line_limit then
      return true
    end
    start = line_end + 1
  until start > #text
  return false
end

-- A header line has a name and a colon, or it continues the line before it (RFC 5322, section 2.2).
-- Rspamd drops each other line.
-- Mail from an old mail file starts with "From ", the sender and the time (RFC 4155).
local function has_only_header_lines(part)
  local is_first = true
  for line in tostring(part:get_raw_headers() or ''):gmatch('[^\r\n]+') do
    local is_start = is_first and line:find('^>?From %S+ +%a%a%a %a%a%a [ %d]%d %d%d:%d%d') ~= nil
    local is_continued = not is_first and line:find('^[ \t]') ~= nil
    if not is_start and not is_continued and not line:find('^[!-9;-~]+[ \t]*:') then
      return false
    end
    is_first = false
  end
  return true
end

-- The value of a parameter in a header as it was sent, and if it has quotes: a word or a text in quotes.
local function read_value(text, value_start)
  local quoted = text:match('^"([^"]*)"%s*[;(]', value_start)
  return quoted or text:match("^([%w'+_%-.%%]*)%s*[;(]", value_start), quoted ~= nil
end

-- In the form with "*" at the end (RFC 2231), "%61" is a character. The first piece starts with its character set and
-- language.
local function decode_piece(value, is_first)
  local character_set, start = '', 1
  if is_first then
    character_set, start = value:match("^([^']*)'[^']*'()")
    if not start then
      return nil
    end
  end
  value = (value:sub(start):gsub('%%(%x%x)', function(code) return string.char(tonumber(code, 16)) end))
  -- Not each mail program uses this character set. So the characters must be the same with it and without it.
  local is_same = character_set == '' or value == ''
    or tostring(rspamd_util.to_utf8(value, character_set) or '') == value
  return is_same and value or nil
end

-- A value, or one piece of it. Gives nil if its form is not valid.
local function read_piece(text, value_start, is_extended, is_first)
  local value, is_quoted = read_value(text, value_start)
  if not value or not is_extended then
    return value
  end
  return not is_quoted and decode_piece(value, is_first) or nil
end

-- What comes after the name of a parameter: "=", "*=", "*0=" or "*0*=". Gives the number of the piece, if its value is
-- in the form with "*", and where its value starts. Gives nil for each other form with "*".
local function read_sign(lower, name_end)
  local number, star, value_start = lower:match('^%*(%d*)(%*?)%s*=%s*()', name_end)
  if number then
    if number == '' and star == '*' then
      return nil
    end
    return number, number == '' or star == '*', value_start
  end
  if lower:find('^%s*%*', name_end) then
    return nil
  end
  return '', false, lower:match('^%s*=%s*()', name_end)
end

-- One value, or one value in pieces: "name*0=", "name*1=" and so on, each one once.
local function join_pieces(pieces, count)
  if pieces[''] then
    return count == 1 and pieces['']
  end
  local values = {}
  for piece = 1, count do
    values[piece] = pieces[tostring(piece - 1)]
    if not values[piece] then
      return false
    end
  end
  return table.concat(values)
end

-- A parameter that decides how a mail program reads the part. Mail programs read each other value in different ways.
-- Gives false if its form is not valid, and nil if it is absent.
local function read_parameter(header, name)
  -- The start of a word that is the name of a parameter. After "=", the word is part of a value.
  -- This also finds a name in a comment, because not each mail program knows comments.
  local name_start = '%f[^%s%c\128-\255()<>@,;:\\"/%[%]?]'
  local text = header .. ';'
  local lower = text:lower()
  local pieces, count = {}, 0
  for start, name_end in lower:gmatch('()' .. name_start .. name .. '()') do
    local number, is_extended, value_start = read_sign(lower, name_end)
    if not number then
      return false
    end
    if value_start and lower:sub(start - 2, start - 1) ~= '="' then
      local value = read_piece(text, value_start, is_extended, number == '' or number == '0')
      if not value or pieces[number] then
        return false
      end
      pieces[number], count = value, count + 1
    end
  end
  if count == 0 then
    return nil
  end
  return join_pieces(pieces, count)
end

-- RFC 2046, section 5.1.1. Some mail programs decode an encoded word (RFC 2047) in a parameter.
local function is_boundary(value)
  return #value <= 70 and value:find("^[%w'()+_,%-./:=? ]*[%w'()+_,%-./:=?]$") ~= nil and not value:find('=%?.*%?=')
end

-- An empty value means the default.
local function is_character_set(value)
  return value:find('^[%w+_%-.]*$') ~= nil
end

-- A header of the part as it was sent, without its name.
local function headers_of(part, name)
  local values = {}
  for _, header in ipairs(part:get_header_full(name) or {}) do
    values[#values + 1] = (tostring(header.raw or ''):gsub('^[^:]*:', ''))
  end
  return values
end

local function has_valid_boundary(part, header)
  local boundary = read_parameter(header, 'boundary')
  if boundary == nil then
    return not part:is_multipart()
  end
  return boundary and is_boundary(boundary)
end

local function has_valid_character_set(header)
  local character_set = read_parameter(header, 'charset')
  return character_set == nil or (character_set and is_character_set(character_set))
end

local function has_valid_content_type(part)
  local first
  for _, value in ipairs(headers_of(part, 'Content-Type')) do
    local same, _ = value:gsub('%s+', ' ')
    if has_long_line('Content-Type:' .. value) or (first and first ~= same) then
      return false
    end
    first = same
    if not has_valid_boundary(part, value) or not has_valid_character_set(value) then
      return false
    end
  end
  return true
end

-- RFC 2045, section 6.8: "=" stands only at the end of the data. Rspamd stops there, and some mail programs read on.
local function goes_on_after_end(part)
  local text = part:get_raw_content()
  local place = text and text:memchr('=') or -1
  return place > 0 and tostring(text:sub(place)):find('[%w+/]') ~= nil
end

local function has_valid_encoding(part)
  -- RFC 2045, section 6.1. The first three do not change the text.
  local encodings = {
    ['7bit'] = 'same', ['8bit'] = 'same', binary = 'same', ['quoted-printable'] = 'other', base64 = 'other',
  }
  local first
  for _, header in ipairs(headers_of(part, 'Content-Transfer-Encoding')) do
    if #header > 200 then
      -- Many open brackets would take too much time.
      return false
    end
    local value = header:match('^%s*(.-)%s*$'):lower()
    local word = value:gsub('\\[()\\]', ''):gsub('%b()', ' '):match('^%s*(.-)%s*$')
    if not encodings[word] or (word ~= value and encodings[word] ~= 'same') or (first and first ~= word) then
      return false
    end
    first = word
  end
  return first ~= 'base64' or not goes_on_after_end(part)
end

-- For a next hop that does not offer 8BITMIME, Postfix writes "=", control characters and 8-bit characters as "=" and
-- two digits, and also a space at the end of a line. Gives the text that becomes this boundary, or nil.
local function text_before_conversion(boundary)
  local text, _ = boundary:gsub('=([0-9A-F][0-9A-F])', function(code)
    local character = string.char(tonumber(code, 16))
    return character:find('[%c\128-\255= ]') and character or nil
  end)
  return text ~= boundary and text or nil
end

-- Each boundary of the message once, then each text that becomes one. Also gives the number of the boundaries.
local function boundaries_of(task)
  local boundaries, known = {}, {}
  for _, part in ipairs(task:get_parts() or {}) do
    local boundary = part:is_multipart() and part:get_boundary() or ''
    if boundary ~= '' and not known[boundary] then
      known[boundary] = true
      boundaries[#boundaries + 1] = '--' .. boundary
    end
  end
  local count = #boundaries
  for index = 1, count do
    boundaries[#boundaries + 1] = text_before_conversion(boundaries[index])
  end
  return boundaries, count
end

local function is_line_end(character)
  return character == nil or character == 10 or character == 13
end

-- Only "--" of the last boundary, spaces and tabs can come after a boundary.
local function is_alone_in_line(message, before, after)
  local place = after + 1
  if message:at(place) == 45 and message:at(place + 1) == 45 then
    place = place + 2
  end
  while message:at(place) == 32 or message:at(place) == 9 do
    place = place + 1
  end
  return is_line_end(message:at(place)) and (before == 0 or is_line_end(message:at(before)))
end

-- Rspamd starts a part only at a boundary that stands alone in its line. Some mail programs also do it after other
-- characters. Postfix also does it before other characters (RFC 2046, section 5.1.1), and can move the end of a long
-- line to the start of the next one. It changes the message after this check.
local function has_unclear_boundary(task)
  local boundaries, count = boundaries_of(task)
  if count == 0 then
    return false
  end
  local message = task:get_content()
  local is_found = false
  -- 0: upper and lower case are different, and no character has a special meaning.
  -- The result says only if a boundary is there. The function decides.
  local _ = rspamd_trie.create(boundaries, 0):match(message, function(number, place)
    is_found = is_found or number > count or not is_alone_in_line(message, place[1], place[2])
    return is_found and 1 or 0
  end, true)
  return is_found
end

-- A mail program joins such lines, and removes the space at their end (RFC 3676, section 4.2). It does not do this with
-- the value "no", the default. Mail programs can read each unclear form as "yes", e.g. two values.
local function has_joined_lines(part)
  local header = headers_of(part, 'Content-Type')[1] or ''
  return header:lower():find('delsp', 1, true) ~= nil and (read_parameter(header, 'delsp') or ''):lower() ~= 'no'
end

-- The sender calls the part a text, but Rspamd does not read it as one.
local function is_skipped_text(part)
  local main, _ = part:get_type()
  return not part:is_text() and not part:is_multipart() and tostring(main or ''):lower() == 'text'
end

-- Only the ASCII characters. In UTF-16, the Latin letters without the zeros are like those of UTF-8.
local function ascii_of(text)
  return text:exclude_chars('%8\0', true)
end

-- The decoder writes this sign for each character that it does not know. A mail program can leave it out, as it does
-- with a NUL character.
local unknown_sign = '\239\191\189'

local function without_gaps(text)
  if not rspamd_util.is_valid_utf8(text) then
    return ascii_of(text)
  end
  local clean = text:exclude_chars('\0', true)
  return clean:find(unknown_sign, 1, true) and rspamd_text.fromstring((tostring(clean):gsub(unknown_sign, ''))) or clean
end

-- The character sets in the header, and in the text itself in HTML and XML, that change ASCII characters.
-- No other one can hide a word or a link.
local character_sets
do
  -- Each ASCII character, and the codes that change to other characters in UTF-7, HZ and ISO 2022.
  local ascii_sample = '+ADo- ~{!!~} \27$B!!\27(B \14!!\15'
  for code = 0, 127 do
    ascii_sample = ascii_sample .. string.char(code)
  end

  character_sets = function(part, text)
    local names, known = {}, {}
    local function add(name)
      if name and name ~= '' and not known[name] then
        known[name] = true
        local sample = rspamd_util.to_utf8(ascii_sample, name)
        if sample and tostring(sample) ~= ascii_sample then
          names[#names + 1] = name
        end
      end
    end
    add(read_parameter(headers_of(part, 'Content-Type')[1] or '', 'charset'))
    local source = part:is_text() and not part:get_text():is_html() and '' or tostring(ascii_of(text))
    for _, pattern in ipairs({ '[Cc][Hh][Aa][Rr][Ss][Ee][Tt]', '[Ee][Nn][Cc][Oo][Dd][Ii][Nn][Gg]' }) do
      for name in source:gmatch(pattern .. '%s*=%s*["\']?%s*([%w_:.+-]+)') do
        add(name)
      end
    end
    return names
  end
end

-- A text in a format that Rspamd skips. Rspamd does not find the format after a byte order mark, after an empty line,
-- in lower case and in some character sets.
local function has_text_format(part, text)
  -- Rspamd finds these formats in the text itself, and then does not read the part as text.
  local text_formats = { csv = true, ics = true, svg = true, vcf = true, xml = true }
  if text_formats[part:get_detected_ext() or ''] then
    return true
  end
  local start = text:sub(1, 200)
  local readings = { start }
  for _, name in ipairs(character_sets(part, start)) do
    readings[#readings + 1] = rspamd_util.to_utf8(start, name)
  end
  for _, reading in ipairs(readings) do
    local word = tostring(ascii_of(reading)):upper():match('^%W*BEGIN:(%u+)%s')
    if word == 'VCALENDAR' or word == 'VCARD' then
      return true
    end
  end
  return false
end

-- In a calendar (RFC 5545) and a contact file (RFC 6350), a long line goes on in the next one after a space.
-- "\n" is a line break.
local function unfolded(text)
  return (text:gsub('\r?\n[ \t]', ''):gsub('\\[nN]', '\n'):gsub('\\([,;\\])', '%1'))
end

local function joined(text)
  return (text:gsub(' \r?\n>* ?', ''))
end

-- Counts a reading. Gives false if the other readings of the message are too large.
local has_memory_for
do
  -- The starts that Rspamd looks for. The point is for "www.", "ftp." and each known end of a domain name, e.g. ".com".
  -- In HTML, "&" can be the code of each character of them. With only this flag, no character has a special meaning.
  local link_starts = rspamd_trie.create({
    '@', '&', '.', 'ftp:', 'http:', 'https:', 'tel:', 'mailto:', 'callto:', 'h323:', 'sip:', 'file:', 'news:', 'nntp:',
    'telnet:', 'webcal:',
  }, rspamd_trie.flags.icase)

  has_memory_for = function(used, text)
    -- Rspamd keeps about 130 bytes for each start of a link or a mail address in each reading, also if no link follows.
    -- The memory of the filter is enough for one complete message full of them, and for these numbers in all other
    -- readings of the message together. The size is the one of the largest message.
    local most_link_starts, most_bytes = 1000000, 26214400
    used.bytes = used.bytes + #text
    if used.bytes <= most_bytes then
      -- The result says only if a start is there. The function counts all of them.
      local _ = link_starts:match(text, function()
        used.links = used.links + 1
        return used.links > most_link_starts and 1 or 0
      end)
    end
    used.is_incomplete = used.is_incomplete or used.bytes > most_bytes or used.links > most_link_starts
    return not used.is_incomplete
  end
end

-- Gives a reading of a part to the rules, if it has other ASCII characters than the readings before it.
-- If Rspamd does not take it, the message gets the refusal.
local function add_reading(readings, text)
  local key = ascii_of(text)
  for _, other in ipairs(readings.known) do
    if other == key then
      return
    end
  end
  readings.known[#readings.known + 1] = key
  if not readings.has_first or has_memory_for(readings.used, text) then
    if not readings.task:inject_part(readings.kind, text, readings.part) then
      readings.used.is_incomplete = true
    end
  end
  readings.has_first = true
end

local function add_with_joined_lines(readings, text)
  local clean = without_gaps(text)
  add_reading(readings, clean)
  if readings.join then
    add_reading(readings, rspamd_text.fromstring(readings.join(tostring(clean))))
  end
end

-- The readings of a text that Rspamd reads too, and its source.
local function readings_of_text(task, part, used)
  local read = part:get_text()
  local readings = {
    task = task, part = part, used = used, known = {}, has_first = true,
    kind = read:is_html() and 'html' or 'text', join = has_joined_lines(part) and joined,
  }
  local decoded = read:get_content('raw_utf')
  if decoded then
    -- The rules know this reading, but a NUL character or an unknown one in a word hides the word from them.
    if not decoded:find('\0', 1, true) and not decoded:find(unknown_sign, 1, true) then
      readings.known[1] = ascii_of(decoded)
    end
    add_with_joined_lines(readings, decoded)
  end
  return readings, read:get_content('raw_parsed'), decoded
end

-- Gives each reading of the part to the rules. "used" counts for the complete message.
-- Gives false if it cannot read the part completely.
local function add_readings(task, part, used)
  local most_character_sets = 4
  local readings, source, decoded
  if part:is_text() then
    readings, source, decoded = readings_of_text(task, part, used)
  else
    readings = { task = task, part = part, used = used, known = {}, kind = 'text', join = unfolded }
    source = part:get_content()
  end
  if source ~= decoded then
    add_with_joined_lines(readings, source)
  end
  local names = character_sets(part, source)
  for index = 1, math.min(#names, most_character_sets) do
    -- Each further text would need memory, and the message gets the refusal anyway.
    local text = not used.is_incomplete and rspamd_util.to_utf8(source, names[index])
    if text then
      add_with_joined_lines(readings, text)
    end
  end
  return #names <= most_character_sets and not used.is_incomplete
end

-- A bounce can have only the header of a multipart, and hides nothing.
local function has_text_without_parts(part)
  return #(part:get_children() or {}) == 0 and tostring(part:get_raw_content() or ''):find('%S') ~= nil
end

local function has_unknown_text(part)
  local text = part:get_content()
  return tostring(ascii_of(text)):find('%S') ~= nil and not has_text_format(part, text)
end

local function is_not_read(part)
  if not (has_only_header_lines(part) and has_valid_content_type(part) and has_valid_encoding(part)) then
    return true
  end
  if part:is_multipart() then
    return has_text_without_parts(part)
  end
  if is_skipped_text(part) then
    return has_unknown_text(part)
  end
  if part:is_text() then
    -- Postfix would end a line before the space that the mail program removes.
    return has_joined_lines(part) and has_long_line(tostring(part:get_raw_content() or ''))
  end
  return not has_valid_type(part)
end

-- Gives true and a reason if the rules cannot read the complete message.
local function find_part_not_read(task)
  for _, part in ipairs(task:get_parts() or {}) do
    if is_not_read(part) then
      local main, sub = part:get_type()
      return true, string.format('%s/%s', main or '', sub or '')
    end
  end
  return has_unclear_boundary(task), 'boundary'
end

-- Gives true and a reason if it cannot give each reading of the message to the rules.
local function add_all_readings(task)
  local used = { links = 0, bytes = 0 }
  for _, part in ipairs(task:get_parts() or {}) do
    -- After a blank line there is no header, only text. Rspamd still takes the next lines for a header.
    local header = tostring(part:get_raw_headers() or '')
    if header:find('^\r?\n') and not task:inject_part('text', header, part) then
      return true, 'header not read'
    end
    if (part:is_text() or is_skipped_text(part)) and not add_readings(task, part, used) then
      return true, 'not each reading'
    end
  end
  return false
end

-- After a fault in a check, Rspamd would only write a line in its log, and the message would pass. So a fault counts as
-- a part that is not read.
local function run(check, task)
  local has_run, is_found, reason = pcall(check, task)
  if has_run then
    return is_found, reason
  end
  rspamd_logger.errx(task, 'a check of rspamd.lua had a fault: %s', is_found)
  return true, 'fault'
end

-- Without this error, Rspamd would start without the rule. With it, Rspamd does not start.
local function register(rule)
  local id = rspamd_config:register_symbol(rule)
  if not id or id < 0 then
    error('cannot register ' .. rule.name)
  end
end

register({
  name = 'F2_PART_NOT_READ',
  type = 'normal',
  group = 'mime',
  score = 0.0,
  callback = function(task)
    local is_found, reason = run(find_part_not_read, task)
    return is_found, 1.0, reason
  end,
})

-- Runs before the rules that read the text and its links.
register({
  name = 'F2_OTHER_READINGS',
  type = 'prefilter',
  group = 'mime',
  score = 0.0,
  callback = function(task)
    local is_found, reason = run(add_all_readings, task)
    if is_found then
      task:insert_result('F2_PART_NOT_READ', 1.0, reason)
    end
    return false
  end,
})
