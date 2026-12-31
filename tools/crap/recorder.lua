-- Records the path of each call in a changed copy of Lua code. "crapscore instrument" inserts the calls.
--
-- A row has the number of the module, the constant 1, and the count of each outcome. Each process has a file of its own
-- in the folder CRAP_PATHS. A row goes to the file only if it adds to the rank of the earlier rows of this process.

-- The modulus of the elimination. A product of two smaller numbers is below 2^53, so a number of Lua holds it exactly.
local prime = 67108859

-- These values stay as they are at the start of the program, because the measured code can change them.
local folder = os.getenv('CRAP_PATHS') or ''
local exit, open, concat, floor, faults = os.exit, io.open, table.concat, math.floor, io.stderr

-- Ends the program, because a missing row would give a wrong score. The measured code could catch a fault of Lua.
local function stop(fault)
  local _ = faults:write('crap recorder: ', fault, '\n')
  _ = exit(1)
end

-- Gives back the first result of a call that gives nil and a reason for a fault.
local function checked(result, reason)
  if not result then stop(reason) end
  return result
end

-- Only wrong inserted code can have a wrong parameter.
local function parameter(name, is_valid, rule)
  if not is_valid then stop('parameter ' .. name .. ': ' .. rule) end
end

-- 128 random bits, because several processes can start at the same time.
local function random_name()
  local source = checked(open('/dev/urandom', 'rb'))
  local bytes = checked(source:read(16))
  local _ = source:close()
  return (bytes:gsub('.', function(byte) return ('%02x'):format(byte:byte()) end)) .. '.tsv'
end

local path = folder .. '/' .. random_name()

-- The file is nil before the first row.
local file

-- The row is in the file at the end of this function, because the program can stop at any time.
local function write(module, counts)
  file = file or checked(open(path, 'w'))
  local _ = checked(file:write(module .. '\t' .. concat(counts, '\t') .. '\n'))
  _ = checked(file:flush())
end

-- The number whose product with the value is 1 modulo the prime. It is the power with the exponent prime - 2.
local function inverse(value)
  local result, exponent = 1, prime - 2
  while exponent > 0 do
    if exponent % 2 == 1 then result = result * value % prime end
    value = value * value % prime
    exponent = floor(exponent / 2)
  end
  return result
end

local function multiplied(row, factor)
  local result = {}
  for column = 1, #row do result[column] = row[column] % prime * factor % prime end
  return result
end

-- Subtracts another row multiplied by a factor from a row. The columns before the first one are 0 in the other row.
local function subtract(row, other, factor, first)
  for column = first, #row do row[column] = (row[column] + (prime - factor) * other[column]) % prime end
end

-- The independent rows of each module, at the index of their first column that is not 0. This column has the value 1.
local reduced = {}

-- Subtracts the known rows of the module from the row of a call. If a rest stays, the rest becomes a known row.
local function is_independent(module, counts)
  local known, rest = reduced[module], multiplied(counts, 1)
  for column = 1, #rest do
    local factor = rest[column]
    if factor ~= 0 then
      if not known[column] then
        known[column] = multiplied(rest, inverse(factor))
        return true
      end
      subtract(rest, known[column], factor, column)
    end
  end
  return false
end

-- A frame has the counts of one call. Only this call uses it. The count of an outcome is one place after its column,
-- because the first count is the constant 1.
local Frame = {}
Frame.__index = Frame

-- Counts one outcome.
function Frame:hit(column)
  local count = column > 0 and self.counts[column + 1]
  parameter('column', count, 'must be the one of an outcome')
  self.counts[column + 1] = count + 1
end

-- Counts the outcome of a condition, and gives back its value. The next column belongs to the false outcome.
function Frame:decide(column, value)
  local _ = self:hit(value and column or column + 1)
  return value
end

-- Completes the path of the call, and gives back all values. A second "done" only gives back its values.
function Frame:done(...)
  if not self.is_done then
    self.is_done = true
    if is_independent(self.module, self.counts) then write(self.module, self.counts) end
  end
  return ...
end

local exports = {}

-- Starts the frame of one call. The columns are the constant 1 and the outcomes of the module.
function exports.enter(module, columns)
  parameter('module', module > 0, 'must be 1 or higher')
  parameter('columns', columns > 0, 'must be 1 or higher')
  if folder == '' then stop('the environment variable CRAP_PATHS is missing') end
  reduced[module] = reduced[module] or {}
  local counts = { 1 }
  for column = 2, columns do counts[column] = 0 end
  return setmetatable({ module = module, counts = counts, is_done = false }, Frame)
end

return exports
