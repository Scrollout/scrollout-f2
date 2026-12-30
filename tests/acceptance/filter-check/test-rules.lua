-- Rules only for the filter check. A header of the message says what they do.

local tcp = require 'rspamd_tcp'

local header = 'X-Test-Reply'

-- The mail port of the filter waits for a request that never comes. So this check does not end by itself.
local function wait(task)
  local _ = tcp.request({
    task = task, host = '127.0.0.1', port = 21332, timeout = 60, callback = function() wait(task) end,
  })
end

local _ = rspamd_config:register_symbol({
  name = 'TEST_REPLY',
  type = 'prefilter',
  callback = function(task)
    local text = task:get_header(header)
    if text and text ~= 'wait' then
      local _ = task:set_pre_result('soft reject', text)
    end
  end,
})

_ = rspamd_config:register_symbol({
  name = 'TEST_WAIT',
  type = 'postfilter',
  callback = function(task)
    if task:get_header(header) == 'wait' then
      wait(task)
    end
  end,
})
