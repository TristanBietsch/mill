-- want: M2120 3:1
-- `pcall` is not in the sandbox.
local ok = pcall(tostring, 1)
return { nodes = { a = { uses = "sh" } } }
