-- Rspamd does not read each text that a mail program can show (RFC 2045, section 5.2).
-- This file reads the text formats that Rspamd skips, e.g. a calendar.
-- It finds each other text of this kind, and force_actions.conf rejects the message.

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

-- The sender calls the part a text, but Rspamd does not read it as one.
local function is_skipped_text(part)
  local main = part:get_type()
  return not part:is_text() and not part:is_multipart() and tostring(main or ''):lower() == 'text'
end

-- Without the zeros of UTF-16, its Latin letters are like those of UTF-8.
local function content_of(part)
  return (tostring(part:get_content() or ''):gsub('%z', ''))
end

local function has_text_format(part, text)
  if text_formats[part:get_detected_ext() or ''] then
    return true
  end
  -- Rspamd does not find the format after a byte order mark, after an empty line and in lower case.
  local start = text:sub(1, 100):upper()
  return start:find('^%W*BEGIN:VCALENDAR%s') ~= nil or start:find('^%W*BEGIN:VCARD%s') ~= nil
end

-- The texts that this file reads itself. In a calendar (RFC 5545) and a contact file (RFC 6350), a long line goes on
-- in the next one after a space, and "\n" is a line break. A mail program can also show the text as it is.
-- So this gives both.
local function skipped_texts(task)
  local texts = {}
  for _, part in ipairs(task:get_parts() or {}) do
    -- After a blank line there is no header, only text. Rspamd still takes the next lines for a header.
    local header = tostring(part:get_raw_headers() or '')
    if header:find('^\r?\n') then
      texts[#texts + 1] = { part = part, text = header }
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
  if not has_only_header_lines(part) then
    return true
  end
  if part:is_multipart() then
    -- No boundary, or a wrong one.
    return #(part:get_children() or {}) == 0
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
