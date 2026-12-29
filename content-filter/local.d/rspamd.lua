-- Rspamd does not read each text that a mail program can show (RFC 2045, section 5.2). It reads each one in one way.
-- This file gives each other reading of a text to the rules of Rspamd, e.g. a calendar, or a text without the decoding
-- of its character set. It also finds what mail programs read in different ways, e.g. two boundaries.
-- force_actions.conf then rejects the message.

local rspamd_text = require 'rspamd_text'
local rspamd_trie = require 'rspamd_trie'
local rspamd_util = require 'rspamd_util'

-- At the delivery, Postfix breaks each line after this number of bytes, and starts the next one with a space.
local line_limit = 998

-- A token of RFC 2045, section 5.1: ASCII without spaces, control characters and "tspecials".
local token = '^[^%s%c\128-\255()<>@,;:\\"/%[%]?=]+$'

-- Rspamd finds these formats in the text itself, and then does not read the part as text.
local text_formats = { csv = true, ics = true, svg = true, vcf = true, xml = true }

local function has_valid_type(part)
  local main, sub = part:get_type()
  return not part:is_broken() and tostring(main or ''):find(token) ~= nil and tostring(sub or ''):find(token) ~= nil
end

local function has_long_line(text)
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

-- The start of a word that is the name of a parameter. After "=", the word is part of a value.
-- This also finds a name in a comment, because not each mail program knows comments.
local name_start = '%f[^%s%c\128-\255()<>@,;:\\"/%[%]?]'

-- The value of a parameter in a header as it was sent: a word or a text in quotes, or one piece of it (RFC 2231).
-- In the form with "*" at the end, "%61" is a character. The first piece starts with its character set and language.
local function read_piece(text, value_start, is_extended, is_first)
  local quoted = text:match('^"([^"]*)"%s*[;(]', value_start)
  local value = quoted or text:match('^([^"%s;(]*)%s*[;(]', value_start)
  if not value or (not quoted and not value:find("^[%w'+_%-.%%]*$")) then
    return nil
  end
  if not is_extended then
    return value
  end
  local character_set, start = '', 1
  if is_first then
    character_set, start = value:match("^([^']*)'[^']*'()")
  end
  if quoted or not start then
    return nil
  end
  value = value:sub(start):gsub('%%(%x%x)', function(code) return string.char(tonumber(code, 16)) end)
  -- Not each mail program uses this character set. So the characters must be the same with it and without it.
  if character_set ~= '' and value ~= '' and tostring(rspamd_util.to_utf8(value, character_set) or '') ~= value then
    return nil
  end
  return value
end

-- A parameter that decides how a mail program reads the part. Mail programs read each other value in different ways.
-- Gives false if its form is not valid, and nil if it is absent.
local function read_parameter(header, name)
  local text = header .. ';'
  local lower = text:lower()
  local pieces, count, is_whole = {}, 0, false
  for start, name_end in lower:gmatch('()' .. name_start .. name .. '()') do
    local number, star, value_start = lower:match('^%*(%d*)(%*?)%s*=%s*()', name_end)
    if not number then
      -- Each other name with "*" is not valid.
      number, star, value_start = '', '', lower:match('^%s*=%s*()', name_end)
      if lower:find('^%s*%*', name_end) then
        return false
      end
    elseif number == '' then
      if star == '*' then
        return false
      end
      star = '*'
    end
    if value_start and lower:sub(start - 2, start - 1) ~= '="' then
      local value = read_piece(text, value_start, star == '*', number == '' or number == '0')
      if not value or pieces[number] then
        return false
      end
      pieces[number], count, is_whole = value, count + 1, is_whole or number == ''
    end
  end
  if count == 0 then
    return nil
  end
  if is_whole then
    return count == 1 and pieces['']
  end
  -- One value in pieces: "name*0=", "name*1=" and so on, each one once.
  local values = {}
  for piece = 0, count - 1 do
    values[piece + 1] = pieces[tostring(piece)]
    if not values[piece + 1] then
      return false
    end
  end
  return table.concat(values)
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
    values[#values + 1] = tostring(header.raw or ''):gsub('^[^:]*:', '')
  end
  return values
end

local function has_valid_content_type(part)
  local first
  for _, value in ipairs(headers_of(part, 'Content-Type')) do
    local same = value:gsub('%s+', ' ')
    if has_long_line('Content-Type:' .. value) or (first and first ~= same) then
      return false
    end
    first = same
    local boundary, character_set = read_parameter(value, 'boundary'), read_parameter(value, 'charset')
    if boundary == false or (boundary and not is_boundary(boundary)) or (not boundary and part:is_multipart()) then
      return false
    end
    if character_set == false or (character_set and not is_character_set(character_set)) then
      return false
    end
  end
  return true
end

-- RFC 2045, section 6.1. The first three do not change the text.
local encodings = {
  ['7bit'] = 'same', ['8bit'] = 'same', binary = 'same', ['quoted-printable'] = 'other', base64 = 'other',
}

local function has_valid_encoding(part)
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
  return true
end

-- Rspamd starts a part only at a boundary that stands at the start of a line. Some mail programs also do it after
-- other characters.
-- Postfix can also move the end of a long line to the start of the next one.
local function has_boundary_in_line(task)
  local boundaries, known = {}, {}
  for _, part in ipairs(task:get_parts() or {}) do
    local boundary = part:is_multipart() and part:get_boundary() or ''
    if boundary ~= '' and not known[boundary] then
      known[boundary] = true
      boundaries[#boundaries + 1] = '--' .. boundary
    end
  end
  if #boundaries == 0 then
    return false
  end
  local message = task:get_content()
  local is_found = false
  -- 0: upper and lower case are different, and no character has a special meaning.
  rspamd_trie.create(boundaries, 0):match(message, function(_, place)
    local before = place[1] > 0 and message:at(place[1])
    is_found = is_found or (before ~= 10 and before ~= 13)
    return is_found and 1 or 0
  end, true)
  return is_found
end

-- A mail program joins such lines, and removes the space at their end (RFC 3676, section 4.2).
local function has_joined_lines(part)
  return (headers_of(part, 'Content-Type')[1] or ''):lower():find('delsp', 1, true) ~= nil
end

-- The sender calls the part a text, but Rspamd does not read it as one.
local function is_skipped_text(part)
  local main = part:get_type()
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

-- Each ASCII character, and the codes that change to other characters in UTF-7, HZ and ISO 2022.
local ascii_sample = '+ADo- ~{!!~} \27$B!!\27(B \14!!\15'
for code = 0, 127 do
  ascii_sample = ascii_sample .. string.char(code)
end

-- The character sets in the header, and in the text itself in HTML and XML, that change ASCII characters.
-- No other one can hide a word or a link.
local function character_sets(part, text)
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

-- A text in a format that Rspamd skips. Rspamd does not find the format after a byte order mark, after an empty line,
-- in lower case and in some character sets.
local function has_text_format(part, text)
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

-- Rspamd needs about 130 bytes of memory for each "@" in each reading. The memory of the filter is enough for one
-- reading full of them.
local most_character_sets = 4
local most_signs_of_other_readings = 1000000

-- Gives each reading of the part to the rules, if it has other ASCII characters than the readings before it.
-- Gives false if it cannot read the part completely.
local function add_readings(task, part)
  local read = part:is_text() and part:get_text()
  local kind = read and read:is_html() and 'html' or 'text'
  local source = read and read:get_content('raw_parsed') or part:get_content()
  local join = read and has_joined_lines(part) and joined or not read and unfolded
  local known, count, is_complete = {}, read and 1 or 0, true
  local function add(text)
    local key = ascii_of(text)
    for _, other in ipairs(known) do
      if other == key then
        return
      end
    end
    known[#known + 1], count = key, count + 1
    if count > 1 and #key - #key:exclude_chars('@', true) > most_signs_of_other_readings then
      is_complete = false
    else
      task:inject_part(kind, text, part)
    end
  end
  local function add_both(text)
    local clean = without_gaps(text)
    add(clean)
    if join then
      add(rspamd_text.fromstring(join(tostring(clean))))
    end
  end

  local names = character_sets(part, source)
  local decoded = read and read:get_content('raw_utf')
  if decoded then
    -- The rules know this reading, but a NUL character or an unknown one in a word hides the word from them.
    if not decoded:find('\0', 1, true) and not decoded:find(unknown_sign, 1, true) then
      known[1] = ascii_of(decoded)
    end
    add_both(decoded)
  end
  if source ~= decoded then
    add_both(source)
  end
  for index = 1, math.min(#names, most_character_sets) do
    local text = rspamd_util.to_utf8(source, names[index])
    if text then
      add_both(text)
    end
  end
  return is_complete and #names <= most_character_sets
end

local function is_not_read(part)
  if not (has_only_header_lines(part) and has_valid_content_type(part) and has_valid_encoding(part)) then
    return true
  end
  if part:is_multipart() then
    -- A text without parts. A bounce can have only the header of a multipart, and hides nothing.
    return #(part:get_children() or {}) == 0 and tostring(part:get_raw_content() or ''):find('%S') ~= nil
  end
  if is_skipped_text(part) then
    local text = part:get_content()
    return tostring(ascii_of(text)):find('%S') ~= nil and not has_text_format(part, text)
  end
  if part:is_text() and has_joined_lines(part) then
    -- Postfix would end a line before the space that the mail program removes.
    return has_long_line(tostring(part:get_raw_content() or ''))
  end
  return not part:is_text() and not has_valid_type(part)
end

rspamd_config:register_symbol({
  name = 'F2_PART_NOT_READ',
  type = 'normal',
  group = 'mime',
  score = 0.0,
  callback = function(task)
    for _, part in ipairs(task:get_parts() or {}) do
      if is_not_read(part) then
        local main, sub = part:get_type()
        return true, 1.0, string.format('%s/%s', main or '', sub or '')
      end
    end
    return has_boundary_in_line(task), 1.0, 'boundary'
  end,
})

-- Runs before the rules that read the text and its links.
rspamd_config:register_symbol({
  name = 'F2_OTHER_READINGS',
  type = 'prefilter',
  group = 'mime',
  score = 0.0,
  callback = function(task)
    for _, part in ipairs(task:get_parts() or {}) do
      -- After a blank line there is no header, only text. Rspamd still takes the next lines for a header.
      local header = tostring(part:get_raw_headers() or '')
      if header:find('^\r?\n') then
        task:inject_part('text', header, part)
      end
      if (part:is_text() or is_skipped_text(part)) and not add_readings(task, part) then
        task:insert_result('F2_PART_NOT_READ', 1.0, 'too many readings')
      end
    end
    return false
  end,
})
