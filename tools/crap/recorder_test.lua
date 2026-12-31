-- Runs in the image of Rspamd: rspamadm lua recorder_test.lua. The recorder is in the same folder.
-- The recorder ends its program after a fault, and it has one file for each program. So each case runs in a program of
-- its own: this file starts itself again, with the name of the case in CRAP_CASE.

local file = assert(debug.getinfo(1, 'S').source:match('^@(.*)$'), 'the test needs its own file')
local file_of_recorder = file:match('^(.-)[^/]*$') .. 'recorder.lua'

-- A case can change the libraries of Lua.
local exit, open, errors = os.exit, io.open, io.stderr

local has_failed = false
local function expect(name, got, want)
  if got ~= want then
    has_failed = true
    local _ = errors:write(string.format('%s: got %q, want %q\n', name, tostring(got), tostring(want)))
  end
end

-- All values as a text, also nil at the end.
local function text_of(...)
  local texts = {}
  for index = 1, select('#', ...) do
    texts[index] = tostring((select(index, ...)))
  end
  return table.concat(texts, ' ')
end

-- ---------- The cases, each one in its own program ----------

-- The modules have the numbers 7 and 8.
local cases = {}

-- A call of the module 7 with one condition.
local function call_with(recorder, value)
  local frame = recorder.enter(7, 3)
  return frame:done(frame:decide(1, value))
end

cases['each call'] = function(recorder)
  local frame = recorder.enter(7, 6)
  local object = {}
  for _, value in ipairs({ true, 0, '', object, false }) do
    expect('decide', frame:decide(1, value), value)
  end
  expect('decide with nil', text_of(frame:decide(1, nil)), 'nil')
  expect('hit', text_of(frame:hit(3)), '')
  expect('hit', text_of(frame:hit(5)), '')
  expect('hit', text_of(frame:hit(5)), '')
  expect('done with an object', frame:done(object), object)
end

cases['values of done'] = function(recorder)
  local function done(...) return recorder.enter(7, 1):done(...) end
  expect('no value', text_of(done()), '')
  expect('nil', text_of(done(nil)), 'nil')
  expect('nil as the last value', text_of(done(1, nil)), '1 nil')
  expect('nil at each place', text_of(done(nil, false, nil, nil)), 'nil false nil nil')
end

cases['second done'] = function(recorder)
  local frame = recorder.enter(7, 3)
  expect('first done', text_of(frame:done('a')), 'a')
  local _ = frame:hit(1)
  expect('second done', text_of(frame:done('b', nil)), 'b nil')
end

cases['error'] = function(recorder)
  local object = {}
  local function fail(...) error(recorder.enter(7, 1):done(...)) end
  expect('an object', select(2, pcall(fail, object)), object)
  expect('a text without its place', select(2, pcall(fail, 'fault', 0)), 'fault')
  expect('no value', select(2, pcall(fail)), nil)
end

cases['call without an exit'] = function(recorder)
  local frame = recorder.enter(7, 3)
  expect('decide', frame:decide(1, true), true)
  expect('another call', call_with(recorder, false), false)
end

-- The fourth row is the second one plus the first one minus the third one.
cases['rank of a few calls'] = function(recorder)
  for _, columns in ipairs({ { 1, 3 }, { 2, 4 }, { 1, 4 }, { 2, 3 }, { 1, 3 } }) do
    local frame = recorder.enter(7, 5)
    local _ = frame:hit(columns[1])
    _ = frame:hit(columns[2])
    _ = frame:done()
  end
end

-- The last outcome is the sum of the first two. So the rank is 7: the constant 1 and six outcomes. A calculation that
-- is not exact finds more rows.
cases['rank of many calls'] = function(recorder)
  local _ = math.randomseed(1)
  for call = 1, 2000 do
    local frame = recorder.enter(7, 8)
    for column = 1, math.min(6, math.floor(call / 200)) do
      frame.counts[column + 1] = math.random(0, 1000)
    end
    frame.counts[8] = frame.counts[2] + frame.counts[3]
    _ = frame:done()
  end
end

-- The file has the counts themselves. Only the rank is modulo the prime.
cases['large counts'] = function(recorder)
  local prime = 67108859
  for _, count in ipairs({ prime, 0, 2 * prime, prime + 1, 5 }) do
    local frame = recorder.enter(7, 2)
    frame.counts[2] = count
    local _ = frame:done()
  end
end

cases['calls inside a call'] = function(recorder)
  local function nest(depth)
    local frame = recorder.enter(7, 3)
    if frame:decide(1, depth > 0) then nest(depth - 1) end
    local _ = frame:hit(1)
    _ = recorder.enter(8, 1):done()
    _ = frame:done()
  end
  nest(1)
end

cases['coroutines'] = function(recorder)
  ---@async
  local function work(column)
    local frame = recorder.enter(7, 4)
    for _ = 1, 3 do
      local _ = frame:hit(column)
      _ = coroutine.yield()
    end
    return frame:done(column)
  end
  local first, second = coroutine.wrap(work), coroutine.wrap(work)
  for _ = 1, 3 do
    local _ = first(1)
    _ = second(3)
  end
  expect('second coroutine', second(), 3)
  expect('first coroutine', first(), 1)
end

cases['no global name'] = function(recorder)
  local _ = setmetatable(_G, { __newindex = function(_, name) error('new global name ' .. name) end })
  expect('done', call_with(recorder, true), true)
end

-- The program gets no time to write a buffer.
cases['kill'] = function(recorder)
  expect('done', call_with(recorder, true), true)
  local _ = os.execute('kill -9 $PPID')
end

cases['exit'] = function(recorder)
  expect('done', call_with(recorder, true), true)
  local _ = os.exit(5)
end

-- The measured code can change the libraries of Lua for its tests.
cases['changed libraries'] = function(recorder)
  local function give_fault() error('fault of the test') end
  for _, library in ipairs({ os, io, table, string, math }) do
    for name in pairs(library) do library[name] = give_fault end
  end
  local _ = call_with(recorder, true)
end

cases['no folder'], cases['absent folder'], cases['full device'] = call_with, call_with, call_with
cases['module 0'] = function(recorder) return recorder.enter(0, 1) end
cases['columns 0'] = function(recorder) return recorder.enter(7, 0) end
cases['column 0'] = function(recorder) return recorder.enter(7, 3):hit(0) end
cases['column 3'] = function(recorder) return recorder.enter(7, 3):hit(3) end
cases['false at the end'] = function(recorder) return recorder.enter(7, 3):decide(2, false) end

-- Opens a device that has no space for a row. The recorder also reads a device.
local function open_full_device(path, mode) return open(path:find('^/dev/') and path or '/dev/full', mode) end

-- The measured code calls the recorder in a coroutine and with pcall. It cannot catch a fault of the recorder.
local function run_case(name)
  if name == 'full device' then
    local _ = rawset(io, 'open', open_full_device)
  end
  local has_run, fault = pcall(coroutine.wrap(cases[name]), dofile(file_of_recorder))
  expect('the case has a fault', has_run or fault, true)
  local _ = errors:write('The case is complete.\n')
  _ = exit(has_failed and 2 or 0)
end

local own_case = os.getenv('CRAP_CASE')
if own_case then run_case(own_case) end

-- ---------- The programs of the cases ----------

local function output_of(command)
  local pipe = assert(io.popen(command))
  local output = pipe:read('*a')
  local _ = pipe:close()
  return output
end

local function new_folder() return assert(output_of('mktemp -d'):match('%S+')) end

-- Starts the program of a case, and does not wait. Its last line has the exit code.
local function start(name, folder)
  local command = 'exec 2>&1; export CRAP_CASE="%s" CRAP_PATHS="%s"; %s rspamadm lua "%s"; echo "code $?"'
  return assert(io.popen(command:format(name, folder or '', folder and '' or 'unset CRAP_PATHS;', file)))
end

local function end_of(pipe)
  local output = pipe:read('*a')
  local _ = pipe:close()
  return tonumber(output:match('code (%d+)\n$')), output
end

-- The text of each file in the folder.
local function files_in(folder)
  local texts = {}
  for name in output_of('ls ' .. folder):gmatch('[^\n]+') do
    expect('the name of a file', name:find('^%x+%.tsv$'), 1)
    local rows = assert(io.open(folder .. '/' .. name, 'r'))
    texts[#texts + 1] = rows:read('*a')
    local _ = rows:close()
  end
  return texts
end

-- Runs a case. All its rows are in one file.
local function rows_of(name, want_code)
  local folder = new_folder()
  local code, output = end_of(start(name, folder))
  if code ~= want_code then expect(name, output, 'code ' .. want_code) end
  local texts = files_in(folder)
  expect(name .. ': number of files', #texts, 1)
  return texts[1] or ''
end

-- Each case has its rows, in their order.
local function check_rows(each)
  local want = table.concat(each, '\n', 2):gsub(' ', '\t') .. '\n'
  expect(each[1], rows_of(each[1], each.code or 0), want)
end

for _, each in ipairs({
  { 'each call', '7 1 4 2 1 0 2' },
  { 'values of done', '7 1' },
  { 'second done', '7 1 0 0' },
  { 'error', '7 1' },
  { 'call without an exit', '7 1 0 1' },
  { 'rank of a few calls', '7 1 1 0 1 0', '7 1 0 1 0 1', '7 1 1 0 0 1' },
  { 'large counts', '7 1 67108859', '7 1 67108860' },
  { 'calls inside a call', '8 1', '7 1 1 1', '7 1 2 0' },
  { 'coroutines', '7 1 0 0 3', '7 1 3 0 0' },
  { 'no global name', '7 1 1 0' },
  { 'changed libraries', '7 1 1 0' },
  { 'exit', '7 1 1 0', code = 5 },
  { 'kill', '7 1 1 0', code = 137 },
}) do
  check_rows(each)
end

local _, number_of_rows = rows_of('rank of many calls', 0):gsub('\n', '')
expect('rank of many calls', number_of_rows, 7)

-- A fault of the recorder ends the program at once: its text is the last one.
local function check_fault(name, folder, want)
  local code, output = end_of(start(name, folder))
  local fault = output:match('crap recorder: ([^\n]*)\ncode %d+\n$') or ''
  expect(name .. ': code', code, 1)
  if not fault:find(want, 1, true) then expect(name, output, want) end
end

local folder_of_test = new_folder()
local absent = folder_of_test .. '/absent'
check_fault('no folder', nil, 'the environment variable CRAP_PATHS is missing')
check_fault('no folder', '', 'the environment variable CRAP_PATHS is missing')
check_fault('absent folder', absent, absent)
check_fault('changed libraries', absent, absent)
check_fault('full device', folder_of_test, 'No space left on device')
check_fault('module 0', folder_of_test, 'parameter module: ')
check_fault('columns 0', folder_of_test, 'parameter columns: ')
check_fault('column 0', folder_of_test, 'parameter column: ')
check_fault('column 3', folder_of_test, 'parameter column: ')
check_fault('false at the end', folder_of_test, 'parameter column: ')

-- Programs that run at the same time have different files.
local function check_parallel_programs(folder)
  local pipes = {}
  for index = 1, 8 do pipes[index] = start('calls inside a call', folder) end
  for _, pipe in ipairs(pipes) do expect('programs at the same time: code', (end_of(pipe)), 0) end
  local texts = files_in(folder)
  expect('programs at the same time: number of files', #texts, #pipes)
  for _, text in ipairs(texts) do expect('programs at the same time', text, '8\t1\n7\t1\t1\t1\n7\t1\t2\t0\n') end
end
check_parallel_programs(new_folder())

if has_failed then error('the recorder has a fault') end
_ = io.stdout:write('The recorder has no fault.\n')
