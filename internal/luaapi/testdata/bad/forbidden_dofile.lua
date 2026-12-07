-- want: M2120 3:1
-- `dofile` is not in the sandbox.
dofile("other.lua")
return { nodes = { a = { uses = "sh" } } }
