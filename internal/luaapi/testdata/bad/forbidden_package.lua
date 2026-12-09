-- want: M2120 3:1
-- `package` is not in the sandbox.
local p = package.path
return { nodes = { a = { uses = "sh" } } }
