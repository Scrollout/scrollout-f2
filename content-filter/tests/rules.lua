-- Loads the rules of rspamd.lua for a test. The folder of rspamd.lua is in F2_RULES.

local exports = {}

-- The object of Rspamd, but with other functions for some names.
function exports.with(object, changes)
  return setmetatable({}, {
    __index = function(_, name)
      return changes[name] or function(_, ...) return object[name](object, ...) end
    end,
  })
end

-- Loads rspamd.lua, and gives its rules by their names.
function exports.load(id)
  local rules = {}
  local config = exports.with(rspamd_config, {
    register_symbol = function(_, rule)
      rules[rule.name] = rule
      return id
    end,
  })
  local environment = setmetatable({ rspamd_config = config }, { __index = _G })
  local file = assert(os.getenv('F2_RULES'), 'set F2_RULES') .. '/rspamd.lua'
  local is_loaded, fault = pcall(setfenv(assert(loadfile(file)), environment))
  return rules, is_loaded, fault
end

return exports
