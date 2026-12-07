-- want: M2120 3:1
-- `load` is not in the sandbox.
local f = load("return 1")
return { nodes = { a = { uses = "sh" } } }
