-- want: M2120 3:1
-- `setmetatable` is not in the sandbox.
local t = setmetatable({}, {})
return { nodes = { a = { uses = "sh" } } }
