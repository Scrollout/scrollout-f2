-- Runs in the image of Rspamd: rspamadm lua coverage.lua, with the folder of rspamd.lua in F2_RULES, and the one of
-- LuaCov in LUACOV. It runs the tests in F2_TESTS. Then it prints each line of rspamd.lua that no test runs, and the
-- share of the lines that the tests run.

package.path = assert(os.getenv('LUACOV'), 'set LUACOV') .. '/src/?.lua;' .. package.path
-- Compiled code does not tell LuaCov its lines.
local _ = jit.off()

local runner = require 'luacov.runner'
local report = os.tmpname()
_ = runner.init({
  statsfile = os.tmpname(), reportfile = report, include = { 'local%.d/rspamd$' }, exclude = {},
})
for name in assert(os.getenv('F2_TESTS'), 'set F2_TESTS'):gmatch('%S+') do
  _ = dofile(assert(os.getenv('F2_RULES'), 'set F2_RULES') .. '/../tests/' .. name .. '.lua')
end
_ = runner.shutdown()
_ = runner.run_report()

local number, share = 0, nil
for line in io.lines(report) do
  -- The text of the file starts after two lines of "=" and the name.
  number = line:find('rspamd%.lua$') and not line:find('%d%%$') and -1 or number + 1
  if line:find('^%*+0 ') then
    _ = io.stdout:write(string.format('no test runs line %d: %s\n', number, line:gsub('^%*+0%s*', '')))
  end
  share = line:match('^Total%s+%d+%s+%d+%s+([%d.]+%%)$') or share
end
_ = io.stdout:write(string.format('coverage: %s\n', assert(share, 'LuaCov gives no result')))
