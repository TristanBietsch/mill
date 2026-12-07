-- want: M2120 4:3
-- Not a tail call, so the call stack grows until it overflows.
local function f(n)
  return 1 + f(n + 1)
end
local x = f(1)
return { nodes = { a = { uses = "sh", with = { x = x } } } }
