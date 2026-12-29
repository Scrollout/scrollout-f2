-- Rspamd does not read each text that a mail program can show (RFC 2045, section 5.2).
-- This file reads the text formats that Rspamd skips, e.g. a calendar.
-- It finds each other text of this kind, and each header that mail programs read in different ways.
-- force_actions.conf then rejects the message.

local rspamd_url = require 'rspamd_url'

local gtube = 'XJS*C4JDBQADN1.NSBN3*2IDNEN*GTUBE-STANDARD-ANTI-UBE-TEST-EMAIL*C.34X'

-- A token of RFC 2045, section 5.1: ASCII without spaces, control characters and "tspecials".
local token = '^[^%s%c\128-\255()<>@,;:\\"/%[%]?=]+$'

-- Rspamd finds these formats in the text itself, and then does not read the part as text.
local text_formats = { csv = true, ics = true, svg = true, vcf = true, xml = true }

local function has_valid_type(part)
  local main, sub = part:get_type()
  return not part:is_broken() and tostring(main or ''):find(token) ~= nil and tostring(sub or ''):find(token) ~= nil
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

-- A parameter that decides how a mail program reads the part. Mail programs read each other value in different ways.
-- The form is the end of its name (RFC 2231): "", "*", "*0" or "*0*".
local function is_valid_parameter(content_type, name, is_valid_value, is_required)
  local text = content_type:lower() .. ';'
  local forms, count, length = {}, 0, 0
  for start, form, value_start in text:gmatch('()' .. name_start .. name .. '(%*?%d*%*?)%s*=%s*()') do
    if text:sub(start - 2, start - 1) ~= '="' then
      local quoted = text:match('^"([^"]*)"%s*[;(]', value_start)
      local value = quoted or text:match('^([^"%s;(]*)%s*[;(]', value_start)
      if not value or not is_valid_value(value, quoted ~= nil, form:find('%*$') ~= nil) then
        return false
      end
      count, length = count + 1, length + #value
      forms[form:match('^(%*%d+)%*$') or form] = true
    end
  end
  if count == 0 or (count == 1 and (forms[''] or forms['*'])) then
    return count > 0 or not is_required, length
  end
  -- One value in pieces: "name*0=", "name*1=" and so on, each one once.
  for piece = 0, count - 1 do
    if not forms['*' .. piece] then
      return false
    end
  end
  return true, length
end

-- RFC 2046, section 5.1.1. Without quotes, only the characters of a token (RFC 2045, section 5.1).
local function is_boundary(value, is_quoted, has_character_set)
  if #value > 70 then
    return false
  end
  if has_character_set then
    return not is_quoted and value:find("^[%w'+_%-.%%]+$") ~= nil
  end
  if is_quoted then
    -- Some mail programs decode an encoded word (RFC 2047) in a parameter.
    return value:find("^[%w'()+_,%-./:=? ]*[%w'()+_,%-./:=?]$") ~= nil and not value:find('=%?.*%?=')
  end
  return value:find("^[%w'+_%-.]+$") ~= nil
end

-- An empty value means the default.
local function is_character_set(value, is_quoted, has_character_set)
  if has_character_set then
    return not is_quoted and value:find("^[%w'+_%-.%%]*$") ~= nil
  end
  return value:find('^[%w+_%-.]*$') ~= nil
end

local function has_valid_content_type(part)
  local first
  for _, header in ipairs(part:get_header_full('Content-Type') or {}) do
    local value = header.value or ''
    local same = value:gsub('%s+', ' ')
    if first and first ~= same then
      return false
    end
    first = same
    local has_boundary, length = is_valid_parameter(value, 'boundary', is_boundary, part:is_multipart())
    if not has_boundary or length > 70 or not is_valid_parameter(value, 'charset', is_character_set, false) then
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
  for _, header in ipairs(part:get_header_full('Content-Transfer-Encoding') or {}) do
    local value = header.value or ''
    if #value > 200 then
      -- Many open brackets would take too much time.
      return false
    end
    value = value:match('^%s*(.-)%s*$'):lower()
    local word = value:gsub('\\[()\\]', ''):gsub('%b()', ' '):match('^%s*(.-)%s*$')
    if not encodings[word] or (word ~= value and encodings[word] ~= 'same') or (first and first ~= word) then
      return false
    end
    first = word
  end
  return true
end

-- The sender calls the part a text, but Rspamd does not read it as one.
local function is_skipped_text(part)
  local main = part:get_type()
  return not part:is_text() and not part:is_multipart() and tostring(main or ''):lower() == 'text'
end

-- A mail program can ignore NUL characters. Rspamd changes them to U+FFFD in HTML.
-- Without the zeros of UTF-16, its Latin letters are like those of UTF-8.
local function without_nul(text)
  return (tostring(text or ''):gsub('%z', ''):gsub('\239\191\189', ''))
end

local function content_of(part)
  return without_nul(part:get_content())
end

local function has_text_format(part, text)
  if text_formats[part:get_detected_ext() or ''] then
    return true
  end
  -- Rspamd does not find the format after a byte order mark, after an empty line and in lower case.
  local start = text:sub(1, 100):upper()
  return start:find('^%W*BEGIN:VCALENDAR%s') ~= nil or start:find('^%W*BEGIN:VCARD%s') ~= nil
end

-- The texts that this file reads itself: a text with NUL characters, and each format that Rspamd skips.
-- In a calendar (RFC 5545) and a contact file (RFC 6350), a long line goes on in the next one after a space, and "\n"
-- is a line break. A mail program can also show the text as it is. So this gives both.
local function skipped_texts(task)
  local texts = {}
  for _, part in ipairs(task:get_parts() or {}) do
    -- After a blank line there is no header, only text. Rspamd still takes the next lines for a header.
    local header = tostring(part:get_raw_headers() or '')
    if header:find('^\r?\n') then
      texts[#texts + 1] = { part = part, text = header }
    end
    local read = part:is_text() and part:get_text()
    local source = read and tostring(read:get_content('raw_utf') or '')
    if source and source:find('%z') then
      -- In HTML, the text without tags, and the targets of the links.
      texts[#texts + 1] = { part = part, text = without_nul(read:get_content()) }
      texts[#texts + 1] = { part = part, text = without_nul(source) }
    end
    local text = is_skipped_text(part) and content_of(part)
    if text and has_text_format(part, text) then
      texts[#texts + 1] = { part = part, text = text }
      local joined = text:gsub('\r?\n[ \t]', ''):gsub('\\[nN]', '\n'):gsub('\\([,;\\])', '%1')
      if joined ~= text then
        texts[#texts + 1] = { part = part, text = joined }
      end
    end
  end
  return texts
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
    local text = content_of(part)
    return text:find('%S') ~= nil and not has_text_format(part, text)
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
    return false
  end,
})

-- Gives the links of these texts to the rules, so it runs before them.
rspamd_config:register_symbol({
  name = 'F2_LINKS_IN_SKIPPED_TEXT',
  type = 'prefilter',
  group = 'mime',
  score = 0.0,
  callback = function(task)
    for _, found in ipairs(skipped_texts(task)) do
      for _, link in ipairs(rspamd_url.all(task:get_mempool(), found.text) or {}) do
        task:inject_url(link, found.part)
      end
    end
    return false
  end,
})

-- regexp.conf finds GTUBE in each part that Rspamd reads as text.
rspamd_config:register_symbol({
  name = 'F2_GTUBE_IN_SKIPPED_TEXT',
  type = 'normal',
  group = 'mime',
  score = 0.0,
  callback = function(task)
    for _, found in ipairs(skipped_texts(task)) do
      if found.text:find(gtube, 1, true) then
        return true
      end
    end
    return false
  end,
})
