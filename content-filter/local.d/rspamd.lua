-- Finds a part that a mail program can show as text (RFC 2045, section 5.2), but whose text no rule gets.
-- force_actions.conf rejects a message with such a part.

-- A token of RFC 2045, section 5.1: ASCII without spaces, control characters and "tspecials".
local token = '^[^%s%c\128-\255()<>@,;:\\"/%[%]?=]+$'

local function has_valid_type(part)
  local main, sub = part:get_type()
  return not part:is_broken() and tostring(main or ''):find(token) ~= nil and tostring(sub or ''):find(token) ~= nil
end

local function is_not_read(part)
  if part:is_multipart() then
    -- No boundary, or a wrong one.
    return #(part:get_children() or {}) == 0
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
